# Executed over authenticated, host-key-pinned SSH. Receives public client key
# and PSK on stdin; the client's private key never leaves the client.
import base64,fcntl,grp,ipaddress,json,os,re,shutil,subprocess,sys,tempfile,time
from pathlib import Path

ROOT=Path('/etc/yggwire')
IFACE='yggwires'
PORT=51840
SUBNET=ipaddress.ip_network('10.89.0.0/24')

def stage(text): print(json.dumps({'stage':text}),flush=True)
def command(args,stdin=None,check=True):
 env=dict(os.environ,DEBIAN_FRONTEND='noninteractive')
 p=subprocess.run(args,input=stdin,text=True,capture_output=True,env=env)
 if check and p.returncode: raise RuntimeError('Не выполнена команда '+args[0]+'. Проверьте пакеты, сеть и права сервера.')
 return p.stdout.strip()
def atomic(path,text,mode=0o600):
 fd,tmp=tempfile.mkstemp(prefix='.yggwire-',dir=path.parent)
 try:
  with os.fdopen(fd,'w') as out: os.fchmod(out.fileno(),mode);out.write(text)
  os.replace(tmp,path)
 finally: Path(tmp).unlink(missing_ok=True)
def key(value):
 try: raw=base64.b64decode(value,validate=True)
 except Exception: raise RuntimeError('Неверный ключ клиента.')
 if len(raw)!=32 or raw==bytes(32): raise RuntimeError('Неверный ключ клиента.')
 return value
def getself():
 raw=command(['yggdrasilctl','-json','getself'],check=False)
 try:
  data=json.loads(raw);address=data.get('address') or data.get('response',{}).get('address')
  ip=ipaddress.IPv6Address(address)
  if ip in ipaddress.ip_network('200::/7'): return str(ip)
 except Exception: pass
 return None
def yggdrasil(peers):
 fresh=not shutil.which('yggdrasil')
 if fresh:
  stage('Установка Yggdrasil из подписанного официального репозитория…')
  command(['apt-get','install','-y','gnupg','curl','ca-certificates'])
  with tempfile.TemporaryDirectory(prefix='yggwire-key-') as tmp:
   source=Path(tmp)/'key.asc'
   command(['curl','--fail','--location','--connect-timeout','20','--max-time','120','--output',str(source),'https://neilalexander.s3.dualstack.eu-west-2.amazonaws.com/deb/key.txt'])
   fingerprints=command(['gpg','--batch','--show-keys','--with-colons',str(source)])
   if '1C5162E133015D81A811239D1840CDAC6011C5EA' not in fingerprints: raise RuntimeError('Отпечаток ключа репозитория Yggdrasil изменился.')
   target=Path('/usr/local/share/keyrings');target.mkdir(parents=True,exist_ok=True)
   command(['gpg','--batch','--yes','--dearmor','--output',str(target/'yggwire.gpg'),str(source)])
   (target/'yggwire.gpg').chmod(0o644)
  repo=Path('/etc/apt/sources.list.d/yggwire.list')
  atomic(repo,'deb [signed-by=/usr/local/share/keyrings/yggwire.gpg] https://neilalexander.s3.dualstack.eu-west-2.amazonaws.com/deb/ debian yggdrasil\n',0o644)
  command(['apt-get','update']);command(['apt-get','install','-y','yggdrasil'])
 version=command(['yggdrasil','-version'])
 if not re.search(r'0\.5\.',version): raise RuntimeError('Нужна совместимая версия Yggdrasil 0.5.x; существующий узел автоматически не обновлялся.')
 conf=Path('/etc/yggdrasil.conf')
 if fresh:
  data=json.loads(command(['yggdrasil','-genconf','-json']))
  data.update(Peers=peers,Listen=[],MulticastInterfaces=[],IfName='yggwire-ygg')
  atomic(conf,json.dumps(data,indent=2)+'\n',0o640)
  try: os.chown(conf,0,grp.getgrnam('yggdrasil').gr_gid)
  except KeyError: pass
  command(['systemctl','restart','yggdrasil'])
 command(['systemctl','enable','--now','yggdrasil'])
 if not fresh and conf.exists():
  # Add peers without restarting a possibly SSH-carrying existing node. Its
  # identity, interface, admin socket and existing peering settings are kept.
  data=json.loads(command(['yggdrasil','-normaliseconf','-useconffile',str(conf),'-json']))
  if not data.get('Peers'):
   original=conf.stat();data['Peers']=peers
   atomic(conf,json.dumps(data,indent=2)+'\n',original.st_mode&0o777);os.chown(conf,original.st_uid,original.st_gid)
   for peer in peers: command(['yggdrasilctl','-json','addpeer','uri='+peer],check=False)
 for _ in range(60):
  address=getself()
  if address: return address
  time.sleep(1)
 raise RuntimeError('Yggdrasil не сообщил адрес. Проверьте yggdrasil.service и его admin socket.')
def wgconf(state):
 text='[Interface]\nAddress = 10.89.0.1/24\nListenPort = 51840\nMTU = 1200\nPrivateKey = '+state['private']+'\nPostUp = /usr/bin/python3 /usr/local/libexec/yggwire-server-hook up\nPostDown = /usr/bin/python3 /usr/local/libexec/yggwire-server-hook down\n'
 for peer in state['peers'].values():
  text+='\n[Peer]\nPublicKey = '+peer['public']+'\nPresharedKey = '+peer['psk']+'\nAllowedIPs = '+peer['address']+'/32\n'
 return text
def main():
 if os.geteuid()!=0: raise RuntimeError('Нужен root или рабочий sudo.')
 if not shutil.which('apt-get') or not shutil.which('systemctl'): raise RuntimeError('Поддерживаются Debian/Ubuntu с systemd.')
 raw=sys.stdin.read(256*1024+1)
 if len(raw)>256*1024: raise RuntimeError('Слишком большой запрос.')
 req=json.loads(raw);identifier=req['id']
 if not re.fullmatch('[0-9a-f]{32}',identifier): raise RuntimeError('Неверный идентификатор клиента.')
 public=key(req['client_public_key']);psk=key(req['preshared_key']);peers=req['peers']
 if not 1<=len(peers)<=16 or any(not isinstance(p,str) or '\n' in p or len(p)>2048 for p in peers): raise RuntimeError('Неверные пиры.')
 hook=base64.b64decode(req['hook'],validate=True)
 if len(hook)>128*1024: raise RuntimeError('Слишком большой helper.')
 with open('/run/lock/yggwire.lock','w') as lock:
  fcntl.flock(lock,fcntl.LOCK_EX)
  stage('Установка WireGuard и проверка сервера…')
  command(['apt-get','update']);command(['apt-get','install','-y','wireguard-tools','iptables','iproute2','python3','ca-certificates'])
  address=yggdrasil(peers)
  ROOT.mkdir(mode=0o700,exist_ok=True);ROOT.chmod(0o700)
  statefile=ROOT/'server.json';config=Path('/etc/wireguard/yggwires.conf')
  first=not statefile.exists()
  if first:
   if config.exists(): raise RuntimeError('yggwires.conf уже существует и не принадлежит этой установке.')
   if command(['ss','-H','-lun','sport = :51840']): raise RuntimeError('Порт UDP 51840 уже занят.')
   for route in json.loads(command(['ip','-j','-4','route','show','table','all'])):
    destination=route.get('dst','default')
    if destination=='default': continue
    try: network=ipaddress.ip_network(destination)
    except ValueError: continue
    if network.overlaps(SUBNET): raise RuntimeError('Сеть 10.89.0.0/24 уже занята на сервере.')
   private=command(['wg','genkey']);server_public=command(['wg','pubkey'],private+'\n')
   state={'private':private,'public':server_public,'peers':{}}
  else: state=json.loads(statefile.read_text())
  if identifier in state['peers']:
   peer=state['peers'][identifier]
   if peer['public']!=public or peer['psk']!=psk: raise RuntimeError('Идентификатор уже занят другим ключом.')
  else:
   used={p['address'] for p in state['peers'].values()}
   available=next((str(ip) for ip in SUBNET.hosts() if int(str(ip).split('.')[-1])>=2 and str(ip) not in used),None)
   if not available: raise RuntimeError('Исчерпаны адреса клиентов.')
   peer={'public':public,'psk':psk,'address':available};state['peers'][identifier]=peer
  stage('Настройка отдельного интерфейса и клиента WireGuard…')
  helper=Path('/usr/local/libexec/yggwire-server-hook');helper.parent.mkdir(parents=True,exist_ok=True)
  atomic(helper,hook.decode(),0o755)
  network={'port':PORT,'endpoint':address,'server':'10.89.0.1','subnet':str(SUBNET)}
  atomic(ROOT/'network.json',json.dumps(network)+'\n')
  config.parent.mkdir(mode=0o700,exist_ok=True)
  # Store old contents for rollback of this client's transaction.
  previous_config=config.read_text() if config.exists() else None
  previous_state=statefile.read_text() if statefile.exists() else None
  atomic(config,wgconf(state))
  drop=Path('/etc/systemd/system/wg-quick@yggwires.service.d');drop.mkdir(parents=True,exist_ok=True)
  atomic(drop/'yggdrasil.conf','[Unit]\nWants=yggdrasil.service\nAfter=yggdrasil.service\nStartLimitIntervalSec=0\n[Service]\nRestart=on-failure\nRestartSec=10\n',0o644)
  command(['systemctl','daemon-reload'])
  was_up=bool(command(['ip','link','show',IFACE],check=False))
  try:
   atomic(statefile,json.dumps(state,indent=2)+'\n')
   # syncconf updates peers without disconnecting existing users; it also
   # removes peers deleted from the on-disk config in future management calls.
   if was_up:
    stripped=command(['wg-quick','strip',str(config)])
    with tempfile.NamedTemporaryFile(mode='w',dir=ROOT) as temp:
     temp.write(stripped);temp.flush();command(['wg','syncconf',IFACE,temp.name])
   else: command(['systemctl','start','wg-quick@yggwires'])
   command(['systemctl','enable','wg-quick@yggwires'])
  except Exception:
   if previous_config is not None: atomic(config,previous_config)
   else: config.unlink(missing_ok=True)
   if previous_state is not None: atomic(statefile,previous_state)
   else: statefile.unlink(missing_ok=True)
   if was_up and previous_config is not None:
    stripped=command(['wg-quick','strip',str(config)],check=False)
    with tempfile.NamedTemporaryFile(mode='w',dir=ROOT) as temp:
     temp.write(stripped);temp.flush();command(['wg','syncconf',IFACE,temp.name],check=False)
   elif not was_up: command(['systemctl','stop','wg-quick@yggwires'],check=False)
   raise
  print(json.dumps({'server_ygg':address,'port':PORT,'address':peer['address']+'/32','server_public_key':state['public']}),flush=True)
if __name__=='__main__':
 try: main()
 except Exception as error:
  # No shell arguments, configuration or secret values are appended to errors.
  print(json.dumps({'error':str(error) if isinstance(error,RuntimeError) else 'Сервер не завершил установку. Проверьте журнал yggdrasil/WireGuard и доступ в интернет.'}),flush=True)
  sys.exit(1)
