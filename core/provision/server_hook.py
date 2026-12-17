#!/usr/bin/env python3
import ipaddress,json,os,re,subprocess,sys
from pathlib import Path
ROOT=Path('/etc/yggwire')
STATE=Path('/run/yggwire')
IN4,IN6,FWD,NAT='YGGWIRE_IN4','YGGWIRE_IN6','YGGWIRE_FWD','YGGWIRE_NAT'
def run(args, data=None, check=True):
 p=subprocess.run(args,input=data,text=True,capture_output=True)
 if check and p.returncode: raise RuntimeError('network command failed: '+args[0])
 return p
def query(args): return json.loads(run(args).stdout)
def safe_interface(name):
 if not re.fullmatch(r'[A-Za-z0-9_=+.-]{1,15}',name): raise RuntimeError('invalid interface')
 return name
def state_file(role):
 STATE.mkdir(mode=0o700,exist_ok=True)
 return STATE/(role+'.json')
def save_state(role,value):
 p=state_file(role);p.write_text(json.dumps(value));p.chmod(0o600)
def ygg_interface(settings,server=False):
 for interface in query(['ip','-j','-6','address','show']):
  if any(a['local']==settings['endpoint'] for a in interface.get('addr_info',[])):
   return safe_interface(interface['ifname'])
 raise RuntimeError('Yggdrasil address is not ready')
def xt(binary, *args, check=True):
    return run([binary, '-w', '5', *args], check=check)


def server_plan(settings, ygg, wan):
    port = str(settings['port'])
    source = settings['subnet']
    return [
        ('iptables', 'filter', IN4, 'INPUT', [], [
            ['-i', 'yggwires', '-s', source, '-d', settings['server'], '-p', 'icmp', '-j', 'ACCEPT'],
            ['-p', 'udp', '--dport', port, '-j', 'DROP'],
        ]),
        ('ip6tables', 'filter', IN6, 'INPUT', ['-p', 'udp', '--dport', port], [
            ['-i', ygg, '-s', '200::/7', '-d', settings['endpoint'], '-j', 'ACCEPT'],
            ['-j', 'DROP'],
        ]),
        ('iptables', 'filter', FWD, 'FORWARD', [], [
            ['-i', 'yggwires', '-s', source, '-o', wan, '-j', 'ACCEPT'],
            ['-i', wan, '-o', 'yggwires', '-d', source, '-m', 'conntrack', '--ctstate', 'ESTABLISHED,RELATED', '-j', 'ACCEPT'],
            ['-i', 'yggwires', '-j', 'DROP'],
            ['-o', 'yggwires', '-j', 'DROP'],
        ]),
        ('iptables', 'nat', NAT, 'POSTROUTING', [], [
            ['-s', source, '-o', wan, '-j', 'MASQUERADE'],
        ]),
    ]


def cleanup_plan(plan):
    for binary, table, chain, hook, match, _ in reversed(plan):
        xt(binary, '-t', table, '-D', hook, *match, '-j', chain, check=False)
        xt(binary, '-t', table, '-F', chain, check=False)
        xt(binary, '-t', table, '-X', chain, check=False)


def server_up(settings):
    if state_file('server').exists():
        raise RuntimeError('Осталось состояние предыдущего сеанса /run/yggwire/server.json; проверьте wg-quick@yggwires.')
    ygg = ygg_interface(settings, server=True)
    routes = query(['ip', '-j', '-4', 'route', 'get', '1.1.1.1'])
    wan = safe_interface(routes[0]['dev'])
    if wan in ('yggwires', ygg):
        raise RuntimeError('Не найден обычный IPv4-выход VPS.')
    plan = server_plan(settings, ygg, wan)
    for binary, table, chain, _, _, _ in plan:
        if xt(binary, '-t', table, '-S', chain, check=False).returncode == 0:
            raise RuntimeError(f'Цепочка {chain} уже существует; чужой firewall не перезаписываем.')
    original_forwarding = Path('/proc/sys/net/ipv4/ip_forward').read_text().strip()
    created = []
    try:
        for item in plan:
            binary, table, chain, hook, match, rules = item
            xt(binary, '-t', table, '-N', chain)
            created.append(item)
            for rule in rules:
                xt(binary, '-t', table, '-A', chain, *rule)
            xt(binary, '-t', table, '-I', hook, '1', *match, '-j', chain)
        run(['sysctl', '-w', 'net.ipv4.ip_forward=1'])
        save_state('server', dict(plan=plan, ip_forward_before=original_forwarding))
    except BaseException:
        cleanup_plan(created)
        if original_forwarding == '0':
            run(['sysctl', '-w', 'net.ipv4.ip_forward=0'], check=False)
        raise
    print('WireGuard принимает UDP только через Yggdrasil; IPv4 NAT включён для клиентов YggWire.')


def server_down():
    path = state_file('server')
    if not path.exists():
        return
    state = json.loads(path.read_text())
    cleanup_plan(state['plan'])
    path.unlink()
    if state['ip_forward_before'] == '0':
        # Restoring it blindly could break Docker/another VPN started meanwhile.
        print('До YggWire ip_forward был 0. Сейчас оставлен 1; при необходимости верните: sudo sysctl -w net.ipv4.ip_forward=0')


if __name__=='__main__':
 try:
  if os.geteuid()!=0: raise RuntimeError('root required')
  if len(sys.argv)!=2 or sys.argv[1] not in ['up','down']: raise RuntimeError('invalid action')
  settings=json.loads((ROOT/'network.json').read_text())
  if sys.argv[1]=='up': server_up(settings)
  else: server_down()
 except Exception as error: sys.exit('YggWire network: '+str(error))
