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
const bridgeReady=()=>linkState.registered===true&&linkState.connected===true&&
  !linkState.mixed&&!linkState.stale&&!linkState.error;
function firefoxActive(d,key){
  return d?.enabled===true&&bridgeReady()&&included(d,key==="state"?"browser":"claude")&&linkState[key]==="on";
}
const bridgeOn=()=>firefoxActive(basicData,"state");
const linkEnabled=()=>included(basicData,"browser");
const isLiveSetup=()=>state.hasBasic&&state.view==="setup"&&prepare.dataset.format==="firefox";

function openFirefoxSetup(){
  if(state.busy||linkBusy||!state.data)return;
  state.setupOrigin=state.view;
  changeView("setup");
  if(isLiveSetup())refreshConnection(true);
}
function bridgeError(code){
  if(code==="conflict")return word("Another registration is using this name. Nothing was overwritten.","Имя занято другой программой. Её настройки сохранены.");
  if(code==="write")return osWord("Windows could not save the connection. Check access and try again.","Windows не удалось сохранить подключение. Проверьте права и повторите.");
  if(code==="unsupported")return osWord("Connecting is available on Windows.","Подключение доступно в Windows.");
  return errors.network;
}
async function requestLink(action){
  const res=await panelFetch("/api/firefox",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({action})});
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
  unlink.disabled=el("linkInstalled").disabled=true;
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
  }finally{linkBusy=false;unlink.disabled=el("linkInstalled").disabled=false;renderLinkSetup()}
}
el("disconnectFirefox").textContent=word("Disconnect Firefox","Отключить связь с Firefox");
el("disconnectFirefox").title=word("Disconnect locally. The add-on stays in Firefox.","Удалится только локальная связь. Дополнение останется в Firefox.");
el("disconnectFirefox").onclick=()=>changeLink("remove");
el("linkInstalled").onclick=async()=>{
  if(!isLiveSetup()||linkBusy)return;
  if((!linkState.registered||linkState.stale)&&!await changeLink("register"))return;
  await refreshConnection(true);
  renderLinkSetup();
};
async function openSetup(action){
  try{
    const reply=await panelFetch("/api/setup?"+action,{method:"POST"});
    return reply.ok;
  }catch{return false}
}
const debugUrl="about:debugging#/runtime/this-firefox";
const firefoxPickerLabel=word("Open Firefox and copy folder path","Открыть Firefox и скопировать путь");
function extensionPage(family){
  if(family.startsWith("firefox"))return debugUrl;
  if(family==="chrome"||family.startsWith("chromium"))return "chrome://extensions";
  if(family==="edge")return "edge://extensions";
  if(family==="brave")return "brave://extensions";
  if(family==="opera"||family==="operagx")return "opera://extensions";
  if(family==="vivaldi")return "vivaldi://extensions";
  return "";
}
function addressButton(url){
  const button=pcBtn(url,"link-button setupAddress");
  button.title=word("Copy address","Скопировать адрес");
  button.setAttribute("aria-label",button.title+" · "+url);
  let reset;
  button.onclick=async()=>{
    clearTimeout(reset);
    try{
      await navigator.clipboard.writeText(url);
      button.textContent=word("Address copied","Адрес скопирован");
      reset=setTimeout(()=>{button.textContent=url},1700);
    }catch{
      button.textContent=url;
      const range=document.createRange(),selection=window.getSelection();
      range.selectNodeContents(button);
      selection.removeAllRanges();
      selection.addRange(range);
    }
  };
  return button;
}
const debugPath=addressButton(debugUrl);
debugPath.id="debugPath";
const revealPackage=pcBtn("","link-button");
revealPackage.hidden=true;
prepare.after(revealPackage);
revealPackage.onclick=async()=>{
  if(state.view!=="setup"||!pathField.value||revealPackage.hidden||revealPackage.disabled)return;
  const action=isLiveSetup()?"extension-folder":prepare.dataset.format==="firefox"?"firefox-folder":"chromium-folder";
  revealPackage.disabled=true;
  el("exportError").hidden=true;
  const path=pathField.value;
  if(!await openSetup(action)&&state.view==="setup"&&pathField.value===path){
    el("exportError").textContent=word("Could not verify or show the files. Check the folder before installing.","Не удалось проверить или показать файлы. Проверьте папку перед установкой.");
    el("exportError").hidden=false;
  }
  revealPackage.disabled=false;
};
function renderLinkSetup(){
  const live=isLiveSetup(),note=el("bridgeNote"),unlink=el("disconnectFirefox");
  const paired=live&&bridgeReady();
  note.hidden=!live;
  const zipMode=live&&!paired&&!!pathField.value;
  el("tabSetup").querySelector("ol").hidden=live&&!zipMode;
  el("linkInstalled").hidden=!live||paired||zipMode;
  el("zipHint").hidden=paired||(!live&&prepare.dataset.format==="firefox");
  el("zipHint").textContent=!live?
    word("Already installed? Open Shifrus in Extensions. Only use these steps to try the preview.",
         "Уже установили Shifrus? Откройте его в меню расширений. Шаги ниже нужны для тестовой версии."):
    zipMode?
    word("The preview lasts until Firefox restarts.","Тестовая версия действует до перезапуска Firefox."):
    word("No add-on yet? Try the preview until Firefox restarts.","Нет дополнения? Можно попробовать тестовую версию до перезапуска Firefox.");
  prepare.hidden=paired;
  pathField.hidden=paired||!pathField.value;
  revealPackage.hidden=paired||!pathField.value;
  revealPackage.textContent=live?
    (onMac?word("Show ZIP in Finder","Показать ZIP в Finder"):word("Show ZIP in Explorer","Показать ZIP в Проводнике")):
    (onMac?word("Show folder in Finder","Показать папку в Finder"):word("Show folder in Explorer","Показать папку в Проводнике"));
  unlink.hidden=!live||!(linkState.registered||linkState.stale);
  if(!live){prepare.classList.remove("secondarySetup");return}
  const ready=linkState.registered&&!linkState.stale;
  const features=firefoxFeatures(basicData);
  const confirmed=paired&&features.length>0&&features.every(key=>firefoxActive(basicData,key));
  el("linkInstalled").textContent=linkState.stale?word("Update connection","Обновить связь"):
    ready?word("Check connection","Проверить связь"):word("Connect installed add-on","Подключить установленное дополнение");
  el("step1").textContent=word("In Firefox, click “Load Temporary Add-on”.","В Firefox нажмите «Загрузить временное дополнение».");
  el("step2").textContent=onMac?word("Press ⇧⌘G, paste with ⌘V and press Return.","Нажмите ⇧⌘G, вставьте путь через ⌘V и нажмите Return."):word("In “File name”, press Ctrl+V, then Enter.","В поле «Имя файла» нажмите Ctrl+V, затем Enter.");
  note.textContent=linkState.error?bridgeError(linkState.error):
    linkState.stale?word("Shifrus was moved. Update the connection.","Путь к Shifrus изменился. Обновите связь."):
    linkState.mixed?word("Check Shifrus in each open Firefox profile.","Проверьте Shifrus в каждом открытом профиле Firefox."):
    paired?(features.some(key=>linkState[key]==="blocked")?
        word("Firefox could not apply the settings. Check for another extension or a browser policy.","Не удалось изменить настройки Firefox. Проверьте, не управляет ли ими другое расширение или политика браузера."):
        !basicData?word("Connected. Checking shield settings.","Связь есть. Проверяем настройки щита."):
        !features.length?word("Firefox excluded in protection options.","Firefox отключён в составе защиты."):
        !basicData.enabled&&features.every(key=>linkState[key]==="off")?word("Firefox connected · Shield off","Firefox подключён · Щит выключен"):
        !confirmed?
        word("Connected. Waiting for Firefox to confirm its settings.","Связь есть. Ждём подтверждения настроек от Firefox."):
        word("Firefox confirmed the selected settings.","Firefox подтвердил выбранные настройки.")):
    ready?word("Waiting for the add-on. Click Shifrus in the Firefox profile you use.","Ожидаем ответ. Нажмите значок Shifrus в нужном профиле Firefox."):
    word("Already installed Shifrus in Firefox? Connect it here, then click its icon in Firefox.","Уже установили Shifrus? Подключите дополнение здесь и нажмите его значок в Firefox.");
  note.classList.toggle("linked",confirmed);
  prepare.classList.toggle("secondarySetup",!zipMode);
  if(!pathField.value)prepare.textContent=word("Prepare temporary ZIP","Подготовить временный ZIP");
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
  if(!b){
    const empty=!state.data?.browsers?.length;
    title.textContent=empty?word("No browsers found","Браузеры не найдены"):word("Choose a browser","Выберите браузер");
    info.textContent=empty?el("emptyList").textContent:word("Pick a browser to see the available options.","Выберите браузер, чтобы увидеть доступные настройки.");
    status.textContent="";status.classList.remove("linked");
    action.disabled=state.busy;
    action.textContent=empty?word("Refresh list","Найти заново"):title.textContent;
    action.onclick=()=>{changeView("catalog");if(empty)chooseBrowser("refresh")};
    el("currentManage").hidden=true;
    return;
  }
  const connected=ff&&bridgeReady();
  const enabled=linkEnabled();
  const blocked=connected&&linkState.state==="blocked";
  title.textContent=ff?word("Keep your sign-ins","Без повторного входа"):word("In your open tabs","В открытых вкладках");
  info.textContent=ff?word("The add-on works in your current Firefox profile and keeps sign-ins.","Дополнение работает в вашем профиле Firefox и сохраняет входы на сайтах."):
    word("The extension can block ads, filter trackers and adjust page time.","В расширении можно блокировать рекламу и трекеры, менять время на страницах.");
  status.classList.toggle("linked",ff?bridgeOn():limited(basicData?.filter));
  status.textContent=!ff?(limited(basicData?.filter)?osWord("Windows filter active","Фильтр Windows работает"):word("System filter off","Системный фильтр выключен")):
    linkState.error?bridgeError(linkState.error):
    !enabled?word("Excluded in protection options","Отключено в составе защиты"):
    linkState.mixed?word("Check all open Firefox profiles","Проверьте все открытые профили Firefox"):
    blocked?word("Firefox settings are managed elsewhere","Настройки Firefox недоступны для изменения"):
    bridgeOn()?word("Cookie protection active","Защита cookie работает"):
    connected?(basicData?.enabled?word("Waiting for Firefox","Ждём ответ Firefox"):word("Connected · Turn on the shield","Подключено · Включите щит")):
    linkState.stale?word("Update the app location","Обновите путь к Shifrus"):
    linkState.registered?word("Open Shifrus in Firefox to reconnect","Для связи откройте Shifrus в Firefox"):
    word("Firefox add-on required","Требуется дополнение Firefox");
  const choose=ff&&!enabled;
  const shield=connected&&enabled&&!blocked&&!linkState.mixed;
  action.textContent=choose?word("Protection options","Состав защиты"):shield?word("Go to protection","Перейти к защите"):
    !ff?word("Set up extension","Настроить расширение"):
    (blocked||linkState.mixed)?word("Check connection","Проверить подключение"):
    linkState.registered?word("Show setup steps","Как подключить"):word("Connect Firefox","Подключить Firefox");
  action.disabled=state.busy;
  action.onclick=choose?openChoices:shield?()=>changeView("start"):ff&&!connected?openFirefoxSetup:()=>changeView("setup");
  const manage=el("currentManage");
  manage.textContent=connected?word("Manage connection","Управление подключением"):word("Protection options","Состав защиты");
  manage.onclick=connected?()=>changeView("setup"):openChoices;
  manage.hidden=choose&&!connected;
}

const loginSwitch=el("startWindows");
el("loginTitle").textContent=onMac?word("Open in menu bar at login","Запускать в строке меню при входе"):word("Start in tray with Windows","Запускать с Windows в трее");
el("loginRow").title=onMac?word("Show Shifrus in the menu bar at login. Quitting restores your settings.","При входе Shifrus появится в строке меню. Выход из программы вернёт прежние настройки."):word("Start Shifrus at sign-in without opening a window. The shield stays off after an explicit exit.","При входе в Windows запустится только значок в трее. После выхода защиту нужно включить заново.");
let loginBusy=false;
async function loginAction(action){
  if(loginBusy||!state.hasBasic)return;
  loginBusy=loginSwitch.disabled=true;
  const label=el("loginIssue");
  el("loginRow").hidden=false;
  try{
    const reply=await panelFetch("/api/login",{method:"POST",headers:{"Content-Type":"application/json"},
      body:JSON.stringify({action}),signal:AbortSignal.timeout(6000)});
    const data=await readJSONSafe(reply);
    if(!reply.ok||typeof data?.enabled!=="boolean")throw Error();
    loginSwitch.checked=data.enabled;
    const problems={
      moved:word("Turn on to use this copy.","Включите, чтобы обновить путь к программе."),
      conflict:word("Another app uses this entry.","Запись автозапуска занята."),
      location:onMac?word("Move Shifrus.app to Applications and check access to Login Items.","Перенесите Shifrus.app в «Программы» и проверьте доступ к объектам входа."):word("Move the EXE to a permanent local folder.","Перенесите EXE в постоянную папку на ПК.")
    };
    label.textContent=data.error?problems[data.error]||osWord("Check Windows startup apps.","Проверьте автозагрузку Windows."):"";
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
  browser:[word("Block tracking cookies","Блокировать cookie трекеров"),word("Firefox keeps the cookies needed to sign in.","В Firefox останутся cookie для входа на сайты.")],
  claude:[word("Filter trackers on Claude","Фильтр при открытии Claude"),word("Block known third-party trackers on claude.ai in Firefox.","Блокировать известные сторонние трекеры на claude.ai в Firefox.")],
  ...(onMac?macOptions:{
  ads:[word("Hide advertising ID","Скрыть рекламный ID"),osWord("Limit ad personalization in Windows apps.","Ограничить подбор рекламы в приложениях Windows.")],
  offers:[word("Limit personalized tips","Ограничить подбор советов"),word("Keep diagnostics out of suggestions.","Не использовать данные диагностики для советов Windows.")],
  language:[word("Hide language list","Скрыть список языков"),osWord("Hide preferred languages from sites that use the Windows setting.","Скрыть языки от сайтов, которые используют этот параметр Windows.")],
  usage:[word("Stop counting app launches","Не учитывать запуски программ"),word("Fewer personalized suggestions in Start and Search.","В «Пуске» и поиске будет меньше личных рекомендаций.")]
  })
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
  const installed=linkState.connected||linkState.registered||state.data?.browsers?.some(isFirefox);
  for(const key of ["browser","claude"])followControls[key].parentElement.hidden=!installed;
  const wants=firefoxFeatures(choiceData);
  const connect=wants.length&&!linkState.connected&&!linkState.mixed;
  const blocked=wants.some(key=>linkState.mixed||linkState[key]==="blocked"||
    choiceData.enabled&&!firefoxActive(choiceData,key));
  const hint=choiceData.enabled?word("Changes apply immediately","Изменения применяются сразу"):word("Active with the shield","Включатся вместе с защитой");
  label.textContent=choiceData.error?basicError(choiceData.error):hint;
  if(!choiceData.error&&(connect||blocked)){
    const link=pcBtn(connect?connectPrompt:word("Check Firefox","Проверить Firefox"),"link-button");
    link.id="choiceConnect";
    link.title=connect?osWord("Prepare the add-on for this Windows account","Подготовить дополнение для текущей учётной записи Windows"):link.textContent;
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
    const r=await panelFetch("/api/privacy/basic",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify(payload)});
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
