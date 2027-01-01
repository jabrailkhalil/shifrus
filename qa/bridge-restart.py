import os, tempfile, json, zipfile, time, subprocess, http.client, socket, threading, http.server, concurrent.futures, base64
from pathlib import Path
folder=Path("dist/preview-1.5.0.6")
def verify(browser):
 chrome=browser=='chrome'
 with tempfile.TemporaryDirectory(ignore_cleanup_errors=True) as td:
  root=Path(td)
  unpack=root/'ext'
  with zipfile.ZipFile(folder/'Shifrus-1.5.0.6-Chrome.zip') as z:z.extractall(unpack)
  region=unpack/'region.js'
  region.write_text(region.read_text(encoding='utf8').replace("await fetch(url,", "await qaZone(url,")+"\nasync function qaZone(){return new Response(JSON.stringify({timezone:'Asia/Tokyo'}));}\n",encoding='utf8')
  with open(unpack/'worker.js','a',encoding='utf8') as f:
   f.write("\nchrome.runtime.onInstalled.addListener(async()=>{ await new Promise(r=>setTimeout(r,1800)); await chrome.tabs.create({url:chrome.runtime.getURL('popup.html'),active:true}); });\n")
  with socket.socket() as sock:
   sock.bind(('127.0.0.1',0))
   port=sock.getsockname()[1]
  def req(method,path,body=None):
   c=http.client.HTTPConnection('127.0.0.1',port,timeout=30)
   try:
    c.request(method,path,None if body is None else json.dumps(body),{'Content-Type':'application/json'})
    res=c.getresponse()
    value=json.load(res)['value']
    if res.status!=200:raise RuntimeError(str(value)[:200])
    return value
   finally:c.close()
  options={'browserName':'chrome' if chrome else 'MicrosoftEdge',
    'goog:chromeOptions' if chrome else 'ms:edgeOptions':{'enableExtensionTargets':True,'excludeSwitches':['disable-extensions'],'binary':os.environ['TEST_CHROME' if chrome else 'TEST_EDGE'],
    'args':['--headless=new','--window-size=560,820','--enable-logging','--log-level=0',f'--log-file={root/"chrome.log"}','--no-first-run','--disable-sync','--disable-background-networking','--disable-quic','--disable-component-update','--proxy-server=http://127.0.0.1:9',f'--user-data-dir={root/"profile"}',f'--load-extension={unpack}']}}
  driver=os.environ['TEST_CHROMEDRIVER'] if chrome else 'msedgedriver'
  p=subprocess.Popen([driver,f'--port={port}'],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,creationflags=subprocess.CREATE_NO_WINDOW)
  session=None
  try:
   for i in range(100):
    try:
     if req('GET','/status')['ready']:break
    except ConnectionRefusedError:pass
    time.sleep(.1)
   url=None
   def wd(action,body=None):return req('GET' if body is None else 'POST',session+'/'+action,body)
   def js(script):return wd('execute/sync',dict(script=script,args=[]))
   def expect(expected):
    for n in range(120):
     v=js("const b=document.querySelector('#quickShield');return b&&!b.disabled&&document.querySelector('#quickPanel').dataset.mode")
     if v==expected:return
     time.sleep(.1)
    raise AssertionError((browser,expected,v))
   for stage in range(3):
    info=req('POST','/session',{'capabilities':{'alwaysMatch':options}})
    session='/session/'+info['sessionId']
    if not url:
     for n in range(100):
      for handle in wd('window/handles'):
       wd('window',{'handle':handle})
       href=wd('url')
       if n in [0,15,35,60,90]:print(browser,n,href[:90],flush=True)
       if href.endswith('/popup.html'):
        url=href;break
      if url:break
      time.sleep(.1)
     if not url and (root/'chrome.log').exists():print([x[:180] for x in (root/'chrome.log').read_text(errors='replace').splitlines() if 'extension' in x.lower()][:10])
     assert url
    else:wd('url',{'url':url})
    expect(['off','on','off'][stage])
    assert url.startswith('chrome-extension://edmgceaffmincpdaagnbffejblepknlo/'),url
    def vpn(action,on):
     script="const done=arguments[arguments.length-1]; chrome.runtime.sendMessage({action:'"+action+"',enabled:"+str(on).lower()+"}).then(r=>done(r.state));"
     v=wd('execute/async',dict(script=script,args=[]))
     assert v['enabled']==on and v['zone']==('Asia/Tokyo' if on else None),v
    vpn('vpnStatus',stage==1)
    if stage<2:vpn('vpnSet',stage==0)
    print(browser,stage,'start',['off','on','off'][stage],flush=True)
    if stage==1:
     (folder/'checks'/f'{browser}-after-restart.png').write_bytes(base64.b64decode(wd('screenshot')))
    if stage<2:
     js("document.getElementById('quickShield').click()")
     expect('on' if stage==0 else 'off')
     time.sleep(.4)
    req('DELETE',session)
    session=None
    time.sleep(.4)
   return [browser,'shield and mock VPN time: off → on → restart → on → off → restart → off']
  finally:
   if session:
    try:req('DELETE',session)
    except Exception:pass
   p.terminate()
   p.wait(timeout=8)
with concurrent.futures.ThreadPoolExecutor(2) as pool:results=list(pool.map(verify,['chrome','edge']))
(folder/'checks/restarts.json').write_text(json.dumps(dict(results),indent=2),encoding='utf8')

