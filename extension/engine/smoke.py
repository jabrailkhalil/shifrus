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
        if self.path.split(':')[0] in ['accounts.google.com','www.hcaptcha.com','js.stripe.com','pagead2.googlesyndication.com',
                                       's-cdn.anthropic.com','openfpcdn.io','assets.shifrus-test.org']:
            self.server.hits.append((self.server.phase,self.path.split(':')[0]))
        try:self.send_error(403)
        except (ConnectionResetError,BrokenPipeError):pass

    def do_GET(self):
        url=urlsplit(self.path)
        token=self.server.token
        if token not in self.path:
            self.send_error(403)
            return
        if url.path=='/'+token and url.hostname in ('news.shifrus-test.org',None):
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
            self.server.hits.append((self.server.phase,'counter-probe' if url.path=='/acint-counter.js' else url.hostname))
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
  const el=id=>document.getElementById(id);
  async function waitFor(test,stage){
    for(let i=0;i<80;i++){if(test())return;await pause(40);}
    throw Error(stage);
  }
  el('privacyView').click();
  el('fingerprint').open=true;
  const scripts=el('fpScripts'), native=el('fpNative');
  const ready=input=>!input.disabled&&!input.indeterminate;
  await waitFor(()=>ready(scripts),'fingerprint panel');
  await check(!scripts.checked,'script filter default');
  scripts.click();
  await waitFor(()=>ready(scripts)&&scripts.checked,'script filter on');
  const {scriptFilter}=await import('./fingerprint.js');
  const scriptActive=async()=>(await scriptFilter(api.declarativeNetRequest)).active;
  await check(await scriptActive(),'missing session rule');
  if(api.runtime.getBrowserInfo){
    const setting=api.privacy.websites.resistFingerprinting;
    if(setting){
      await waitFor(()=>ready(native),'Firefox control');
      const original=await setting.get({});
      await check(original.value===false,'expected a clean Firefox profile');
      native.click();
      await waitFor(()=>ready(native)&&native.checked,'Firefox protection on');
      await check((await setting.get({})).value===true,'Firefox setting');
      native.click();
      await waitFor(()=>ready(native)&&!native.checked,'Firefox protection off');
      const restored=await setting.get({});
      await check(restored.value===original.value&&restored.levelOfControl===original.levelOfControl,'Firefox restore');
      result.resistance=true;
    }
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
  const trackers=el('shield');
  await waitFor(()=>ready(trackers)&&trackers.checked,'tracker control');
  trackers.click();
  await waitFor(()=>ready(trackers)&&!trackers.checked,'tracker checkbox off');
  await check(!(await send('privacy')).state.external,'tracker state off');
  trackers.click();
  await waitFor(()=>ready(trackers)&&trackers.checked,'tracker checkbox on');
  await check((await send('privacy')).state.external,'tracker state on');
  trackers.click();
  await waitFor(()=>ready(trackers)&&!trackers.checked,'tracker checkbox reset');
  await check(!(await send('privacy')).state.external,'tab off');
  await check(await scriptActive(),'global filter lost after tab reset or engine refresh');
  scripts.click();
  await waitFor(()=>ready(scripts)&&!scripts.checked,'script filter off');
  await check(!await scriptActive(),'session rule cleanup');
  const button=el('quickShield');
  const mode=()=>el('quickPanel').dataset.mode;
  await waitFor(()=>!button.disabled&&mode()==='off','profile initial');
  const prefs=api.privacy?.websites;
  const snapshot=async()=>Promise.all(['cookieConfig','trackingProtectionMode','resistFingerprinting']
    .map(async key=>prefs?.[key]?.get({})));
  const before=await snapshot();
  const scheme=()=>matchMedia('(prefers-color-scheme: dark)').matches;
  const originalScheme=scheme();
  if(prefs?.resistFingerprinting && before[2].value===false){
    // Reproduce the previous build's automatic layer in this temporary profile only.
    await api.storage.local.set({desktopShieldLayers:{resistFingerprinting:true}});
    await prefs.resistFingerprinting.set({value:true});
    await check((await prefs.resistFingerprinting.get({})).value,'legacy layer missing');
  }
  // All traffic terminates at the local proxy. Script bodies are inert.
  async function resources(phase) {
    await report({phase});
    await api.scripting.executeScript({target:{tabId:t.id},world:'MAIN',args:[phase,new URL(t.url).pathname],func:async (step,path)=>{
      await Promise.all(['s-cdn.anthropic.com','openfpcdn.io','assets.shifrus-test.org',
        'accounts.google.com','www.hcaptcha.com','js.stripe.com'].map(host=>new Promise(resolve=>{
        const script=document.createElement('script');
        script.onload=script.onerror=()=>{script.remove();resolve();};
        script.src='http://'+host+'/probe.js?test='+path.slice(1)+'&step='+step;
        document.head.append(script);
      })));
    }});
  }
  await resources('before-shield');
  button.click();
  await waitFor(()=>!button.disabled&&mode()==='on','profile on');
  const {shieldRuleID}=await import('./browser-shield.js');
  const installed=async()=>(await api.declarativeNetRequest.getSessionRules()).find(r=>r.id===shieldRuleID);
  const quick=await installed();
  await check(quick?.condition.requestDomains.includes('s-cdn.anthropic.com')&&
    quick.condition.requestDomains.includes('google-analytics.com'),'profile network');
  await resources('with-shield');
  const warning=async()=>(await api.scripting.executeScript({target:{tabId:t.id},
    func:()=>!!document.querySelector('[data-shifrus-warning="clickfix"]')}))[0].result;
  await check(!await warning(),'false CAPTCHA alert');
  await api.scripting.executeScript({target:{tabId:t.id},func:()=>{
    const challenge=document.createElement('p');
    challenge.textContent='Verify you are human. Win + R. Ctrl + V. Enter.';
    document.body.append(challenge);
  }});
  for(let i=0;i<45&&!await warning();i++)await pause(65);
  await check(await warning(),'missing fake CAPTCHA alert');
  result.clickfix=true;
  el('networkTest').open=true;
  el('testNow').click();
  await waitFor(()=>!el('testNow').disabled,'network check timeout');
  await check(el('testReport').dataset.warn==='true'&&el('testReport').textContent.includes('192.0.2.2')&&
    el('testReport').textContent.includes('Fixture DNS'),'network check result');
  result.diagnostics=true;
  el('networkTest').open=false;
  if(prefs?.resistFingerprinting){
    await check((await prefs.resistFingerprinting.get({})).value===before[2].value,'profile must preserve Firefox theme and clock');
  }
  await waitFor(()=>scheme()===originalScheme,'profile theme not restored');
  const auto=el('autoVpn'),now=el('vpnRefresh');
  const zone=async(tabId=t.id)=>(await api.scripting.executeScript({target:{tabId},world:'MAIN',
      func:()=>Intl.DateTimeFormat().resolvedOptions().timeZone}))[0].result;
  const original=await zone();
  await check(!auto.checked&&!el('vpnPanel').hidden,'vpn default');
  auto.click();
  await waitFor(()=>!auto.disabled,'vpn enable');
  await check(auto.checked&&await zone()==='Asia/Tokyo','vpn Tokyo '+el('vpnStatus').textContent);
  await check(el('detail').textContent.includes('Asia/Tokyo')&&el('zone').value==='Asia/Tokyo','clock controls disagree');
  const extra=await api.tabs.create({url:t.url+'?vpn-tab',active:false});
  for(let i=0;i<80;i++){
    if(await zone(extra.id).catch(()=>null)==='Asia/Tokyo')break;
    await pause(50);
  }
  await check(await zone(extra.id)==='Asia/Tokyo','vpn new tab');
  await send('zone',{zone:'Europe/Paris'});
  now.click();
  await waitFor(()=>!now.disabled,'vpn switch');
  await check(await zone()==='Europe/Paris','vpn override');
  await check(await zone(extra.id)==='America/New_York','vpn second tab');
  await api.tabs.remove(extra.id);
  await waitFor(()=>!el('useProfile').hidden,'profile clock override notice');
  el('useProfile').click();
  await waitFor(()=>!el('tools').disabled&&el('useProfile').hidden,'restore profile clock');
  await check(await zone()==='America/New_York','vpn New York');
  await check(el('zone').value==='America/New_York','reset selector');
  el('timeView').click();
  await waitFor(()=>!el('zoneCheck').hidden,'clock confirmation');
  await check(el('zoneCheck').dataset.failed==='false','page time mismatch');
  el('privacyView').click();
  now.click();
  await waitFor(()=>!now.disabled,'vpn failure');
  await check(await zone()===original && el('vpnStatus').dataset.error==='true','vpn restore');
  el('timeView').click();
  el('pickRegion').click();
  el('profileZone').value='Asia/Almaty';
  el('saveRegion').click();
  await waitFor(()=>!auto.disabled&&!auto.checked&&el('regionEditor').hidden,'manual zone saved');
  await check(await zone()==='Asia/Almaty' && !await api.alarms.get('profile-vpn-clock'),'manual profile zone');
  now.click();
  await waitFor(()=>!auto.disabled&&!auto.checked,'vpn off');
  await check(await zone()===original,'manual reset');
  el('privacyView').click();
  result.vpn=true;
  if(!api.runtime.getBrowserInfo){
    await (await import('./js/ruleset-manager.js')).updateDynamicAndSessionRules();
    await check(!!await installed(),'profile survives engine refresh');
  }
  button.click();
  await waitFor(()=>!button.disabled&&mode()==='off','profile off');
  await check(!await installed()&&JSON.stringify(await snapshot())===JSON.stringify(before),'profile restore');
  await resources('after-shield');
  for(let i=0;i<25&&await warning();i++)await pause(50);
  await check(!await warning(),'alert retained after shield off');
  await report({phase:'on'});
  result.shield=true;
  const stopped=await send('stopNetworkClock');
  // A required Firefox test grant cannot be revoked. The popup must report
  // that fact accurately, while still stopping all checks and alarms.
  const mandatory=api.runtime.getManifest().browser_specific_settings?.gecko?.data_collection_permissions?.required?.includes('locationInfo');
  await check(mandatory?stopped.error==='permission':stopped.stopped,'clock stop');
  await check((await send('vpnStatus')).state.enabled===false &&
    !await api.alarms.get('profile-vpn-clock'),'clock alarm after stop');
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
        # Stand in for the remote optional subscription in the offline Firefox fixture.
        assets=json.loads(files['assets/assets.json'])
        local='assets/shifrus-test-counters.txt'
        assets['RUS-1']['contentURL']=[local]
        files[local]=b'! Title: QA Counters\n/acint-counter.js\n'
        files['assets/assets.json']=json.dumps(assets).encode()
        mf['permissions'].remove('nativeMessaging')
        # Pre-grant the disposable fixture only. No live location service.
        mf['browser_specific_settings']['gecko']['data_collection_permissions']={'required':['locationInfo'],'optional':['browsingActivity']}
        files['popup.js']=files['popup.js'].replace(b"api.permissions.request({data_collection:['locationInfo']})",
                                                   b"api.permissions.contains({data_collection:['locationInfo']})")
        files['manifest.json']=json.dumps(mf).encode()
    # Open the real popup as an inactive extension document. The active tab
    # stays on our local fixture, like a normal toolbar click.
    report="const report=obj=>fetch('http://127.0.0.1:"+str(port)+"/"+token+"',{method:'POST',body:JSON.stringify(obj)});"
    probe=PROBE.replace(" let result={};", """ let result={};
 await pause(650);
 """).replace(" document.title='RESULT '+JSON.stringify(result);","""
 await report({probe:result});
 const popup=await api.tabs.getCurrent();
 const [current]=await api.tabs.query({active:true,currentWindow:true});
 await api.tabs.update(popup.id,{active:true});
 await pause(300);
 await report({snapPrivacy:await api.tabs.captureVisibleTab(popup.windowId,{format:'png'})});
 document.getElementById('fingerprint').open=false;
 document.getElementById('timeView').click();
 await pause(250);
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
 const tab=await (parent.browser??parent.chrome).tabs.getCurrent();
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
 if(window.parent===window)throw Error('filters left the popup');
 const root=parent.document;
 const packs=root.getElementById('filterPacks');
 const wait=async test=>{
   for(let i=0;i<140;i++){if(test())return;await new Promise(r=>setTimeout(r,50));}
   throw Error('filter pack timeout');
 };
 packs.open=true;
 const counters=root.getElementById(api.runtime.getBrowserInfo?'pack-RUS-1':'pack-rus-1');
 await wait(()=>!counters.disabled);
 const probeCounter=async phase=>{
   await report({phase});
   const [hit]=await api.scripting.executeScript({target:{tabId:page.id},args:[new URL(page.url).pathname.slice(1),phase],
     func:(token,step)=>new Promise(resolve=>{
       const script=document.createElement('script');
       script.onload=()=>{script.remove();resolve(true);};
       script.onerror=()=>{script.remove();resolve(false);};
       script.src='/acint-counter.js?token='+token+'&step='+step;
       document.body.append(script);
     })});
   return hit.result;
 };
 const initial=counters.checked;
 await report({counterBefore:await probeCounter('extra-before')});
 counters.click();
 await wait(()=>!counters.disabled&&counters.checked!==initial);
 await report({snapPacks:await api.tabs.captureVisibleTab(tab.windowId,{format:'png'})});
 const current=async()=>api.runtime.getBrowserInfo ?
    (await api.runtime.sendMessage({channel:'dashboard',msg:{what:'getLists'}})).current['RUS-1'] :
    (await api.declarativeNetRequest.getEnabledRulesets()).includes('rus-1');
 const changed=await current();
 await report({counterBlocked:!await probeCounter('extra-on')});
 await report({packChanged:api.runtime.getBrowserInfo ? !!(changed&&!changed.off&&changed.entryCount) : changed});
 counters.click();
 await wait(()=>!counters.disabled&&counters.checked===initial);
 const restored=await current();
 await report({counterRestored:await probeCounter('extra-off')});
 await report({packRestored:api.runtime.getBrowserInfo ? !restored||!!restored.off : !restored});
 root.getElementById('timeView').click();
 await report({back:root.getElementById('adsPanel').hidden&&!root.getElementById('timePanel').hidden});
 """).encode()
    if ff:
        files['background.html']=files['background.html'].replace(b'<head>',b'<head><script src="qa-errors.js"></script>')
        files['qa-errors.js']=(report+"""
 window.addEventListener('error',e=>report({failure:[e.message,e.filename.split('/').at(-1),e.lineno]}));
 window.addEventListener('unhandledrejection',e=>report({failure:String(e.reason)}));
 """).encode()
    files['popup.html']=files['popup.html'].replace(b'</body>',b'<script type="module" src="qa.js"></script></body>')
    fixture='news.shifrus-test.org' if ff else '127.0.0.1:'+str(port)
    # Block all diagnostic traffic, including STUN, in the disposable package.
    files['connection-check.js']+=b"""
const fetch=async url=>{
 if(url.endsWith('/api/new'))return Response.json({testId:'demo',hostnames:['demo-a01.t.dnsleak.dev','demo-q01.t.dnsleak.dev']});
 if(url.endsWith('/api/result/demo'))return Response.json({client:{ip:'192.0.2.1'},verdict:{status:'no_leak'},groups:[{label:'Fixture DNS'}],lookups:2});
 throw Error('offline fixture');
};
class RTCPeerConnection{
 createDataChannel(){}
 async createOffer(){}
 async setLocalDescription(){this.onicecandidate({candidate:{type:'srflx',address:'192.0.2.2'}});this.onicecandidate({});}
 close(){}
}
"""
    files['region.js']=files['region.js'].replace(b'await fetch(url,',b'await qaZone(url,')+b"""
const qaZones=['Asia/Tokyo','America/New_York'];
async function qaZone(url,options) {
  const timezone=qaZones.shift();
  if(!timezone)throw Error('offline');
  return new Response(JSON.stringify({timezone}));
}
"""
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
            if browser=='edge' and os.environ.get('TEST_EDGE'):options['ms:edgeOptions']['binary']=os.environ['TEST_EDGE']
            info=req('POST','/session',{'capabilities':{'alwaysMatch':options}})
            session='/session/'+info['sessionId']
            print(browser,info['capabilities']['browserVersion'],flush=True)
            if ff:req('POST',session+'/moz/addon/install',{'path':str(unpacked),'temporary':True})
            def wd(action,body=None):
                return req('GET' if body is None else 'POST',session+'/'+action,body)
            for _ in range(300):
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
            stages=['before-shield','with-shield','after-shield']
            for host in ['assets.shifrus-test.org','accounts.google.com','js.stripe.com','www.hcaptcha.com']:
                for phase in ['on','paused','resumed']+stages:
                    check((phase,host) in proxy.hits,'control blocked '+host+' '+phase)
            observed={host:[stage for stage in stages if (stage,host) in proxy.hits]
                      for host in ['s-cdn.anthropic.com','openfpcdn.io']}
            print('Fingerprint test requests reaching the local proxy',observed)
            check(all('with-shield' not in visits for visits in observed.values()),'fingerprint resource passed')
            check([stages[0],stages[2]] in observed.values(),'missing before/after control')
            ad={phase for phase,host in proxy.hits if host=='pagead2.googlesyndication.com'}
            check(ad=={'paused'},'expected block / allow / block')
            check(proxy.reports.get('packChanged') and proxy.reports.get('packRestored'),'extra filter toggle')
            hits=[phase for phase,host in proxy.hits if host=='counter-probe']
            print('Counter requests reaching local proxy',hits,flush=True)
            check(hits==['extra-before','extra-off'] and all(proxy.reports.get(k)
                  for k in ('counterBefore','counterBlocked','counterRestored')),'counter filtering')
            check(not proxy.reports.get('failure'),'background exception')
            check({'snapPopup','snapEngine'}<=proxy.reports.keys(),'preview not captured')
            check('loading' not in proxy.reports['body'],'panel still loading')
            banner,form=proxy.reports['probe']['layout']
            check(banner=='none' and form!='none','cosmetic filtering or login form')
            return dict(browser=browser,version=info['capabilities']['browserVersion'],
                        filters=proxy.reports['probe'].get('lists'),mode=proxy.reports['probe'].get('mode'),
                        resistance=proxy.reports['probe'].get('resistance',False),shield=proxy.reports['probe']['shield'],vpn=proxy.reports['probe']['vpn'],
                        clickfix=proxy.reports['probe']['clickfix'],diagnostics=proxy.reports['probe']['diagnostics'],
                        localRequests=observed,
                        scenarios=['VPN time / new tab / switch / manual override / offline','page clock / reset','tab filter / reset','fingerprint filter / reset','one click / network controls / restore','network block / pause / resume',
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
