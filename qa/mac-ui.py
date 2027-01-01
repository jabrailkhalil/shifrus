import os, tempfile, json, zipfile, time, subprocess, http.client, socket, threading, http.server, concurrent.futures, base64
from pathlib import Path
folder=Path("../dist/preview-1.5.0.6")
def verify(browser):
 chrome=browser=='chrome'
 with tempfile.TemporaryDirectory(ignore_cleanup_errors=True) as td:
  root=Path(td)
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
    'args':['--headless=new','--window-size=480,820','--enable-logging','--log-level=0',f'--log-file={root/"chrome.log"}','--no-first-run','--disable-sync','--disable-background-networking','--disable-quic','--disable-component-update','--proxy-server=http://127.0.0.1:9',f'--user-data-dir={root/"profile"}']}}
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

   import sys
   info=req('POST','/session',{'capabilities':{'alwaysMatch':options}})
   session='/session/'+info['sessionId']
   wd('url',{'url':sys.argv[1]})
   wd('goog/cdp/execute',{'cmd':'Emulation.setDeviceMetricsOverride','params':{'width':380,'height':414,'deviceScaleFactor':1,'mobile':False}})
   js("Object.assign(state,{hasBasic:false,view:'home',data:{macBridge:true,selectedBrowserId:'chrome',browsers:['chrome','edge','firefox','brave'].map(id=>({id,name:id})),activeBrowsers:[]}});renderBrowsers(state.data.browsers,'');")
   def click(id):js("el('"+id+"').click()")
   def check(expr):
    for i in range(75):
     if js('return '+expr):return
     time.sleep(.07)
    raise AssertionError((expr,js("return el('privacyPage').innerText.slice(0,600)")))
   def snap(label):
    time.sleep(.15)
    (folder/'checks'/('desktop-'+label+'.png')).write_bytes(base64.b64decode(wd('screenshot')))
   check("el('tabLabel').textContent.includes('Подключить браузер')&&el('tabMode').getBoundingClientRect().height>0")
   snap('mac-home')
   js("const oldFetch=window.fetch;window.fetch=(url,...args)=>url==='/api/state'?Promise.resolve(new Response('',{status:404})):oldFetch(url,...args)")
   for family in ['chrome','edge','firefox','brave']:
    js("state.data.selectedBrowserId='"+family+"';changeView('home');el('tabMode').click()")
    if family=='brave':
     check("el('chromiumLink').hidden")
     continue
    check("el('chromiumLink').textContent.includes('включить щит')&&!el('chromiumLink').hidden")
    snap('mac-'+family)
    click('chromiumLink')
    check("el('chromiumNote').textContent.includes('Откройте расширение')")
    js("fetch('/api/qa/"+family+"',{method:'POST',headers:apiHeaders()}).then(()=>chromiumLink())")
    check("el('chromiumNote').classList.contains('linked')")
    snap('mac-'+family+'-linked')
    click('chromiumLink')
    check("el('chromiumLink').textContent.includes('включить щит')&&!el('chromiumNote').classList.contains('linked')")
   print('OK Mac UI registration, confirmation and removal for all 3 browsers, hidden for unsupported')
  finally:
   if session:
    try:req('DELETE',session)
    except Exception:pass
   p.terminate()
   p.wait(timeout=8)
verify('chrome')
