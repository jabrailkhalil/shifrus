import os, tempfile, json, zipfile, time, subprocess, http.client, socket, threading, http.server, concurrent.futures, base64
from pathlib import Path
folder=Path("dist/preview-1.5.0.5")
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

   wd('goog/cdp/execute',{'cmd':'Emulation.setDeviceMetricsOverride','params':{'width':1152,'height':720,'deviceScaleFactor':1,'mobile':False}})
   frames=Path('../shifrus-qa-local/av-frames')
   frames.mkdir(exist_ok=True)
   slides=[
    ('tools','Проверка файла','Откройте<br>инструменты','В настройках Шифруса нажмите<br>«Проверить файл».','Можно начать без ключа VirusTotal.'),
    ('start','Настройка VirusTotal','Подключите<br>личный ключ','Раскройте «Личный ключ VirusTotal», чтобы смотреть готовые отчёты прямо в Шифрусе.','Для личного некоммерческого использования.'),
    ('join','Бесплатный аккаунт','Создайте<br>профиль','Нажмите «Регистрация». В браузере заполните форму VirusTotal Community и подтвердите почту.','Уже есть аккаунт? Просто войдите.'),
    ('account','Ключ доступа','Скопируйте<br>API key','Вернитесь в Шифрус и нажмите «Мой ключ на VirusTotal». Скопируйте ключ со страницы профиля.','Не публикуйте ключ и не отправляйте его в чат.'),
    ('connect','Подключение','Вставьте ключ<br>в Шифрус','Нажмите «Подключить». Доступ проверится при первом запросе отчёта.','Без галочки ключ хранится в памяти до выхода.'),
    ('pick','Проверка приложения','Выберите файл<br>программы','Нажмите «Выбрать файл» и укажите установщик или программу. Шифрус вычислит SHA-256 без запуска файла.','Перетаскивание подходит только для хеша.'),
    ('windows','Антивирус Windows','Проверьте<br>содержимое','Откройте «Проверить средствами Windows». Выберите AMSI до 64 МиБ или Defender, если он работает.','Антивирус может передать образец в облако.'),
    ('lookup','Поиск по SHA-256','Запросите<br>отчёт','Нажмите «Проверить по моему ключу». Без ключа откройте отчёт в браузере.','VirusTotal увидит IP и хеш. Файл не загружается.'),
    ('review','Пример ответа','Проверьте дату<br>и срабатывания','В этом примере два движка отметили угрозу. Не запускайте подозрительный файл.','Ноль срабатываний не гарантирует безопасность.')
   ]
   for i,(shot,category,title,body,note) in enumerate(slides):
    src=base64.b64encode((folder/'checks'/('desktop-'+shot+'.png')).read_bytes()).decode()
    html='''<!doctype html><html lang=ru><meta charset=utf-8><style>
    *{box-sizing:border-box}
    body{margin:0;color:#f7fafb;background:radial-gradient(ellipse at 86% 18%,#1a4144,transparent 54%),#0c121b;font:22px "Segoe UI",sans-serif}
    header{position:absolute;left:62px;top:53px;display:flex;gap:14px;align-items:center;font-size:26px;font-weight:600}
    svg{width:33px;color:#68ebca}
    header span{margin-left:10px;padding:6px 14px;color:#afbdd0;background:#1c2633;border-radius:30px;font-size:15px;font-weight:500}
    main{position:absolute;top:173px;left:62px;width:492px}
    b{font-size:16px;letter-spacing:2px;color:#68ebca;text-transform:uppercase}
    h1{font-size:51px;line-height:1.09;letter-spacing:-1.7px;margin:20px 0 25px;font-weight:620}
    p{font-size:24px;color:#d5dfe9;line-height:1.45;margin:0}
    aside{position:absolute;top:520px;left:62px;padding-left:16px;width:480px;line-height:1.4;color:#b3c6d8;font-size:19px;border-left:3px solid #68ebca}
    footer{position:absolute;left:62px;bottom:52px;width:490px;display:flex;align-items:center;gap:8px;color:#b3c6d8;font-size:17px;font-weight:600}
    i{height:4px;background:#2f4153;border-radius:2px;flex:1}
    label{margin-right:15px;color:#68ebca;font-variant-numeric:tabular-nums}
    img{position:absolute;right:54px;top:23px;outline:1px solid #436063;border-radius:22px;box-shadow:0 12px 48px #0006}
    </style><header><svg viewBox="0 0 32 36" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linejoin="round"><path d="M16 2L29 7V16Q29 27 16 34Q3 27 3 16V7Z"/><path d="M9 17l5 5 9-11"/></svg>Шифрус<span>Демо · тестовые данные</span></header>'''
    html+=f'<main><b>{category}</b><h1>{title}</h1><p>{body}</p></main><aside>{note}</aside><footer><label>{i+1:02d} / 09</label>'
    html+=''.join('<i style="background:#68ebca"></i>' if j<=i else '<i></i>' for j in range(len(slides)))
    html+='</footer><img src="data:image/png;base64,'+src+'">'
    wd('url',{'url':'data:text/html;base64,'+base64.b64encode(html.encode()).decode()})
    assert js("return document.images[0].naturalWidth>0 && document.querySelector('main').getBoundingClientRect().bottom<510 && document.querySelector('aside').getBoundingClientRect().bottom<620"),shot
    (frames/f'{i:02}.png').write_bytes(base64.b64decode(wd('screenshot')))
    print(shot)
  finally:
   if session:
    try:req('DELETE',session)
    except Exception:pass
   p.terminate()
   p.wait(timeout=8)
verify('chrome')
