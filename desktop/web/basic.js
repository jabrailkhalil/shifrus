"use strict";

if(location.hash==="#panel" && window.chrome?.webview){
  const host=window.chrome.webview;
  document.body.classList.add("nativeFrame");
  el("caption").hidden=false;
  // Only release a hidden WebView when it is safe to rebuild from the service.
  let parkCheck;
  document.addEventListener("visibilitychange",function considerPark(){
    clearTimeout(parkCheck);
    if(!document.hidden)return;
    if(state.view==="privacy" && pcScreen==="Shield" && !el("shieldActions").hidden)return;
    if(state.busy||changing||shieldBusy||linkBusy||loginBusy||basicWriting||state.refreshing){
      parkCheck=setTimeout(considerPark,1000);
      return;
    }
    host.postMessage("park");
  });
  el("caption").insertBefore(el("pcButton"),el("minimizePanel"));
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
function captionActions(tray){
  if(el("caption").hidden)return;
  for(const [id,title] of [
    ["minimizePanel",tray?word("Hide in tray","Свернуть в трей"):word("Minimize","Свернуть")],
    ["closePanel",tray?word("Hide in tray · Right-click Shifrus to quit","В трей · Для выхода нажмите правой кнопкой на Shifrus"):word("Close","Закрыть")]
  ]){
    const button=el(id);
    if(button.title!==title){
      button.title=title;
      button.setAttribute("aria-label",title);
    }
  }
}
el("pcButton").setAttribute("aria-label",word("Settings","Настройки"));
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
const turnOn=word("Turn on","Включить"),turnOff=word("Turn off","Выключить");
const finishSetup=word("Apply remaining settings","Включить остальное");
function basicError(key){
  if(key==="changed")return word("Settings changed. Review them and try again.","Настройки изменились. Проверьте их и повторите.");
  if(key==="elevation")return word("Windows needs permission to change the filter.","Для изменения фильтра нужно разрешение Windows.");
  return shieldErrors[key]||pcErrors[key]||errors.network;
}
// Check the local cache and local routing rules only on the details page.
let auditID=0,auditText="";
async function inspectLocalProtection(d){
  const current=++auditID;
  auditText="";
  el("basicNote").classList.remove("warning");
  const read=async(route,payload)=>{
    const res=await fetch("/api/"+route,{method:"POST",headers:apiHeaders({"Content-Type":"application/json"}),
      body:payload?JSON.stringify(payload):undefined,signal:AbortSignal.timeout(6000)});
    if(!res.ok)throw Error();
    return readJSONSafe(res);
  };
  const [cache,routing]=await Promise.allSettled([
    limited(d.filter)?read("privacy/audit"):Promise.resolve(null),
    read("routes",{browserId:state.selectedBrowserId||""})
  ]);
  if(current!==auditID||basicWriting||state.view!=="details"||basicData?.revision!==d.revision)return;
  const result=cache.value;
  const items=[];
  if(limited(d.filter)){
    const checked=result?.active>0&&!result.error;
    const count=checked?result.verified+" / "+result.active:"";
    const warning=!checked||result.active!==result.verified;
    el("basicNote").classList.toggle("warning",warning);
    if(!checked)items.push(word("DNS cache not verified","Кэш DNS не проверен"));
    else if(result.conflict)items.push(word("Conflicting DNS entries","Конфликты DNS")+" · "+result.conflict);
    else if(result.unknown)items.push(word("DNS verified","Проверено в DNS")+" · "+count);
    else items.push(word("DNS cache","Кэш DNS")+" · "+count);
  }
  if(routing.value?.split)items.push(word("Split routing. The IP time zone may differ from the VPN.","Раздельный маршрут. Пояс по IP может отличаться от пояса VPN."));
  if(items.length){
    auditText=items.join(" · ");
    el("basicNote").textContent=auditText;
  }
}
function basicRows(d){
  const rows=document.createDocumentFragment();
  function add(name,status,detail,on){
    const row=document.createElement("div");
    row.className="basicRow"+(on?" isOn":"");
    const line=pcText("div","");
    line.append(pcText("strong",name),pcText("span",status));
    row.title=detail;
    row.append(line,pcText("p",detail));
    rows.append(row);
  }
  const enabled=limited(d.filter);
  const filterStatus=d.pending?word("Pending · ","В очереди · ")+d.pending:
    d.filter==="unavailable"?optionStatus.unavailable:
    d.alwaysOn&&enabled?word("Independent","Отдельно"):
    enabled?word("On","Включён"):word("Off","Выключен");
  const count=enabled&&d.domains&&d.filter==="reversible"?" · "+d.domains:"";
  add(word("Tracker filter","Фильтр трекеров")+count,filterStatus,d.pending?
    word("Rules awaiting approval","Ждут применения")+" · "+d.pending:
    d.filter==="empty"?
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
  for(const [name,link] of [["Firefox",linkState],["Chrome",chromiumLinks.chrome],["Edge",chromiumLinks.edge]]){
    if(!link?.registered&&!link?.stale&&!link?.connected&&!(name==="Firefox"&&state.data?.browsers?.some(isFirefox)))continue;
    for(const [id,key,title] of [["browser","state",word("Shield","Щит")],["claude","claude","Claude"]]){
      const value=link.connected?link[key]:"";
      const text=!included(d,id)?word("Excluded","Не выбрано"):
        !link.connected?word("Not connected","Нет связи"):value==="on"?word("Active","Активно"):
        value==="blocked"?word("Unavailable","Недоступно"):value==="off"?word("Off","Выключено"):word("Waiting","Ждём ответ");
      add(title+" · "+name,text,controlsToFollow[id][1],included(d,id)&&value==="on");
    }
  }
  el("basicList").replaceChildren(rows);
  el("basicNote").textContent=d.error?basicError(d.error):auditText?auditText:d.enabled?
    word("Turning off restores prior settings and leaves your windows open.","Вернём прежние настройки. Окна останутся открытыми."):
    word("Sites can still see your IP.","Сайты по-прежнему видят ваш IP.");
  el("undoBasic").hidden=!d.enabled;
  el("applyBasic").hidden=d.enabled&&!d.canApply;
  el("applyBasic").textContent=d.pending?syncFilterText:d.enabled?finishSetup:word("Turn on protection","Включить защиту");
  el("undoBasic").textContent=word("Turn off protection","Выключить защиту");
}

function basicText(title,description,button,extra=""){
  el("basicTitle").textContent=title;
  const copy=el("basicDescription");
  copy.textContent=description;
  if(description===connectPrompt||description===syncFilterText){
    const sync=description===syncFilterText;
    const action=pcBtn(description,"link-button");
    action.id=sync?"syncFilter":"connectFromShield";
    copy.textContent="";
    action.title=sync?word("Apply pending Windows rules","Применить ожидающие правила Windows"):word("Prepare the add-on for this Windows account","Подготовить дополнение для текущей учётной записи Windows");
    action.onclick=sync?()=>updateBasic("sync"):openFirefoxSetup;
    copy.append(action);
  }
  el("powerLabel").textContent=button;
  el("protect").setAttribute("aria-label",button);
  el("basicDetails").title=extra||word("About protection","О защите");
  el("basicDetails").setAttribute("aria-label",el("basicDetails").title);
  el("basicDetails").hidden=!extra;
}

const syncFilterText=word("Update filter","Обновить фильтр");
const connectPrompt=word("Connect Firefox","Подключить Firefox");
function firefoxFeatures(d){
  if(!linkState.registered&&!linkState.connected&&!state.data?.browsers?.some(isFirefox))return [];
  return [["browser","state"],["claude","claude"]].filter(([id])=>included(d,id)).map(([,key])=>key);
}
function basicStatus(d){
  const info=word("Protection details","Что работает");
  if(!d.enabled){
    const off=limited(d.filter)?word("Tracker filter still on","Фильтр работает отдельно"):"";
    return [word("Protection off","Защита выключена"),d.pending?syncFilterText:off,turnOn,info];
  }
  const chromeLinks=Object.values(chromiumLinks).filter(link=>link.registered);
  const features=firefoxFeatures(d);
  const pending=features.some(key=>linkState[key]!=="on");
  const browserPending=chromeLinks.some(link=>(included(d,"browser")&&link.state!=="on")||
    (included(d,"claude")&&link.claude!=="on"));
  const pendingWindows=d.partial||d.canApply;
  let title=word("Protection on","Защита включена");
  let detail="";
  if(pendingWindows){
    title=word("Partial protection","Частичная защита");
    detail=d.pending?syncFilterText:word("See details","Проверьте подробности");
  }else if(browserPending){
    title=word("Windows protection","Защита Windows");
    detail=word("Check connected browsers","Проверьте связь с браузерами");
  }else if((!chromeLinks.length||linkState.registered)&&features.length&&(!linkState.connected||pending)){
    title=word("Windows protection","Защита Windows");
    detail=!linkState.connected?connectPrompt:features.some(key=>linkState[key]==="blocked")?
      word("Firefox settings blocked","Firefox не применил настройки"):
      word("Waiting for Firefox…","Ждём ответ Firefox…");
  }
  return [title,detail,turnOff,info];
}

function nothingSelected(d){
  return !d.items.some(item=>included(d,item.id))&&!d.domains&&!(firefoxFeatures(d).length&&linkState.connected)&&
    !((included(d,"browser")||included(d,"claude"))&&Object.values(chromiumLinks).some(link=>link.connected));
}

function showBasic(d){
  const ok=Boolean(d?.revision&&d?.items?.length);
  basicData=ok?d:null;
  const root=el("protection");
  root.classList.remove("checking","filling","emptying");
  const noEffects=ok&&nothingSelected(d);
  root.classList.toggle("enabled",ok&&d.enabled);
  root.classList.toggle("partial",Boolean(ok&&d.enabled&&(d.partial||d.canApply||noEffects||
    firefoxFeatures(d).some(key=>linkState.connected&&linkState[key]==="blocked"))));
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
    labels[1]=firefoxFeatures(d).length&&!linkState.connected?connectPrompt:"";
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
  ++auditID;
  auditText="";
  el("basicNote").classList.remove("warning");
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
    const prompt=action==="sync"||writing&&!basicData.alwaysOn&&(undo?limited(basicData.filter):basicData.filter==="available");
    const progress=action==="sync"?word("Updating…","Обновляем…"):undo?word("Turning off…","Выключаем…"):writing?word("Turning on…","Включаем…"):word("Checking…","Проверяем…");
    const message=prompt?word("Windows may ask you to approve the filter change.","Windows может запросить разрешение на изменение фильтра."):
      word("Checking Windows settings.","Проверяем настройки Windows.");
    basicText(word("Protection","Защита"),prompt?message:"",progress);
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
      if(!writing&&basicData&&!result?.error&&state.view==="details")inspectLocalProtection(basicData);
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
el("applyBasic").onclick=()=>updateBasic(basicData?.pending?"sync":"apply");
window.addEventListener("focus",()=>{
  if(Date.now()-lastCheck>1500&&!state.busy&&document.visibilityState==="visible")updateBasic("status");
});
