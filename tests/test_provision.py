import base64,contextlib,importlib.util,io,json,tempfile,unittest
from pathlib import Path
from unittest.mock import patch
ROOT=Path(__file__).resolve().parents[1]
def module(name):
 spec=importlib.util.spec_from_file_location(name,ROOT/'core/provision'/(name+'.py'));m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m);return m
class Provision(unittest.TestCase):
 def setUp(self):
  self.tmp=tempfile.TemporaryDirectory();self.addCleanup(self.tmp.cleanup);self.root=Path(self.tmp.name);self.m=module('installer');self.up=False;self.fail_sync=False;self.calls=[]
  def local(p):
   p=str(p)
   if p.startswith(('/etc/','/usr/','/run/')): return self.root/p.lstrip('/')
   return Path(p)
  for d in ['run/lock','etc/wireguard','etc/apt/sources.list.d']: (self.root/d).mkdir(parents=True,exist_ok=True)
  self.m.Path=local;self.m.ROOT=local('/etc/yggwire');self.m.open=lambda p,*a,**kw:open(local(p),*a,**kw)
  self.m.yggdrasil=lambda peers:'200::1'
  def command(args,stdin=None,check=True):
   self.calls.append(args)
   if args[:2]==['wg','genkey']:return base64.b64encode(bytes(range(1,33))).decode()
   if args[:2]==['wg','pubkey']:return base64.b64encode(bytes(range(32,64))).decode()
   if args[:5]==['ip','-j','-4','route','show']:return '[]'
   if args[:3]==['ip','link','show']:return 'yggwires: UP' if self.up else ''
   if args[:2]==['wg-quick','strip']:return (self.root/'etc/wireguard/yggwires.conf').read_text()
   if args[:2]==['wg','syncconf'] and self.fail_sync and check: raise RuntimeError('simulated syncconf failure')
   if args[:2]==['systemctl','start']:self.up=True
   if args[:2]==['systemctl','stop']:self.up=False
   return ''
  self.m.command=command
 def install(self,byte):
  req={'id':('%02x'%byte)*16,'client_public_key':base64.b64encode(bytes([byte])*32).decode(),'preshared_key':base64.b64encode(bytes([byte+1])*32).decode(),'peers':['tcp://peer.test:1234'],'hook':base64.b64encode(b'# helper').decode()}
  out=io.StringIO()
  with patch.object(self.m.os,'geteuid',return_value=0),patch.object(self.m.shutil,'which',return_value='/usr/bin/tool'),patch.object(self.m.sys,'stdin',io.StringIO(json.dumps(req))),contextlib.redirect_stdout(out):self.m.main()
  return json.loads(out.getvalue().splitlines()[-1])
 def test_multiple_clients_preserved_and_sync_without_restart(self):
  a=self.install(1);b=self.install(3);self.assertEqual(a['address'],'10.89.0.2/32');self.assertEqual(b['address'],'10.89.0.3/32')
  state=json.loads((self.m.ROOT/'server.json').read_text());self.assertEqual(len(state['peers']),2)
  self.assertEqual(sum(c[:2]==['systemctl','start'] for c in self.calls),1);self.assertTrue(any(c[:2]==['wg','syncconf'] for c in self.calls))
  config=self.root/'etc/wireguard/yggwires.conf';self.assertEqual(config.stat().st_mode&0o777,0o600);self.assertEqual(state['private'],json.loads((self.m.ROOT/'server.json').read_text())['private'])
 def test_failed_peer_update_restores_config_and_state(self):
  self.install(1);config=self.root/'etc/wireguard/yggwires.conf';old=config.read_bytes();state=(self.m.ROOT/'server.json').read_bytes();self.fail_sync=True
  with self.assertRaisesRegex(RuntimeError,'simulated'):self.install(3)
  self.assertEqual(config.read_bytes(),old);self.assertEqual((self.m.ROOT/'server.json').read_bytes(),state)
 def test_server_firewall_only_ygg_and_owned_chains(self):
  hook=module('server_hook');plan=hook.server_plan({'port':51840,'endpoint':'200::1','server':'10.89.0.1','subnet':'10.89.0.0/24'},'ygg0','eth0')
  v6=plan[1];self.assertEqual(v6[4],['-p','udp','--dport','51840']);self.assertIn('ygg0',v6[5][0]);self.assertIn('200::/7',v6[5][0]);self.assertEqual(v6[5][-1],['-j','DROP']);self.assertEqual(len({p[2] for p in plan}),4)
if __name__=='__main__':unittest.main()
