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
el("customizeBasic").textContent=word("Protection options","Состав защиты");
el("customizeBasic").onclick=openChoices;
el("basicDetailsTitle").textContent=word("What the shield does","Как работает щит");
let basicData=null, basicSeq=0, basicWriting=false, lastCheck=0;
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
    const used=included(d,item.id);
    add(optionText[item.id][0],used?status:word("Excluded","Не выбрано"),basicReasons[item.id],used&&limited(item.status));
  }
  const want=included(d,"browser");
  const protecting=linkState.connected&&linkState.state==="on";
  add(word("Firefox cookies","Cookie в Firefox"),!want?word("Excluded","Не выбрано"):
    !linkState.connected?word("Not connected","Нет связи"):protecting?word("Protected","Под защитой"):
    linkState.state==="blocked"?word("Unavailable","Недоступно"):word("Connected","Подключено"),
    !linkState.connected?word("Connect it on the Browser tab.","Подключите во вкладке «Браузер»."):
    word("Site sign-ins are kept.","Cookie для входа сохраняются."),protecting);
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
  const copy=el("basicDescription");
  copy.textContent=description;
  if(button===turnOff&&description.endsWith(connectPrompt)){
    const action=pcBtn(connectPrompt,"link-button");
    action.id="connectFromShield";
    copy.textContent=description.slice(0,-connectPrompt.length);
    action.onclick=()=>{state.separate=false;changeView("home")};
    copy.append(action);
  }
  el("powerLabel").textContent=button;
  el("protect").title=button;
  el("basicDetails").title=extra||word("About protection","О защите");
  el("basicDetails").setAttribute("aria-label",el("basicDetails").title);
  el("basicDetails").hidden=!extra;
}

const connectPrompt=word("Connect Firefox for cookie protection","Подключить защиту cookie в Firefox");
function basicStatus(d){
  const selected=d.items.filter(item=>included(d,item.id));
  const n=selected.filter(item=>limited(item.status)).length;
  const os=selected.length?word("Windows · "+n+" of "+selected.length,"Windows · "+n+" из "+selected.length):"";
  const active=limited(d.filter);
  const filter=active?word("Domains · "+d.domains,"Доменов · "+d.domains):"";
  const firefox=included(d,"browser")&&linkState.connected;
  const waiting=firefox&&!["blocked","on"].includes(linkState.state);
  const partial=d.partial||(firefox&&linkState.state==="blocked");
  const extra=word("How it works","Как это работает");
  if(!d.enabled){
    const text=active?word("The tracker filter stays on.","Фильтр работает отдельно."):
      !selected.length?word("Block known trackers.","Блокировка известных трекеров."):
      d.filter==="available"?word("Tracker blocking and Windows privacy.","Фильтр трекеров и настройки Windows."):
      word("Your selected privacy settings.","Выбранные настройки приватности.");
    return [word("Your privacy","Ваша приватность"),text+"\n"+
      word("Keep your tabs and sign-ins.","Оставайтесь в своём профиле."),turnOn,extra];
  }
  let text=[filter,os].filter(Boolean).join("   ·   ");
  const firefoxText=firefox?(waiting?word("Connecting to Firefox…","Проверяем Firefox…"):linkState.state==="blocked"?
    word("Check Firefox settings","Проверьте настройки Firefox"):word("Firefox · Tracker cookies blocked","Firefox · Cookie трекеров заблокированы")):
    included(d,"browser")&&isFirefox(selectedBrowser())?connectPrompt:"";
  let detail=d.canApply?word("See the remaining settings","Посмотрите подробности"):firefoxText;
  if(!detail)detail=active&&d.alwaysOn?word("Filter stays on independently.","Фильтр работает отдельно."):
    word("Your browser stays open.","Браузер остаётся открытым.");
  return [partial?word("Partially protected","Частичная защита"):waiting?word("Applying settings","Включаем защиту"):
    !firefox?word("Windows protection","Защита Windows"):word("Protection active","Защита работает"),[text,detail].filter(Boolean).join("\n"),turnOff,extra];
}

function nothingSelected(d){
  return !d.items.some(item=>included(d,item.id))&&!d.domains&&!(included(d,"browser")&&linkState.connected);
}

function showBasic(d){
  const ok=Boolean(d?.revision&&d?.items?.length);
  basicData=ok?d:null;
  const root=el("protection");
  root.classList.remove("checking","filling","emptying");
  const noEffects=ok&&nothingSelected(d);
  root.classList.toggle("enabled",ok&&d.enabled);
  root.classList.toggle("partial",Boolean(ok&&d.enabled&&(d.partial||noEffects||
    (included(d,"browser")&&linkState.connected&&linkState.state!=="on"))));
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
  const labels=basicStatus(d);
  if(noEffects){
    labels[0]=word("Choose protection","Настройте защиту");
    labels[1]=word("Choose features or connect Firefox.","Выберите функции или подключите Firefox.");
    if(!d.enabled)labels[2]=el("applyBasic").textContent=word("Choose features","Выбрать функции");
  }
  if(d.error)labels[1]=basicError(d.error);
  basicText(...labels);
}

async function updateBasic(action){
  if(basicWriting||!["start","details"].includes(state.view))return;
  const writing=action!=="status";
  if(writing&&(!basicData||state.busy))return;
  const seq=++basicSeq;
  if(action==="apply"&&!basicData.enabled&&nothingSelected(basicData)){openChoices();return}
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
    if(writing&&result?.enabled!==undefined)refreshConnection(true);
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
