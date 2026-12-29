"use strict";

if(location.hash==="#panel" && window.chrome?.webview){
  const host=window.chrome.webview;
  document.body.classList.add("nativeFrame");
  el("caption").hidden=false;
  const bar=el("dragArea");
  let drag=null;
  bar.addEventListener("pointerdown",e=>{
    if(!e.isPrimary || e.button!==0)return;
    e.preventDefault();
    bar.setPointerCapture(e.pointerId);
    drag={id:e.pointerId,x:e.screenX,y:e.screenY};
    host.postMessage("drag");
  });
  bar.addEventListener("pointermove",e=>{
    if(e.pointerId!==drag?.id || !bar.hasPointerCapture(e.pointerId))return;
    host.postMessage("move:"+Math.round(e.screenX-drag.x)+":"+Math.round(e.screenY-drag.y));
  });
  bar.addEventListener("lostpointercapture",e=>{
    if(e.pointerId!==drag?.id)return;
    drag=null;
    host.postMessage("release");
  });
  for(const [command,label] of [["minimize",word("Minimize","Свернуть")],["close",word("Close","Закрыть")]]){
    const button=el(command+"Panel");
    button.setAttribute("aria-label",label);
    button.title=label;
    button.onclick=()=>host.postMessage(command);
  }
}
el("mainModes").setAttribute("aria-label",word("Main sections","Разделы"));
el("safetyMode").textContent=word("Protection","Защита");
el("browserMode").textContent=word("Browser","Браузер");
el("pcButton").setAttribute("aria-label",word("Settings","Настройки"));
el("safetyMode").onclick=()=>{if(state.view!=="start")changeView("start")};
el("browserMode").onclick=()=>{if(state.view!=="home")changeView("home")};
el("basicDetails").onclick=()=>changeView("details");
el("customizeBasic").textContent=word("Customize protection","Настроить защиту");
el("customizeBasic").onclick=()=>changeView("privacy");
el("basicDetailsTitle").textContent=word("What the shield does","Как работает щит");
let basicData=null, basicSeq=0, basicWriting=false, lastCheck=0;
let profileWarning="";
const cookieCapable=b=>["firefox","firefox-esr","chrome","edge"].includes(familyOf(b));
function quickBrowser(){
  const b=selectedBrowser();
  return b&&!b.custom&&!state.data.runningBrowserId&&!state.data.shieldOnly&&cookieCapable(b)?b:null;
}
// No background launches on status, startup, a second click or a denied UAC.
// Only the explicitly displayed browser can be opened, always in strict mode.
async function openShieldWindow(b){
  try{
    const r=await fetch("/api/local",{method:"POST",headers:apiHeaders({"Content-Type":"application/json"}),
      body:JSON.stringify({browserId:b.id,action:"private"})});
    const result=await readJSONSafe(r);
    if(r.ok)return "";
    return errors[result.lastError]||errors.localFailed;
  }catch{return errors.network}
}
const limited=status=>status==="limited"||status==="reversible";
const available=status=>status==="available"||status==="default";

const basicReasons={
  ads:word("Limits ad tracking across apps.","Скрывает общий ID от приложений."),
  offers:word("Excludes diagnostics from tips.","Советы без учёта данных диагностики."),
  language:word("Sites may use another language.","Сайт может открыться на другом языке."),
  usage:word("Fewer suggestions in Start and Search.","В «Пуске» будет меньше подсказок.")
};
const turnOn=word("Turn on protection","Включить защиту"),turnOff=word("Turn off protection","Отключить защиту");
const finishSetup=word("Apply remaining settings","Включить остальное");
function basicError(key){
  if(key==="changed")return word("Settings changed. Review them and try again.","Настройки изменились. Проверьте их и повторите.");
  if(key==="elevation")return word("Windows needs permission to change the filter.","Для изменения фильтра нужно разрешение Windows.");
  return shieldErrors[key]||pcErrors[key]||errors.network;
}
function basicRows(d){
  const rows=document.createDocumentFragment();
  function add(name,status,detail,on){
    const row=document.createElement("div");
    row.className="basicRow"+(on?" isOn":"");
    const line=pcText("div","");
    line.append(pcText("strong",name),pcText("span",status));
    row.append(line,pcText("p",detail));
    rows.append(row);
  }
  const enabled=limited(d.filter);
  const browser=quickBrowser();
  const filterStatus=d.filter==="unavailable"?optionStatus.unavailable:
    d.alwaysOn&&enabled?word("Always on","Всегда включён"):
    enabled?word("On","Включён"):word("Off","Выключен");
  add(word("Tracker filter","Фильтр трекеров"),filterStatus,d.filter==="empty"?
    word("Select categories in Settings.","Категории можно выбрать в настройках."):
    d.filter==="unavailable"?word("Could not check the Windows filter.","Не удаётся проверить фильтр Windows."):
    word("Tracker domains for this PC","Домены для блокировки на всём ПК")+" · "+d.domains,enabled);
  for(const item of d.items){
    const status=available(item.status)?word("Standard","Стандартно"):
      item.status==="reversible"?word("Limited","Ограничено"):
      item.status==="limited"?word("Pre-existing","Уже ограничено"):optionStatus[item.status];
    add(optionText[item.id][0],status,basicReasons[item.id],limited(item.status));
  }
  if(browser)add(word("Cookie blocking","Запрет cookie"),browserName(browser),
    word("Only the new private window.","Только в новом приватном окне."),false);
  el("basicList").replaceChildren(rows);
  el("basicNote").textContent=d.error?basicError(d.error):d.enabled?
    word("Turning off restores prior settings and leaves your windows open.","Вернём прежние настройки. Окна останутся открытыми."):
    word("Sites can still see your IP.","Сайты по-прежнему видят ваш IP.");
  el("undoBasic").hidden=!d.enabled;
  el("applyBasic").hidden=d.enabled&&!d.canApply;
  el("applyBasic").textContent=d.enabled?finishSetup:word("Turn on protection","Включить защиту");
  el("undoBasic").textContent=word("Turn off protection","Выключить защиту");
}

function basicText(title,description,button,extra=""){
  el("basicTitle").textContent=title;
  el("basicDescription").textContent=description;
  el("powerLabel").textContent=button;
  el("protect").title=button;
  el("basicDetails").title=extra||word("About protection","О защите");
  el("basicDetails").setAttribute("aria-label",el("basicDetails").title);
  el("basicDetails").hidden=!extra;
}

function showBasic(d){
  const ok=Boolean(d?.revision&&d?.items?.length);
  basicData=ok?d:null;
  const root=el("protection");
  root.classList.remove("checking","filling","emptying");
  root.classList.toggle("enabled",ok&&d.enabled);
  root.classList.toggle("partial",Boolean(ok&&d.enabled&&(d.partial||profileWarning)));
  el("protect").disabled=el("applyBasic").disabled=el("undoBasic").disabled=false;
  if(!ok){
    el("protect").removeAttribute("aria-pressed");
    basicText(word("Check unavailable","Проверка недоступна"),basicError(d?.error),word("Retry","Повторить"));
    el("basicList").replaceChildren();
    el("basicNote").textContent=basicError(d?.error);
    el("undoBasic").hidden=el("applyBasic").hidden=true;
    return;
  }
  el("protect").setAttribute("aria-pressed",String(d.enabled));
  basicRows(d);
  const active=limited(d.filter);
  const filter=word(d.domains+" tracker domains","Доменов в фильтре · "+d.domains);
  const n=d.items.filter(item=>limited(item.status)).length;
  const settings=word("Windows privacy · "+n+" of "+d.items.length,"Настройки Windows · "+n+" из "+d.items.length);
  const details=d.enabled&&d.canApply?
    word("See remaining settings","Что ещё включить?"):word("How it works","Как это работает");
  const browser=quickBrowser();
  const title=d.enabled?(d.partial||profileWarning?word("Partially protected","Частичная защита"):active?word("Protection active","Вы под защитой"):word("Windows privacy","Приватность Windows")):
    word("Your privacy","Ваша приватность");
  let text;
  if(d.error)text=basicError(d.error);
  else if(d.enabled&&profileWarning)text=profileWarning;
  else if(d.enabled){
    text=(active?filter:d.filter==="unavailable"?word("Filter unavailable","Фильтр недоступен"):word("Tracker filter off","Фильтр выключен"))+"\n"+settings;
    if(d.canApply)text=word("Some settings are still off. See details for options.","Нажмите на значок информации, чтобы включить остальные настройки.");
    if(active && d.alwaysOn)text=word("Filter stays on when the shield is off.","Фильтр работает независимо от щита.")+"\n"+settings;
  }else if(browser){
    const name=browserName(browser);
    text=(active?word("The filter stays on.","Фильтр работает отдельно."):d.filter==="available"?
      word("Tracker blocking and Windows privacy.","Фильтр трекеров и настройки Windows."):
      word("Windows privacy settings.","Настройки приватности Windows."))+"\n"+
      word("Opens "+name+" without cookies.","Откроем "+name+" без cookie.");
  }else if(active)text=word("The tracker filter stays on. Turn on the shield for Windows privacy settings.","Фильтр работает отдельно. Щит добавит настройки приватности Windows.");
  else if(d.filter==="available")text=word("Block known trackers on this PC and limit ad tracking in Windows.","Щит включит фильтр трекеров и ограничит сбор данных в Windows.");
  else text=word("The shield adjusts Windows privacy. Check the filter in Settings.","Щит настроит приватность Windows. Проверьте фильтр в настройках.");
  basicText(title,text,d.enabled?turnOff:turnOn,details);
}

async function updateBasic(action){
  if(basicWriting||!["start","details"].includes(state.view))return;
  const writing=action!=="status";
  if(writing&&(!basicData||state.busy))return;
  const seq=++basicSeq;
  const browser=action==="apply"&&!basicData?.enabled?quickBrowser():null;
  const payload={action};
  if(writing){
    basicWriting=true;
    payload.revision=basicData.revision;
    state.busy=true;
    ++state.requestId;
    render();
  }
  if(!basicData||writing){
    el("protection").classList.add("checking");
    const undo=action==="undo";
    if(writing)el("protection").classList.add(undo?"emptying":"filling");
    const prompt=writing&&!basicData.alwaysOn&&(undo?limited(basicData.filter):basicData.filter==="available");
    const progress=undo?word("Turning off…","Выключаем…"):writing?word("Turning on…","Включаем…"):word("Checking…","Проверяем…");
    const message=prompt?word("Windows may ask you to approve the filter change.","Windows может запросить разрешение на изменение фильтра."):
      word("Checking Windows settings.","Проверяем настройки Windows.");
    basicText(word("Protection","Защита"),message,progress);
    if(writing){
      el(undo?"undoBasic":"applyBasic").textContent=progress;
      el("basicNote").textContent=message;
    }
  }
  el("protect").disabled=el("undoBasic").disabled=el("applyBasic").disabled=true;
  el("customizeBasic").disabled=writing;
  let result;
  try{
    const r=await fetch("/api/privacy/basic",{method:"POST",headers:apiHeaders({"Content-Type":"application/json"}),body:JSON.stringify(payload)});
    result=await readJSONSafe(r);
    if(writing&&!result?.error){
      profileWarning="";
      if(browser&&result?.enabled)profileWarning=await openShieldWindow(browser);
    }
  }catch{result={error:"network"}}
  finally{
    if(seq===basicSeq){
      if(writing){state.busy=false;basicWriting=false;render()}
      lastCheck=Date.now();
      el("customizeBasic").disabled=false;
      showBasic(result);
      if(writing&&state.view==="details"&&!result?.error)changeView("start");
    }
  }
}
el("protect").onclick=event=>{
  if(event.detail>1)return;
  updateBasic(basicData?(basicData.enabled?"undo":"apply"):"status");
};
el("protect").onkeydown=e=>{if(e.repeat&&["Enter"," "].includes(e.key))e.preventDefault()};
el("undoBasic").onclick=()=>updateBasic("undo");
el("applyBasic").onclick=()=>updateBasic("apply");
window.addEventListener("focus",()=>{
  if(Date.now()-lastCheck>1500&&!state.busy&&document.visibilityState==="visible")updateBasic("status");
});
