"""Run only with isolated, temporary WebDriver profiles. No real web logins."""
import argparse
import base64
import hashlib
import http.client
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import secrets
import socket
import subprocess
import tempfile
import threading
import time
from urllib.parse import urlsplit
import zipfile
from assemble import check, archive, VERSION


class Proxy(BaseHTTPRequestHandler):
    def log_message(self,*args):
        pass

    def do_POST(self):
        if self.path == '/'+self.server.token:
            body=self.rfile.read(int(self.headers.get('Content-Length',0)))
            obj=json.loads(body)
            if 'phase' in obj:
                self.server.phase=obj['phase']
            self.server.reports.update(obj)
            if 'probe' in obj:
                probe=obj['probe']
                print('Test',probe.get('error','ok'),probe.get('lists'),probe.get('layout'),flush=True)
            if 'failure' in obj:print('Background error',obj['failure'],flush=True)
        self.send_response(204)
        self.end_headers()

    def do_CONNECT(self):
        if self.path.split(':')[0] in ['accounts.google.com','www.hcaptcha.com','js.stripe.com','pagead2.googlesyndication.com']:
            self.server.hits.append((self.server.phase,self.path.split(':')[0]))
        try:self.send_error(403)
        except (ConnectionResetError,BrokenPipeError):pass

    def do_GET(self):
        url=urlsplit(self.path)
        token=self.server.token
        if token not in self.path:
            self.send_error(403)
            return
        if url.hostname=='news.shifrus-test.org' or self.path.split('?')[0]=='/'+token:
            html='''<!doctype html><title>fixture</title>
                <ins class="adsbygoogle adsbygoogle-box" data-ad-slot="123456" id="banner">Sponsored</ins>
                <form id="login"><input type="text"></form>
                <script src="http://pagead2.googlesyndication.com/pagead/js/adsbygoogle.js?TOKEN"></script>
                <script src="http://assets.shifrus-test.org/site.js?TOKEN"></script>
                <script src="http://js.stripe.com/v3?TOKEN"></script>
                <script src="http://accounts.google.com/client?TOKEN"></script>
                <script src="http://www.hcaptcha.com/api.js?TOKEN"></script>
                <script>document.title="done"</script>'''.replace('TOKEN',token)
            content=html.encode()
            mime='text/html'
        else:
            self.server.hits.append((self.server.phase,url.hostname))
            content=b'void 0;'
            mime='application/javascript'
        self.send_response(200)
        self.send_header('Content-Type',mime)
        self.send_header('Content-Length',str(len(content)))
        self.send_header('Cache-Control','no-store')
        self.end_headers()
        self.wfile.write(content)


PROBE = r"""
(async()=>{
 const api=globalThis.browser??chrome, pause=ms=>new Promise(r=>setTimeout(r,ms));
 async function check(ok,stage){if(!ok)throw Error(stage);}
 let result={};
 try{
  const [t]=await api.tabs.query({active:true,currentWindow:true});
  result.tab=t.url?.split('/')[2];
  result.title=t.title;
  const origin=new URL(t.url).origin;
  const send=(action,extra={})=>api.runtime.sendMessage({action,origin,id:t.id,...extra});
  result.api=[!!api.scripting,!!api.storage.session,!!api.declarativeNetRequest];
  await check(result.api.every(Boolean),'APIs');
  const [layout]=await api.scripting.executeScript({target:{tabId:t.id},func:()=>[
    getComputedStyle(document.getElementById('banner')).display,
    getComputedStyle(document.getElementById('login')).display
  ]});
  result.layout=layout.result;
  result.zone=await send('zone',{zone:'Pacific/Kiritimati'});
  await check(result.zone?.state?.zone==='Pacific/Kiritimati','clock');
  const [z]=await api.scripting.executeScript({target:{tabId:t.id},world:'MAIN',
    func:()=>Intl.DateTimeFormat().resolvedOptions().timeZone});
  await check(z.result==='Pacific/Kiritimati','clock read');
  await send('reset');
  result.filter=await send('filter',{external:true,aliases:false});
  await check(result.filter?.state?.external,'tab protection');
  if(api.runtime.getBrowserInfo){
    const details=await api.runtime.sendMessage({channel:'dashboard',msg:{what:'getLists'}});
    result.lists={auto:details.autoUpdate,network:details.netFilterCount,cosmetic:details.cosmeticFilterCount};
    await check(result.lists.auto&&result.lists.network>1000&&result.lists.cosmetic>1000,'full engine');
  }else{
    const modes=await api.runtime.sendMessage({what:'popupPanelData',hostname:'news.shifrus-test.org',origin});
    result.mode=modes?.level;
    await check(result.mode===3,'filtering mode');
    const dnr=api.declarativeNetRequest;
    result.lists=(await dnr.getEnabledRulesets()).length;
    await check(result.lists>0,'enabled lists');
    const {updateDynamicAndSessionRules}=await import('./js/ruleset-manager.js');
    await updateDynamicAndSessionRules();
    await check((await send('privacy')).state.external,'rule refresh');
  }
  await send('filter',{external:false,aliases:false});
  await check(!(await send('privacy')).state.external,'tab off');
  await check((await send('stopNetworkClock')).stopped,'clock stop');
  result.ok=true;
 }catch(err){result.error=String(err).slice(0,160);}
 document.title='RESULT '+JSON.stringify(result);
})();
"""


def prepare(root,package,ff,token,port):
    with zipfile.ZipFile(package) as z:
        files={name:z.read(name) for name in z.namelist()}
    mf=json.loads(files['manifest.json'])
    check(mf['name']=='Shifrus' and mf['version']==VERSION,'wrong package')
    check('adblock.js' not in files and 'ads-easy.json' not in files,'legacy rules')
    check('LICENSE.txt' in files and 'SHIFRUS-NOTICE.txt' in files,'license')
    # No connection to a real desktop helper, even when it is installed.
    files['firefox-bridge.js']=files['firefox-bridge.js'].replace(
        b'dev.clickn.shifrus',b'dev.clickn.shifrus_qa_unregistered')
    if ff:
        mf['browser_specific_settings']['gecko']['id']='qa-'+token+'@example.invalid'
        mf['permissions'].remove('nativeMessaging')
        files['manifest.json']=json.dumps(mf).encode()
    # Open the real popup as an inactive extension document. The active tab
    # stays on our local fixture, like a normal toolbar click.
    report="const report=obj=>fetch('http://127.0.0.1:"+str(port)+"/"+token+"',{method:'POST',body:JSON.stringify(obj)});"
    probe=PROBE.replace(" let result={};", """ let result={};
 if(sessionStorage.getItem('qa')){await report({back:true});return;}
 sessionStorage.setItem('qa','1');
 await pause(650);
 """).replace(" document.title='RESULT '+JSON.stringify(result);","""
 await report({probe:result});
 const popup=await api.tabs.getCurrent();
 const [current]=await api.tabs.query({active:true,currentWindow:true});
 await api.tabs.update(popup.id,{active:true});
 await pause(300);
 await report({snapPopup:await api.tabs.captureVisibleTab(popup.windowId,{format:'png'})});
 await api.tabs.update(current.id,{active:true});
 await pause(250);
 document.getElementById('adsView').click();
 """)
    files['qa.js']=(report+probe).encode()
    panel='popup-fenix.html' if ff else 'blocker.html'
    files[panel]=files[panel].replace(b'</body>',b'<script type="module" src="qa-panel.js"></script></body>')
    files['qa-panel.js']=(report+"""
 await new Promise(r=>setTimeout(r,1200));
 const api=globalThis.browser??chrome;
 const tab=await api.tabs.getCurrent();
 const [page]=await api.tabs.query({active:true,currentWindow:true});
 await api.tabs.update(tab.id,{active:true});
 await new Promise(r=>setTimeout(r,700));
 await report({panel:document.getElementById('hostname').textContent.trim(),body:document.body.className});
 await report({snapEngine:await api.tabs.captureVisibleTab(tab.windowId,{format:'png'})});
 const hostname=new URL(page.url).hostname;
 for (const [phase,level] of [['paused',0],['resumed',3]]){
   if(api.runtime.getBrowserInfo) document.querySelector('#switch').click();
   else{
     const actual=await api.runtime.sendMessage({what:'setFilteringMode',hostname,level});
     if(actual!==level)throw Error('toggle');
   }
   await new Promise(r=>setTimeout(r,400));
   await report({phase});
   await api.tabs.update(page.id,{url:page.url+'?step='+phase});
   await new Promise(r=>setTimeout(r,950));
 }
 document.querySelector('.shifrus-return').click();
 """).encode()
    if ff:
        files['background.html']=files['background.html'].replace(b'<head>',b'<head><script src="qa-errors.js"></script>')
        files['qa-errors.js']=(report+"""
 window.addEventListener('error',e=>report({failure:[e.message,e.filename.split('/').at(-1),e.lineno]}));
 window.addEventListener('unhandledrejection',e=>report({failure:String(e.reason)}));
 """).encode()
    files['popup.html']=files['popup.html'].replace(b'</body>',b'<script type="module" src="qa.js"></script></body>')
    fixture='news.shifrus-test.org' if ff else '127.0.0.1:'+str(port)
    files['worker.js']+=("""
api.runtime.onInstalled.addListener(async()=>{
 await new Promise(r=>setTimeout(r,2500));
 await api.tabs.create({url:'http://"""+fixture+"""/"""+token+"""',active:true});
 await new Promise(r=>setTimeout(r,2000));
 await api.tabs.create({url:api.runtime.getURL('popup.html'),active:false});
});
""").encode()
    if ff:
        out=root/'test.xpi'
        archive(files,out)
    else:
        out=root/'unpacked'
        for name,data in files.items():
            path=out/name
            check(path.resolve().is_relative_to(out.resolve()),'invalid path')
            path.parent.mkdir(exist_ok=True,parents=True)
            path.write_bytes(data)
    return out


def run(root,package,browser,proxy,previews):
    ff=browser=='firefox'
    unpacked=prepare(root,package,ff,proxy.token,proxy.server_port)
    with socket.socket() as sock:
        sock.bind(('127.0.0.1',0))
        port=sock.getsockname()[1]
    def req(method,path,body=None):
        c=http.client.HTTPConnection('127.0.0.1',port,timeout=40)
        try:
            c.request(method,path,None if body is None else json.dumps(body),{'Content-Type':'application/json'})
            res=c.getresponse()
            obj=json.load(res)['value']
            if res.status!=200:raise RuntimeError(obj.get('message','driver error')[:320])
            return obj
        finally:c.close()
    driver='geckodriver' if ff else os.environ['TEST_CHROMEDRIVER'] if browser=='chrome' else 'msedgedriver'
    args=['--host','127.0.0.1','--port',str(port)] if ff else [f'--port={port}']
    session=None
    with open(root/'driver.log','w') as log:
        proc=subprocess.Popen([driver]+args,env=dict(os.environ,TMPDIR=str(root),MOZ_CRASHREPORTER_DISABLE='1'),
            stdout=log,stderr=log,creationflags=getattr(subprocess,'CREATE_NO_WINDOW',0))
        try:
            for _ in range(100):
                try:
                    if req('GET','/status')['ready']:break
                except ConnectionRefusedError:pass
                time.sleep(.08)
            address='127.0.0.1'
            prefs={'network.proxy.type':1,'network.proxy.http':address,'network.proxy.http_port':proxy.server_port,
                'network.proxy.ssl':address,'network.proxy.ssl_port':proxy.server_port,'network.proxy.no_proxies_on':'',
                'network.trr.mode':5,'network.captive-portal-service.enabled':False,'network.connectivity-service.enabled':False,
                'network.dns.disablePrefetch':True,'media.peerconnection.enabled':False,
                'extensions.update.enabled':False,'intl.locale.requested':'en-US','browser.shell.checkDefaultBrowser':False}
            chrome=browser=='chrome'
            options={'browserName':'firefox','moz:firefoxOptions':{'args':['-headless','--width','560','--height','820'],'prefs':prefs}} if ff else {
                'browserName':'chrome' if chrome else 'MicrosoftEdge',
                'goog:chromeOptions' if chrome else 'ms:edgeOptions':{'excludeSwitches':['disable-extensions'],
                    'args':['--headless=new','--window-size=560,820','--no-first-run','--disable-sync','--disable-background-networking',
                            '--enable-logging','--log-level=0',f'--log-file={root/"chrome.log"}','--disable-quic','--disable-component-update',f'--user-data-dir={root/"profile"}',
                            f'--proxy-server=http://127.0.0.1:{proxy.server_port}',f'--load-extension={unpacked}']}}
            if ff and os.environ.get('TEST_FIREFOX'):options['moz:firefoxOptions']['binary']=os.environ['TEST_FIREFOX']
            if chrome:options['goog:chromeOptions']['binary']=os.environ['TEST_CHROME']
            info=req('POST','/session',{'capabilities':{'alwaysMatch':options}})
            session='/session/'+info['sessionId']
            print(browser,info['capabilities']['browserVersion'],flush=True)
            if ff:req('POST',session+'/moz/addon/install',{'path':str(unpacked),'temporary':True})
            def wd(action,body=None):
                return req('GET' if body is None else 'POST',session+'/'+action,body)
            for _ in range(165):
                if proxy.reports.get('back'):break
                time.sleep(.13)
            print('ad requests by mode',[phase for phase,host in proxy.hits if host.startswith('pagead2.')],flush=True)
            for name,value in proxy.reports.items():
                if name.startswith('snap'):
                    previews.mkdir(exist_ok=True,parents=True)
                    (previews/(browser+'-'+name+'.png')).write_bytes(base64.b64decode(value.split(',')[1]))
            if not proxy.reports.get('back'):
                print('windows',len(wd('window/handles')))
                for f in (root/'chrome.log',root/'driver.log'):
                    if f.exists():
                        for line in f.read_text(errors='replace').splitlines():
                            if any(k in line for k in ['Extension','extension','Uncaught','CONSOLE','[JavaScript Error']):print(line[:220])
            check(proxy.reports.get('probe',{}).get('ok'),'worker probe failed')
            check(proxy.reports.get('back') and ('shifrus-test.org' if ff else '127.0.0.1') in proxy.reports.get('panel',''),'panel test')
            for host in ['assets.shifrus-test.org','accounts.google.com','js.stripe.com','www.hcaptcha.com']:
                for phase in ['on','paused','resumed']:
                    check((phase,host) in proxy.hits,'control blocked '+host+' '+phase)
            ad={phase for phase,host in proxy.hits if host=='pagead2.googlesyndication.com'}
            check(ad=={'paused'},'expected block / allow / block')
            check(not proxy.reports.get('failure'),'background exception')
            check({'snapPopup','snapEngine'}<=proxy.reports.keys(),'preview not captured')
            check('loading' not in proxy.reports['body'],'panel still loading')
            banner,form=proxy.reports['probe']['layout']
            check(banner=='none' and form!='none','cosmetic filtering or login form')
            return dict(browser=browser,version=info['capabilities']['browserVersion'],
                        filters=proxy.reports['probe'].get('lists'),mode=proxy.reports['probe'].get('mode'),
                        scenarios=['page clock / reset','tab filter / reset','network block / pause / resume',
                                   'cosmetic filter','form visibility','controls','panel / return'])
        finally:
            try:
                if session:req('DELETE',session)
            finally:
                proc.terminate()
                proc.wait(timeout=10)


def smoke(folder, browser):
    spec=json.loads((folder/'build.json').read_bytes())['Firefox' if browser=='firefox' else 'Chrome']
    package=folder/spec['package']
    check(hashlib.sha256(package.read_bytes()).hexdigest()==spec['package_sha256'],'changed package')
    with tempfile.TemporaryDirectory() as tmp, ThreadingHTTPServer(('127.0.0.1',0),Proxy) as proxy:
        proxy.token=secrets.token_hex(16)
        proxy.hits=[]
        proxy.phase='on'
        proxy.reports={}
        server=threading.Thread(target=proxy.serve_forever,daemon=True)
        server.start()
        try:return run(Path(tmp),package,browser,proxy,folder/'checks')
        finally:proxy.shutdown()


if __name__=='__main__':
    parser=argparse.ArgumentParser()
    parser.add_argument('folder',type=Path)
    parser.add_argument('browser',choices=['firefox','chrome','edge'])
    args=parser.parse_args()
    smoke(args.folder,args.browser)
