import os, tempfile, json, zipfile, time, subprocess, http.client, socket, threading, http.server, concurrent.futures, base64
from pathlib import Path
folder=Path("../dist/preview-1.5.0.4")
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
   js("Object.assign(state,{hasBasic:true,view:'privacy',data:{hasPCPrivacy:true,browsers:[]}});renderBrowsers([],'');showPrivacy('hub');")
   def click(id):js("el('"+id+"').click()")
   def check(expr):
    for i in range(75):
     if js('return '+expr):return
     time.sleep(.07)
    raise AssertionError((expr,js("return el('privacyPage').innerText.slice(0,600)")))
   def snap(label):
    time.sleep(.15)
    (folder/'checks'/('desktop-'+label+'.png')).write_bytes(base64.b64decode(wd('screenshot')))
   snap('tools')
   click('navReview')
   check("!el('fileLookup').hidden")
   click('reviewPick')
   check("el('fileHash').textContent.includes('ba7816bf')")
   click('fileLookup')
   check("el('fileResult').textContent.includes('54')")
   snap('review')
   click('fileClear')
   js("const dt=new DataTransfer();dt.items.add(new File(['abc'],'demo.txt'));el('reviewPick').dispatchEvent(new DragEvent('drop',{bubbles:true,dataTransfer:dt}));")
   check("el('fileLabel').textContent==='demo.txt'&&el('fileHash').textContent.includes('ba7816bf')&&el('defenderBox').hidden")
   js("showPrivacy('Net')")
   check("!el('netWatch').disabled")
   click('netWatch')
   check("el('netWatch').getAttribute('aria-pressed')==='true'")
   click('checkTCP')
   check("!!el('appConnections').querySelector('button')")
   snap('connections')
   js("el('appConnections').querySelector('button').click()")
   check("el('fileHash').textContent.includes('ba7816bf')")
   js("showPrivacy('Startup')")
   click('runCheck')
   check("el('runList').textContent.includes('Sample')")
   click('runReset')
   check("el('runList').textContent===''")
   print("OK: review / VT fixture / drop / connections / startup")
  finally:
   if session:
    try:req('DELETE',session)
    except Exception:pass
   p.terminate()
   p.wait(timeout=8)
verify('chrome')
