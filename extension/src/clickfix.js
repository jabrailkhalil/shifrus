// Isolated top-frame script. Never reads the clipboard or forwards page text.
(()=>{
  'use strict';
  const api=globalThis.browser?.runtime?.getBrowserInfo?globalThis.browser:globalThis.chrome;
  const flag='shifrusClickFix';
  function suspicious(text){
    const value=text.slice(0,24000).normalize('NFKC').replace(/[\u200b-\u200f\ufeff]/g,'').replace(/\s+/g,' ').toLowerCase();
    const prompt=/(?:\bcaptcha\b|recaptcha|verify (?:that )?you(?: are|'re) (?:a )?human|human verification|проверка безопасности|капч[аиу]|вы (?:человек|не робот))/;
    const run=/(?:\bwin(?:dows)?(?: (?:key|logo))?|⊞|клавиш[ау] windows)\s*(?:\+|и|and)\s*r\b/;
    const paste=/(?:ctrl|control)\s*\+\s*v\b|paste (?:the |a )?(?:command|code)|встав(?:ить|ьте) (?:команду|код)/;
    const confirm=/\benter\b|нажмите ввод/;
    const at=value.search(run);
    if(at<0)return false;
    const block=value.slice(Math.max(0,at-500),at+500);
    return prompt.test(block)&&paste.test(block)&&confirm.test(block);
  }
  let active=false,warning,timer,version=0,dismissed=false;
  const observer=new MutationObserver(schedule);
  function schedule(){
    if(active&&!dismissed&&!timer)timer=setTimeout(check,500);
  }
  function check(){
    timer=0;
    if(!active||dismissed||warning||document.hidden||!document.body)return;
    if(!suspicious(document.body.innerText))return;
    observer.disconnect();
    const ru=api.i18n.getUILanguage().startsWith('ru');
    const host=document.createElement('div');
    host.setAttribute('data-shifrus-warning','clickfix');
    const root=host.attachShadow({mode:'closed'});
    const card=document.createElement('div');
    card.setAttribute('role','alert');
    card.style.cssText='all:initial;display:block;background:#1b1512;color:#fff3e6;font:15px/1.5 system-ui;padding:18px;border:1px solid #ffa75a;border-radius:14px;box-shadow:0 8px 30px #0006';
    card.textContent=ru?'Шифрус · Возможна поддельная CAPTCHA. Не вставляйте команды в окно Windows. Закройте эту вкладку.':
      'Shifrus · Possible fake CAPTCHA. Do not paste commands into Windows Run. Close this tab.';
    const dismiss=document.createElement('button');
    dismiss.textContent=ru?'Скрыть предупреждение':'Dismiss warning';
    dismiss.style.cssText='display:block;margin-top:12px;background:#ffbf7e;color:#20140a;border:none;border-radius:7px;font:600 13px system-ui;cursor:pointer;padding:7px 12px';
    dismiss.onclick=()=>{dismissed=true;host.remove();warning=null};
    card.append(dismiss);
    root.append(card);
    host.style.cssText='all:initial!important;display:block!important;position:fixed!important;top:12px!important;right:12px!important;width:min(410px,92vw)!important;z-index:2147483647!important';
    warning=host;
    document.documentElement.append(host);
  }
  function toggle(on){
    active=on===true;
    if(!active){
      observer.disconnect();clearTimeout(timer);timer=0;
      warning?.remove();warning=null;
      return;
    }
    if(!dismissed&&!warning){
      observer.observe(document.documentElement,{childList:true,subtree:true,characterData:true});
      schedule();
    }
  }
  api.storage.onChanged.addListener((change,area)=>{
    if(area==='local'&&change[flag]){version++;toggle(change[flag].newValue)}
  });
  document.addEventListener('visibilitychange',schedule);
  api.storage.local.get(flag).then(data=>{if(!version)toggle(data[flag])}).catch(()=>{});
})();
