"use strict";

// The main shield never calls a browser launcher. A separate profile is an
// explicit choice on the Browser page, even after upgrading from 1.4.2.
const cookieCapable=b=>["firefox","firefox-esr","chrome","edge"].includes(familyOf(b));
const isFirefox=b=>familyOf(b).startsWith("firefox");
const included=(data,id)=>!(data?.excluded||[]).includes(id);
function usingCurrent(){
  return state.hasBasic&&!state.separate&&!state.data?.runningBrowserId;
}

let linkState={registered:false,connected:false,state:""};
let linkRequest=0,linkBusy=false;
const bridgeOn=()=>linkState.connected&&linkState.state==="on";
const linkEnabled=()=>included(basicData,"browser");
const isLiveSetup=()=>state.hasBasic&&state.view==="setup"&&prepare.dataset.format==="firefox";

function bridgeError(code){
  if(code==="conflict")return word("Another registration is using this name. Nothing was overwritten.","Имя занято другой программой. Её настройки сохранены.");
  if(code==="write")return word("Windows could not save the connection. Check access and try again.","Windows не удалось сохранить подключение. Проверьте права и повторите.");
  if(code==="unsupported")return word("Connecting is available on Windows.","Подключение доступно в Windows.");
  return errors.network;
}
async function requestLink(action){
  const res=await fetch("/api/firefox",{method:"POST",headers:apiHeaders({"Content-Type":"application/json"}),body:JSON.stringify({action})});
  const data=await readJSONSafe(res);
  if(!res.ok||data.error||typeof data.registered!=="boolean")throw new Error(data.error||"network");
  return data;
}
function publishLink(next){
  const changed=JSON.stringify(next)!==JSON.stringify(linkState);
  linkState=next;
  if(!changed)return;
  if(basicData&&!basicWriting&&["start","details"].includes(state.view))showBasic(basicData);
  if(state.view==="home")renderCurrent();
  if(isLiveSetup())renderLinkSetup();
  if(state.view==="privacy"&&pcScreen==="Choice")choiceSummary();
}
async function refreshConnection(force=false){
  if(!state.hasBasic||linkBusy||(!force&&document.visibilityState==="hidden"))return;
  const id=++linkRequest;
  try{
    const next=await requestLink("status");
    if(id===linkRequest)publishLink(next);
  }catch(e){
    if(id===linkRequest)publishLink({registered:false,connected:false,state:"",error:e.message});
  }
}
async function changeLink(action){
  if(linkBusy||!isLiveSetup())return false;
  linkBusy=true;
  ++linkRequest;
  const unlink=el("disconnectFirefox");
  unlink.disabled=true;
  el("exportError").hidden=true;
  try{
    publishLink(await requestLink(action));
    if(action==="remove"){
      pathField.value="";
      pathField.hidden=true;
    }
    return true;
  }catch(e){
    el("exportError").textContent=bridgeError(e.message);
    el("exportError").hidden=false;
    return false;
  }finally{linkBusy=false;unlink.disabled=false;renderLinkSetup()}
}
el("disconnectFirefox").textContent=word("Disconnect Firefox","Отключить связь с Firefox");
el("disconnectFirefox").onclick=()=>changeLink("remove");
const debugUrl="about:debugging#/runtime/this-firefox";
const debugPath=pcBtn(debugUrl,"link-button");
debugPath.id="debugPath";
debugPath.title=word("Copy this Firefox address","Скопировать адрес для Firefox");
debugPath.setAttribute("aria-label",debugPath.title+" · "+debugUrl);
debugPath.onclick=async()=>{
  try{
    await navigator.clipboard.writeText(debugUrl);
    debugPath.textContent=word("Address copied","Адрес скопирован");
    setTimeout(()=>{debugPath.textContent=debugUrl},1700);
  }catch{
    const range=document.createRange(),selection=window.getSelection();
    range.selectNodeContents(debugPath);
    selection.removeAllRanges();
    selection.addRange(range);
  }
};
function renderLinkSetup(){
  const live=isLiveSetup(),note=el("bridgeNote"),unlink=el("disconnectFirefox");
  const paired=live&&linkState.connected&&!linkState.stale;
  note.hidden=!live;
  el("tabSetup").querySelector("ol").hidden=paired;
  prepare.hidden=paired;
  pathField.hidden=paired||!pathField.value;
  unlink.hidden=!live||!(linkState.registered||linkState.stale);
  if(!live)return;
  const ready=linkState.registered&&!linkState.stale;
  const step=el("step1");
  if(!step.contains(debugPath)){
    step.replaceChildren(word("In Firefox, open ","В Firefox откройте "),debugPath);
  }
  el("step2").textContent=ready&&pathField.value?
    word("Copy the folder path. Click “Load Temporary Add-on” in Firefox and select manifest.json there.","Скопируйте путь. В Firefox нажмите «Загрузить временное дополнение» и выберите manifest.json в этой папке."):
    word("Set up the connection below. In Firefox, click “Load Temporary Add-on” and select manifest.json from the Shifrus folder.","Подготовьте подключение внизу. В Firefox нажмите «Загрузить временное дополнение» и выберите manifest.json по указанному пути.");
  note.textContent=linkState.error?bridgeError(linkState.error):
    linkState.stale?word("Shifrus was moved. Update the connection.","Путь к Shifrus изменился. Обновите связь."):
    linkState.connected?(linkState.state==="blocked"?
        word("Firefox could not apply the settings. Check for another extension or a browser policy.","Не удалось изменить настройки Firefox. Проверьте, не управляет ли ими другое расширение или политика браузера."):
        word("Connected. The shield controls tracking protection in this profile. Disconnecting restores the previous settings.","Firefox подключён. Щит управляет защитой от отслеживания в вашем профиле. Если отключить связь, вернутся прежние настройки.")):
    ready?word("Windows is ready. Load the add-on in your current Firefox.","Связь настроена. Загрузите дополнение в свой Firefox."):
    word("Registers Shifrus for your Windows account. Only the shield state is sent.","Связь действует для вашей учётной записи Windows. Firefox получает только статус щита.");
  note.classList.toggle("linked",!!linkState.connected&&linkState.state!=="blocked");
  if(!pathField.value)prepare.textContent=linkState.stale?word("Update connection","Обновить связь"):
    ready?word("Show add-on path","Показать путь к дополнению"):word("Set up connection","Настроить связь");
}

el("workspaceMode").setAttribute("aria-label",word("Browser profile","Профиль браузера"));
el("currentMode").textContent=word("Current profile","Мой профиль");
el("separateMode").textContent=word("Separate window","Отдельное окно");
for(const id of ["currentMode","separateMode"])el(id).onclick=()=>{
  if(state.busy||state.refreshing)return;
  state.separate=id==="separateMode";
  state.feedback="";
  render();
};
function renderCurrent(){
  const home=state.view==="home",current=usingCurrent();
  el("workspaceMode").hidden=!state.hasBasic||!home||!!state.data.runningBrowserId;
  el("currentMode").setAttribute("aria-pressed",String(current));
  el("separateMode").setAttribute("aria-pressed",String(!current));
  el("currentMode").disabled=el("separateMode").disabled=state.busy||state.refreshing;
  el("currentSession").hidden=!home||!current;
  if(!home||!current)return;
  const b=selectedBrowser(),ff=isFirefox(b);
  const title=el("currentTitle"),info=el("currentHelp"),status=el("currentStatus");
  const action=el("currentAction");
  const connected=ff&&linkState.connected;
  const enabled=linkEnabled();
  const blocked=connected&&linkState.state==="blocked";
  title.textContent=ff?word("Keep your sign-ins","Без повторного входа"):word("In your open tabs","В открытых вкладках");
  info.textContent=ff?word("Firefox keeps the cookies sites use to sign you in. With the add-on, the shield blocks tracking cookies and separates other third-party cookies by site.",
    "Firefox сохранит cookie для входа. Дополнение заблокирует cookie трекеров, а остальные сторонние cookie разделит по сайтам."):
    word("The Windows filter applies to this browser too. For extra protection on a tab, use the extension there.","Фильтр Windows работает и в этом браузере. Для дополнительной защиты отдельной вкладки установите расширение.");
  status.classList.toggle("linked",ff?bridgeOn():limited(basicData?.filter));
  status.textContent=!ff?(limited(basicData?.filter)?word("Windows filter active","Фильтр Windows работает"):word("System filter off","Фильтр Windows выключен")):
    linkState.error?bridgeError(linkState.error):
    !enabled?word("Excluded in protection options","Отключено в составе защиты"):
    blocked?word("Firefox settings are managed elsewhere","Настройки Firefox недоступны для изменения"):
    bridgeOn()?word("Cookie protection active","Защита cookie работает"):
    connected?(basicData?.enabled?word("Waiting for Firefox","Ждём ответ Firefox"):word("Connected · Turn on the shield","Подключено · Включите щит")):
    linkState.stale?word("Update the app location","Обновите путь к Shifrus"):
    linkState.registered?word("Waiting for the Firefox add-on","Ждём дополнение Firefox"):
    word("Firefox add-on required","Требуется дополнение Firefox");
  const choose=ff&&!enabled;
  const shield=connected&&enabled&&!blocked;
  action.textContent=choose?word("Protection options","Состав защиты"):shield?word("Go to protection","Перейти к защите"):
    !ff?word("Set up extension","Настроить расширение"):
    blocked?word("Check connection","Проверить подключение"):
    linkState.registered?word("Show setup steps","Как подключить"):word("Connect Firefox","Подключить Firefox");
  action.disabled=state.busy;
  action.onclick=choose?openChoices:shield?()=>changeView("start"):()=>changeView("setup");
  const manage=el("currentManage");
  manage.textContent=connected?word("Manage connection","Управление подключением"):word("Protection options","Состав защиты");
  manage.onclick=connected?()=>changeView("setup"):openChoices;
  manage.hidden=choose&&!connected;
}

let choiceSeq=0,choiceData=null;
const controlsToFollow={
  browser:[word("Cookies in Firefox","Cookie в Firefox"),word("Block trackers and keep sign-ins.","Блокировать трекеры, сохранять входы.")],
  ads:[word("Advertising ID","Рекламный ID"),word("Limit ad personalization in apps.","Ограничить подбор рекламы.")],
  offers:[word("Windows tips","Советы Windows"),word("Keep diagnostics out of suggestions.","Не использовать данные диагностики.")],
  language:[word("Language list","Список языков"),word("Hide your preferred languages from sites.","Не сообщать сайтам ваши языки.")],
  usage:[word("App launch history","История запусков"),word("Stop Windows counting launches.","Не учитывать запуски программ.")]
};
function openChoices(){
  if(state.busy||!state.hasBasic)return;
  changeView("privacy");
  showPrivacy("Choice");
}
el("choiceFilter").textContent=word("Tracker categories and exceptions","Категории трекеров и исключения");
el("choiceFilter").onclick=()=>showPrivacy("Shield");
const followControls={};
for(const [id,[title,description]] of Object.entries(controlsToFollow)){
  const label=document.createElement("label");
  label.className="switchLine";
  const copy=document.createElement("span");
  copy.append(pcText("strong",title),pcText("small",description));
  const box=document.createElement("input");
  box.id="follow-"+id;
  box.type="checkbox";
  box.setAttribute("role","switch");
  box.setAttribute("aria-label",title);
  label.title=description;
  box.disabled=true;
  label.append(copy,box);
  followControls[id]=box;
  el("choiceOptions").append(label);
  box.onchange=()=>{
    if(!choiceData||state.busy)return;
    const excluded=Object.keys(followControls).filter(key=>!followControls[key].checked);
    loadChoices(excluded);
  };
}
function choiceSummary(){
  if(!choiceData||state.busy)return;
  const label=el("choiceTip");
  label.textContent=choiceData.error?basicError(choiceData.error):choiceData.enabled?
    word("Changes apply immediately.","Изменения применяются сразу."):
    word("The shield activates these together.","Эти функции включаются вместе со щитом.");
  followControls.browser.previousElementSibling.lastElementChild.textContent=
    linkState.connected?controlsToFollow.browser[1]:word("Connect on the Browser tab.","Подключите во вкладке «Браузер».");
}
async function loadChoices(excluded){
  const save=Array.isArray(excluded),seq=++choiceSeq;
  const payload=save?{action:"configure",revision:choiceData.revision,excluded}:{action:"status"};
  if(save){
    ++state.requestId;
    state.busy=true;
    render();
  }else{
    choiceData=null;
    refreshConnection();
  }
  for(const box of Object.values(followControls))box.disabled=true;
  el("choiceFilter").disabled=true;
  el("choiceTip").textContent=save?word("Saving…","Сохраняем…"):word("Checking…","Проверяем…");
  let next;
  try{
    const r=await fetch("/api/privacy/basic",{method:"POST",headers:apiHeaders({"Content-Type":"application/json"}),body:JSON.stringify(payload)});
    next=await readJSONSafe(r);
  }catch{next={error:"network"}}
  finally{
    if(save){state.busy=false;render()}
    if(seq!==choiceSeq||state.view!=="privacy"||pcScreen!=="Choice")return;
    if(next?.revision)choiceData=basicData=next;
    el("choiceFilter").disabled=false;
    for(const [id,box] of Object.entries(followControls)){
      box.disabled=!choiceData;
      box.checked=Boolean(choiceData)&&included(choiceData,id);
    }
    choiceSummary();
    if(!next?.revision)el("choiceTip").textContent=basicError(next?.error);
    if(save)refreshConnection(true);
  }
}
