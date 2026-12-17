"""Loopback-only end-to-end tests, using a fresh private Syncthing home per node."""
import tempfile, pathlib, os, subprocess, re, socket, json, sys, time, secrets
import xml.etree.ElementTree as ET
from urllib.request import Request, build_opener, ProxyHandler
from urllib.error import HTTPError
from contextlib import ExitStack
work=pathlib.Path(__file__).resolve().parents[2]
exe=work/'bin/mac/syncthing'
bridge=pathlib.Path(os.environ.get('BRIDGE',work/'build/testbridge')).absolute()
http=build_opener(ProxyHandler({}))
def request(url,method='GET',obj=None,**hdr):
    r=Request(url,None if obj is None else json.dumps(obj).encode(),{'Content-Type':'application/json',**hdr},method=method)
    try:
        with http.open(r,timeout=10) as h:
            b=h.read()
            if h.headers.get('Content-Type','').startswith('image'):return b
            if not b:return None
            try:return json.loads(b)
            except:return b.decode()
    except HTTPError as e:raise ValueError(e.code,e.read().decode()[:300]) from None

def until(fn,limit=42):
    end=time.time()+limit
    while time.time()<end:
        value=fn()
        if value:return value
        time.sleep(.45)
    raise TimeoutError(str(fn))
class Node:
    def __init__(self,path,stack,*,allow_relay=False,relay_listener=None):
        self.path=path
        home=path/'config'
        home.mkdir(parents=True)
        self.folder=path/'测试照片'
        self.folder.mkdir()
        if relay_listener is not None:
            if not allow_relay or not re.fullmatch(r'relay://127\.0\.0\.1:[0-9]{1,5}/\?id=[A-Z2-7-]{63}',relay_listener):
                raise ValueError('Only the private test relay is allowed')
            self.addr=relay_listener
        else:
            with socket.socket() as sock:
                sock.bind(('127.0.0.1',0))
                self.addr='tcp://127.0.0.1:'+str(sock.getsockname()[1])
        # Keep host proxy settings, Syncthing environment overrides, and public
        # port probes out of these tests, including the configuration generator.
        self.env=dict(HOME=str(path),TMPDIR=str(path),PATH=os.defpath,LANG='en_US.UTF-8')
        subprocess.run([exe,'generate','--no-port-probing','--home='+str(home),'--gui-user=luma','--gui-password=-'],input=secrets.token_urlsafe(24)+'\n',text=True,stdout=subprocess.DEVNULL,check=True,env=self.env,cwd=path)
        conf=home/'config.xml'
        xml=ET.parse(conf)
        self.key=xml.findtext('gui/apikey')
        opts=xml.find('options')
        for entry in opts.findall('listenAddress'):opts.remove(entry)
        ET.SubElement(opts,'listenAddress').text=self.addr
        for tag in ['globalAnnounceEnabled','localAnnounceEnabled','relaysEnabled','natEnabled','crashReportingEnabled','startBrowser']:opts.find(tag).text='false'
        if allow_relay:opts.find('relaysEnabled').text='true'
        for k,v in {'reconnectionIntervalS':'5','autoUpgradeIntervalH':'0','urAccepted':'-1'}.items():opts.find(k).text=v
        xml.find('device').set('name',path.name)
        xml.write(conf,encoding='utf-8')
        self.proc=None
        stack.callback(self.close)
        self.start()
    def start(self):
        if self.proc is not None:raise RuntimeError('Close the running node before restarting')
        path=self.path
        self.proc=subprocess.Popen([bridge,'-engine',exe,'-home',path/'config','-root',path/'LumaSync','-platform','mac'],stdin=subprocess.PIPE,stdout=subprocess.PIPE,text=True,env=self.env,cwd=path)
        self.url=self.proc.stdout.readline().strip()
        if not self.url.startswith('http://127.0.0.1:'):raise RuntimeError(self.url)
        self.id=self.state()['id']
    @property
    def rest(self):
        pid=subprocess.check_output(['pgrep','-P',str(self.proc.pid)],text=True).strip().split()[0]
        cmd=subprocess.check_output(['ps','-o','command=','-p',pid],text=True)
        return 'http://'+re.search(r'--gui-address=([0-9.:]+)',cmd)[1]+'/rest/'
    def close(self):
        if self.proc is None:return
        self.proc.stdin.close()
        self.proc.wait(timeout=15)
        self.proc.stdout.close()
        self.proc=None
    def act(self,action,**opts):return request(self.url+'api','POST',dict(action=action,**opts),**{'X-Luma':'1'})
    def state(self):return self.act('state')
    def add(self,other):
        self.act('addDevice',id=other.id,name=other.path.name)
        request(self.rest+'config/devices/'+other.id,'PATCH',dict(addresses=[other.addr]),**{'X-API-Key':self.key})
    def pair(self,other):
        self.add(other)
        until(lambda:self.id in (other.state()['pending'] or {}))
        other.add(self)
        until(lambda:self.state()['connections'][other.id]['connected'])
def test():
    with ExitStack() as stack:
        base=pathlib.Path(stack.enter_context(tempfile.TemporaryDirectory(dir=work/'build')))
        a,b,c=[Node(base/n,stack) for n in ['Mac','Windows','Android']]
        print('3 nodes running',a.state())
        assert request(a.url+'code.png').startswith(b'\x89PNG')
        try:request(a.url+'api','POST',dict(action='state'))
        except ValueError as e:assert e.args[0]==404
        else:raise AssertionError()
        assert not a.state()['folders']
        a.pair(b);a.pair(c)
        print('Paired')
        f='2026 夏天.txt'
        (a.folder/f).write_text('初次同步')
        fid=a.act('addFolder',name='相册',path=str(a.folder),peers=[b.id,c.id])['id']
        print('Created',fid,a.state()['folders'])
        for node in [b,c]:
            until(lambda:fid in (node.state()['offers'] or {}))
            print('Invitation', node.state()['offers'])
            if node==c:
                (node.folder/'note.txt').write_text('android')
                assert node.act('accept',id=fid,**{'from':a.id},path=str(node.folder),name='相册')['needsConfirm']
            node.act('accept',id=fid,**{'from':a.id},path=str(node.folder),name='相册',confirm=True)
        until(lambda:all((n.folder/f).exists() and (n.folder/f).read_text()=='初次同步' for n in [a,b,c]))
        until(lambda:(b.folder/'note.txt').exists())
        print('Transferred in both directions')
        a.act('pause',id=fid,paused=True)
        assert a.state()['folders'][0]['paused']
        a.act('pause',id=fid,paused=False)
        (b.folder/f).write_text('来自 B 的修改')
        b.act('scan',id=fid)
        until(lambda:(c.folder/f).read_text()=='来自 B 的修改')
        print('After changes',a.state()['folders'],a.act('activity'))
        (c.folder/f).unlink()
        c.act('scan',id=fid)
        until(lambda:not (b.folder/f).exists())
        assert list((b.folder/'.stversions').rglob('*.txt'))
        print('Deletion and version history confirmed')
        a.act('share',id=fid,peers=[b.id])
        assert len(a.state()['folders'][0]['devices'])==2
        a.act('removeFolder',id=fid)
        assert (a.folder/'note.txt').exists()
        a.act('removeDevice',id=c.id)
        assert len(a.state()['devices'])==2
        print('PASS')
if __name__=='__main__':test()
