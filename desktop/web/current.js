"use strict";

// The main shield never calls a browser launcher. A separate profile is an
// explicit choice on the Browser page, even after upgrading from 1.4.2.
const cookieCapable=b=>["firefox","firefox-esr","chrome","edge"].includes(familyOf(b));
const isFirefox=b=>familyOf(b).startsWith("firefox");
const included=(data,id)=>!(data?.excluded||[]).includes(id);
function usingCurrent(){
  return state.hasBasic&&!state.separate&&!state.data?.runningBrowserId;
}

let linkState={registered:false,connected:false,state:"",claude:""};
let linkRequest=0,linkBusy=false;
const bridgeOn=()=>linkState.connected&&linkState.state==="on";
const linkEnabled=()=>included(basicData,"browser");
const isLiveSetup=()=>state.hasBasic&&state.view==="setup"&&prepare.dataset.format==="firefox";

function openFirefoxSetup(){
  if(state.busy||linkBusy||!state.data)return;
  state.setupOrigin=state.view;
  changeView("setup");
  // Only an explicit Connect click can register this Windows account.
  if(isLiveSetup()&&!linkState.connected&&!pathField.value&&!linkState.error)prepare.click();
}
function bridgeError(code){
  if(code==="conflict")return word("Another registration is using this name. Nothing was overwritten.","Имя занято другой программой. Её настройки сохранены.");
  if(code==="unavailable")return word("Close other copies of Shifrus and reopen the app.","Закройте другие копии Шифруса и откройте приложение снова.");
  if(state.data?.macBridge&&code==="unsupported")return word("Move Shifrus to Applications and reopen it.","Переместите Шифрус в «Программы» и откройте снова.");
  if(state.data?.macBridge&&code==="write")return word("Could not save the connection. Check folder permissions.","Не удалось сохранить подключение. Проверьте права на папку.");
  if(code==="write")return word("Windows could not save the connection. Check access and try again.","Windows не удалось сохранить подключение. Проверьте права и повторите.");
  if(code==="unsupported")return word("Connecting is available on Windows.","Подключение доступно в Windows.");
  return errors.network;
}
async function requestLink(action,family="firefox"){
  const res=await fetch("/api/"+family,{method:"POST",headers:apiHeaders({"Content-Type":"application/json"}),body:JSON.stringify({action})});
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
async function openSetup(action){
  try{
    const reply=await fetch("/api/setup?"+action,{method:"POST",headers:apiHeaders()});
    return reply.ok;
  }catch{return false}
}
const debugUrl="about:debugging#/runtime/this-firefox";
const firefoxPickerLabel=word("Open Firefox and copy folder path","Открыть Firefox и скопировать путь");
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
const chromiumLinks={};
let chromiumBusy=false, chromiumSequence=0;
function publishChromium(family,result){
  if(JSON.stringify(result)===JSON.stringify(chromiumLinks[family]))return;
  chromiumLinks[family]=result;
  if(basicData&&!basicWriting&&["start","details"].includes(state.view))showBasic(basicData);
  if(state.view==="home")renderCurrent();
}
async function refreshChromium(){
  if(!state.hasBasic||chromiumBusy||document.visibilityState==="hidden"||state.view==="setup")return;
  const serial=++chromiumSequence;
  await Promise.all(["chrome","edge"].map(async family=>{
    const result=await requestLink("status",family).catch(()=>({error:"network"}));
    if(serial===chromiumSequence)publishChromium(family,result);
  }));
}
function chromiumFamily(){
  const family=familyOf(selectedBrowser());
  if(state.view!=="setup"||isLiveSetup())return "";
  if(state.data?.macBridge&&family==="firefox")return family;
  return (state.hasBasic||state.data?.macBridge)&&["chrome","edge"].includes(family)?family:"";
}
async function chromiumLink(action="status"){
  const family=chromiumFamily(), button=el("chromiumLink"), note=el("chromiumNote");
  note.hidden=!family;
  button.hidden=!family||!button.onclick;
  if(!family){++chromiumSequence;return}
  if(chromiumBusy)return;
  if(button.dataset.family!==family){
    button.dataset.family=family;
    button.hidden=true;
    button.onclick=null;
    note.textContent="";
  }
  const serial=++chromiumSequence;
  const name={chrome:"Chrome",edge:"Edge",firefox:"Firefox"}[family];
  const mac=state.data?.macBridge;
  if(action!=="status"){chromiumBusy=true;button.disabled=true}
  try{
    const result=await requestLink(action,family);
    if(serial!==chromiumSequence||family!==chromiumFamily())return;
    publishChromium(family,result);
    const connected=result.connected, ready=result.registered;
    button.hidden=false;
    button.textContent=ready?word("Disconnect ","Отключить ")+name:result.stale?
      word("Update connection","Обновить связь"):mac?word("Connect and enable shield","Подключить и включить щит"):word("Connect ","Подключить ")+name;
    button.onclick=()=>{if(family===chromiumFamily())chromiumLink(ready?"remove":"register")};
    note.classList.toggle("linked",connected&&result.state!=="blocked"&&result.claude!=="blocked");
    note.textContent=connected?name+(result.state==="blocked"||result.claude==="blocked"?
      word(" · check extension settings"," · проверьте настройки расширения"):
      result.state==="on"?word(" · shield active"," · щит включён"):word(" · connected"," · подключён")):
      ready?word("Open Shifrus in the browser and click Connect.","Откройте расширение Shifrus и нажмите «Подключить»."):
      mac?word("Connect this browser to apply the shield and claude.ai filter while Shifrus is open.","Пока Шифрус открыт, в подключённом браузере действуют щит и фильтр для claude.ai."):
      word("Sync the shield with this Windows account.","Синхронизируйте щит с этой учётной записью Windows.");
  }catch(e){
    if(serial===chromiumSequence&&family===chromiumFamily()){
      note.classList.remove('linked');
      note.textContent=bridgeError(e.message);
      button.hidden=true;
    }
  }finally{if(action!=="status"){chromiumBusy=false;button.disabled=false}}
}
function renderLinkSetup(){
  chromiumLink();
  const live=isLiveSetup(),note=el("bridgeNote"),unlink=el("disconnectFirefox");
  const paired=live&&linkState.connected&&!linkState.stale;
  note.hidden=!live;
  el("tabSetup").querySelector("ol").hidden=paired;
  prepare.hidden=paired;
  pathField.hidden=paired||!pathField.value;
  unlink.hidden=!live||!(linkState.registered||linkState.stale);
  if(!live)return;
  const ready=linkState.registered&&!linkState.stale;
  el("step1").textContent=word("In Firefox, click “Load Temporary Add-on”.","В Firefox нажмите «Загрузить временное дополнение».");
  el("step2").textContent=word("In “File name”, press Ctrl+V, then Enter.","В поле «Имя файла» нажмите Ctrl+V, затем Enter.");
  note.textContent=linkState.error?bridgeError(linkState.error):
    linkState.stale?word("Shifrus was moved. Update the connection.","Путь к Shifrus изменился. Обновите связь."):
    linkState.connected?(firefoxFeatures(basicData).some(key=>linkState[key]==="blocked")?
        word("Firefox could not apply the settings. Check for another extension or a browser policy.","Не удалось изменить настройки Firefox. Проверьте, не управляет ли ими другое расширение или политика браузера."):
        word("Firefox is connected. Your sign-ins are kept.","Firefox подключён. Входы на сайтах сохраняются.")):
    ready?word("Until Firefox restarts. Already loaded? Click Shifrus in Firefox.","До перезапуска Firefox. Уже загрузили? Нажмите значок Shifrus в браузере."):
    word("Connect this Windows account. Firefox will receive the settings you choose.","Подключение для вашей учётной записи Windows. Firefox получит выбранные настройки.");
  note.classList.toggle("linked",!!linkState.connected&&!firefoxFeatures(basicData).some(key=>linkState[key]==="blocked"));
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
  info.textContent=ff?word("The add-on works in your current Firefox profile and keeps sign-ins.","Дополнение работает в вашем профиле Firefox и сохраняет входы на сайтах."):
    word("Connect the extension to sync the shield. Set VPN time in the extension.","Подключите расширение для синхронизации щита. Время по VPN включается в расширении.");
  status.classList.toggle("linked",ff?bridgeOn():limited(basicData?.filter));
  status.textContent=!ff?(limited(basicData?.filter)?word("Windows filter active","Фильтр Windows работает"):word("System filter off","Фильтр Windows выключен")):
    linkState.error?bridgeError(linkState.error):
    !enabled?word("Excluded in protection options","Отключено в составе защиты"):
    blocked?word("Firefox settings are managed elsewhere","Настройки Firefox недоступны для изменения"):
    bridgeOn()?word("Firefox protection active","Защита Firefox работает"):
    connected?(basicData?.enabled?word("Waiting for Firefox","Ждём ответ Firefox"):word("Connected · Turn on the shield","Подключено · Включите щит")):
    linkState.stale?word("Update the app location","Обновите путь к Shifrus"):
    linkState.registered?word("Open Shifrus in Firefox to reconnect","Для связи откройте Shifrus в Firefox"):
    word("Firefox add-on required","Требуется дополнение Firefox");
  const browserLink=chromiumLinks[familyOf(b)];
  if(!ff&&browserLink?.registered){
    status.classList.toggle("linked",!!browserLink.connected&&browserLink.state==="on");
    status.textContent=!browserLink.connected?word("Open Shifrus in your browser","Откройте Shifrus в браузере"):
      browserLink.state==="blocked"?word("Check extension settings","Проверьте настройки расширения"):
      browserLink.state==="on"?word("Browser shield active","Щит браузера включён"):word("Connected · Browser shield off","Подключено · Щит браузера выключен");
  }
  const choose=ff&&!enabled;
  const shield=connected&&enabled&&!blocked;
  action.textContent=choose?word("Protection options","Состав защиты"):shield?word("Go to protection","Перейти к защите"):
    !ff?word("Set up extension","Настроить расширение"):
    blocked?word("Check connection","Проверить подключение"):
    linkState.registered?word("Show setup steps","Как подключить"):word("Connect Firefox","Подключить Firefox");
  action.disabled=state.busy;
  action.onclick=choose?openChoices:shield?()=>changeView("start"):ff&&!connected?openFirefoxSetup:()=>changeView("setup");
  const manage=el("currentManage");
  manage.textContent=connected?word("Manage connection","Управление подключением"):word("Protection options","Состав защиты");
  manage.onclick=connected?()=>changeView("setup"):openChoices;
  manage.hidden=choose&&!connected;
}

const loginSwitch=el("startWindows");
el("loginTitle").textContent=word("Start in tray with Windows","Запускать с Windows в трее");
el("loginRow").title=word("Start Shifrus at sign-in without opening a window. The shield stays off after an explicit exit.","При входе в Windows запустится только значок в трее. После выхода защиту нужно включить заново.");
let loginBusy=false;
async function loginAction(action){
  if(loginBusy||!state.hasBasic)return;
  loginBusy=loginSwitch.disabled=true;
  const label=el("loginIssue");
  el("loginRow").hidden=false;
  try{
    const reply=await fetch("/api/login",{method:"POST",headers:apiHeaders({"Content-Type":"application/json"}),
      body:JSON.stringify({action}),signal:AbortSignal.timeout(6000)});
    const data=await readJSONSafe(reply);
    if(!reply.ok||typeof data?.enabled!=="boolean")throw Error();
    loginSwitch.checked=data.enabled;
    const problems={
      moved:word("Turn on to use this copy.","Включите, чтобы обновить путь к программе."),
      conflict:word("Another app uses this entry.","Запись автозапуска занята."),
      location:word("Move the EXE to a permanent local folder.","Перенесите EXE в постоянную папку на ПК.")
    };
    label.textContent=data.error?problems[data.error]||word("Check Windows startup apps.","Проверьте автозагрузку Windows."):"";
    loginSwitch.disabled=["conflict","location","read"].includes(data.error);
  }catch{
    if(action!=="status")loginSwitch.checked=!loginSwitch.checked;
    label.textContent=word("Could not verify startup.","Не удалось проверить автозапуск.");
    loginSwitch.disabled=true;
  }finally{loginBusy=false}
}
loginSwitch.onchange=()=>loginAction(loginSwitch.checked?"enable":"disable");
let choiceSeq=0,choiceData=null;
const controlsToFollow={
  browser:[word("Browser shield","Щит браузера"),word("Filter trackers in linked browsers. Firefox also limits cookies and fingerprinting.","Фильтровать трекеры в подключённых браузерах. В Firefox также ограничить cookie и сбор отпечатка.")],
  claude:[word("Filter trackers on Claude","Фильтр при открытии Claude"),word("Block known third-party trackers on claude.ai in linked browsers.","Блокировать известные сторонние трекеры на claude.ai в подключённых браузерах.")],
  ads:[word("Hide advertising ID","Скрыть рекламный ID"),word("Limit ad personalization in Windows apps.","Ограничить подбор рекламы в приложениях Windows.")],
  offers:[word("Limit personalized tips","Ограничить подбор советов"),word("Keep diagnostics out of suggestions.","Не использовать данные диагностики для советов Windows.")],
  language:[word("Hide language list","Скрыть список языков"),word("Hide preferred languages from sites that use the Windows setting.","Скрыть языки от сайтов, которые используют этот параметр Windows.")],
  usage:[word("Stop counting app launches","Не учитывать запуски программ"),word("Fewer personalized suggestions in Start and Search.","В «Пуске» и поиске будет меньше личных рекомендаций.")]
};
function openChoices(){
  if(state.busy||!state.hasBasic)return;
  changeView("privacy");
}
el("choiceFilter").textContent=word("Tracker filter","Фильтр трекеров");
el("choiceMore").textContent=word("Tools","Инструменты");
el("choiceMore").onclick=()=>{if(!state.busy)showPrivacy("hub")};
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
  box.setAttribute("aria-description",description);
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
  const installed=linkState.connected||linkState.registered||state.data?.browsers?.some(cookieCapable);
  for(const key of ["browser","claude"])followControls[key].parentElement.hidden=!installed;
  const wants=firefoxFeatures(choiceData);
  const connect=wants.length&&!linkState.connected;
  const blocked=wants.some(key=>linkState[key]==="blocked");
  const hint=choiceData.enabled?word("Changes apply immediately","Изменения применяются сразу"):word("Active with the shield","Включатся вместе с защитой");
  label.textContent=choiceData.error?basicError(choiceData.error):hint;
  if(!choiceData.error&&(connect||blocked)){
    const link=pcBtn(connect?connectPrompt:word("Check Firefox","Проверить Firefox"),"link-button");
    link.id="choiceConnect";
    link.title=connect?word("Prepare the add-on for this Windows account","Подготовить дополнение для текущей учётной записи Windows"):link.textContent;
    link.onclick=openFirefoxSetup;
    label.replaceChildren(link);
  }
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
    loginAction("status");
    refreshConnection();
  }
  for(const box of Object.values(followControls))box.disabled=true;
  el("choiceMore").disabled=el("choiceFilter").disabled=true;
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
    el("choiceMore").disabled=el("choiceFilter").disabled=false;
    for(const [id,box] of Object.entries(followControls)){
      box.disabled=!choiceData;
      box.checked=Boolean(choiceData)&&included(choiceData,id);
    }
    choiceSummary();
    if(!next?.revision)el("choiceTip").textContent=basicError(next?.error);
    if(save)refreshConnection(true);
  }
}
