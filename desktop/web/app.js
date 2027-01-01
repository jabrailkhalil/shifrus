const state = {
  data: null,
  selectedBrowserId: "",
  busy: false,
  refreshing: false,
  fetchingState: false,
  renderedBrowsersKey: "",
  requestId: 0,
};

const apiToken = document.querySelector('meta[name="app-token"]')?.content || "";
const updateBtn = document.getElementById("updateBtn");
const updateArrowIcon = document.getElementById("updateArrowIcon");
const updateSpinIcon = document.getElementById("updateSpinIcon");
const updateLabel = document.getElementById("updateLabel");
const vpnTimeEl = document.getElementById("vpnTime");
const vpnTzEl = document.getElementById("vpnTz");
const browserList = document.getElementById("browserList");
const ctaBtn = document.getElementById("ctaBtn");
const stopIcon = document.getElementById("stopIcon");
const ctaLabel = document.getElementById("ctaLabel");
const errorText = document.getElementById("errorText");

const langRU = navigator.language.toLowerCase().startsWith("ru");
const word = (en, ru) => langRU ? ru : en;
document.documentElement.lang = langRU ? "ru" : "en";
const el = id => document.getElementById(id);
const setup = el("tabSetup");
const prepare = el("prepareExtension");
const pathField = el("extensionDir");
const choice = el("choiceBtn");
state.syncIP=false;
state.privateMode=true;
state.allowSite=false;
state.routeFallback=false;
state.zone="";
state.policy={};
const iconStore = new Map();
const globe = choice.querySelector(".browser-icon").cloneNode(true);
function browserIcon(b) {
  const box=globe.cloneNode(true);
  if (!b || !state.data.canPick) return box;
  if (!iconStore.has(b.id)) {
    const load=fetch("/api/browser-icon?id="+encodeURIComponent(b.id), {headers:apiHeaders()})
      .then(resp=>resp.ok ? resp.json() : null).catch(()=>null);
    iconStore.set(b.id,load);
  }
  iconStore.get(b.id).then(png=>{
    if(!png || !box.isConnected) return;
    const icon=new Image();
    icon.alt="";
    icon.onload=()=>box.replaceChildren(icon);
    icon.src="data:image/png;base64,"+png;
  });
  return box;
}
const labels = {chrome:"Google Chrome",edge:"Microsoft Edge", yandex:word("Yandex Browser","Яндекс Браузер")};
const familyOf = b => b?.family || b?.id || "";
const browserName = b => b ? (labels[familyOf(b)] || b.name) : "";
const description = b => browserName(b) + (b?.custom ? word(" · Custom"," · Вручную") : "");
const selectedBrowser = () => state.data?.browsers?.find(b => b.id === (state.data.runningBrowserId || state.data.selectedBrowserId));
const errors = {
  privateBusy:word("Your private window is already open. Switch to Firefox.","Приватное окно уже открыто. Перейдите в Firefox."),
  privateDisabled:word("Private windows are disabled by policy. Choose another browser.","Приватные окна запрещены политикой. Выберите другой браузер."),
  privateUnsupported:word("For cookie controls use Firefox, Chrome or Edge.","Для блокировки cookie выберите Firefox, Chrome или Edge."),
  localFailed:word("The profile could not start. Check the browser installation.","Не удалось открыть профиль. Проверьте установку браузера."),
  missing:word("This browser is no longer available. Choose another.","Браузер больше недоступен. Выберите другой."),
  unsupported:word("Choose firefox.exe or a supported Chromium browser executable.","Укажите firefox.exe или EXE браузера на Chromium. Установщики не подходят."),
  invalid:word("Select a browser from the list.","Выберите браузер из списка."),
  running:word("Stop the running profile before switching.","Сначала остановите открытый профиль."),
  picker:word("Could not open the file dialog. Try again.","Не удалось открыть окно выбора файла. Повторите попытку."),
  network:word("Connection to the panel was interrupted. Try again.","Связь с панелью прервалась. Повторите попытку.")
};
Object.assign(state,{view:"home", highlight:0, action:"", feedback:"", intent:"home"});
el("catalogNote").textContent=word("A manual choice stays until you select Auto.","Ручной выбор сохранится, пока вы не вернётесь к «Авто».");
el("tabLabel").textContent=word("Use an open tab","Использовать открытую вкладку");
el("backLabel").textContent=word("Back","Назад");
el("rescanLabel").textContent=word("Refresh list","Найти заново");
el("browseLabel").textContent=word("Browse…","Указать EXE…");
el("browse").title=word("Choose the browser executable, not its shortcut or installer","Выберите файл браузера, а не ярлык или установщик");
el("forgetBrowser").textContent=word("Forget custom path","Забыть путь к EXE");
el("forgetBrowser").title=word("Remove the saved path only. Files and profiles are kept.","Убирает сохранённый путь. Файлы и профили останутся на месте.");
el("emptyList").textContent=word("No browsers found. Install Firefox, Chrome or Edge, then refresh.","Браузеры не найдены. Установите Firefox, Chrome или Edge и повторите поиск.");
el("step1").textContent = word("Prepare the extension and copy the folder path.", "Подготовьте расширение и скопируйте путь.");
el("step3").textContent = word("On the page, click Shifrus in Extensions. Choose Time or Privacy.", "На нужной вкладке нажмите Shifrus в меню расширений. Выберите «Время» или «Защита».");
function setupFor(b) {
  const family=familyOf(b);
  renderLinkSetup();
  if(family.startsWith("firefox")){
    el("setupTitle").textContent=word("Firefox extension","Расширение для Firefox");
    if(!isLiveSetup())el("step1").textContent=word("Prepare the extension. Copy its folder path.","Подготовьте расширение и скопируйте путь.");
    if(!isLiveSetup())el("step2").textContent=word("Open about:debugging#/runtime/this-firefox, click Load Temporary Add-on and select manifest.json in the folder.","В about:debugging#/runtime/this-firefox нажмите «Загрузить временное дополнение» и выберите manifest.json в этой папке.");
    el("step3").textContent=isLiveSetup()?word("Select Shifrus.zip. Leave it zipped.","Выберите Shifrus.zip без распаковки."):word("Click Shifrus in the tab. Load it again after restarting Firefox.","В нужной вкладке нажмите Shifrus. После перезапуска Firefox загрузите дополнение заново.");
    if(state.data?.macBridge)el("step3").textContent=word("Connect below and click Connect in the extension. Reload temporary add-ons after restarting Firefox.","Подключите Firefox кнопкой ниже и нажмите «Подключить» в расширении. После перезапуска Firefox загрузите временное дополнение заново.");
    return;
  }
  el("step1").textContent=word("Prepare the extension and copy the folder path.","Подготовьте расширение и скопируйте путь.");
  el("step3").textContent=word("On the page, click Shifrus in Extensions. Choose Time or Privacy.", "На нужной вкладке нажмите Shifrus в меню расширений. Выберите «Время» или «Защита».");
  if(chromiumFamily())el("step3").textContent=word("Connect the browser below and click Connect in Shifrus. For VPN time open Time.","Подключите браузер кнопкой ниже. В расширении нажмите «Подключить». Время по VPN включается в разделе «Время».");
  const target = family === "edge" ? "edge://extensions" : family==="chrome" || family.startsWith("chromium") ? "chrome://extensions" : "";
  el("setupTitle").textContent = b ? word("Extension for ","Расширение для ") + browserName(b) : word("Chrome or Edge extension","Расширение для Chrome или Edge");
  el("step2").textContent = target
    ? word("Open " + target + ". Enable Developer mode, select Load unpacked and paste the path.",
      "Откройте " + target + ". Включите режим разработчика, нажмите «Загрузить распакованное» и вставьте путь.")
    : word("Open Extensions, enable Developer mode and load the unpacked folder. Tested in Chrome and Edge.",
      "В меню расширений включите режим разработчика и загрузите папку без упаковки. Проверено в Chrome и Edge.");
}

pathField.setAttribute("aria-label", word("Extension folder","Папка расширения"));
pathField.addEventListener("click", () => pathField.select());
prepare.textContent = word("Prepare extension","Подготовить расширение");

function changeView(view, intent="home", last=false) {
  if (state.busy || linkBusy || !state.data) return;
  if (state.data.runningBrowserId && view==="catalog") return;
  const before=state.view;
  if(view!=="setup")state.setupOrigin="";
  if (view==="privacy"&&(before==="start"||before==="home"||before==="details")) state.pcOrigin=before;
  if(before==="privacy") closePrivacy();
  state.view=view;
  state.intent=intent;
  state.feedback="";
  const selected = selectedBrowser();
  const entries = catalogEntries(state.data);
  state.highlight=state.data.autoBrowser?0:selected ? entries.indexOf(selected) : last ? entries.length-1 : 0;
  render();
  if(view==="start"||view==="details") {
    if(view==="details"){
      el("basicList").scrollTop=0;
      el("basicDetailsTitle").focus({preventScroll:true});
    }
    else if(before==="details")el(el("basicDetails").hidden?"protect":"basicDetails").focus({preventScroll:true});
    else if(before==="privacy")el("pcButton").focus({preventScroll:true});
    updateBasic("status");
    return;
  }
  if(view==="routes"||view==="zones"){startRegionPage(view);return}
  if(view==="modes"){el("modeTitle").focus({preventScroll:true});return}
  if(view==="home"&&usingCurrent())refreshConnection(true);
  if(view==="home"&&before!=="catalog"&&before!=="modes"&&before!=="routes"&&before!=="zones")refreshActiveBrowsers();
  if (view === "catalog") {
    (entries.length ? browserList : el("rescan")).focus({preventScroll:true});
    highlightChoice(state.highlight);
  } else if (view==="setup"||view==="privacy") {
    if(view==="privacy") showPrivacy(state.hasBasic?"Choice":"hub"); else el("profileMode").focus();
  } else if (before==="setup") el(usingCurrent()?"currentAction":"tabMode").focus();
  else if (before==="privacy") el("pcButton").focus();
  else if (before==="modes"&&!el("sessionMode").hidden) el("sessionMode").focus();
  else if (before!=="start" && !choice.disabled) choice.focus();
}
choice.addEventListener("click", () => changeView(state.view==="catalog" ? "home" : "catalog"));
choice.addEventListener("keydown",event=>{
  if (["ArrowDown","ArrowUp"].includes(event.key)) {
    event.preventDefault();
    changeView("catalog","home",event.key==="ArrowUp");
  }
});
function backToParent(){
  if(state.busy)return;
  if(state.view==="setup"&&state.setupOrigin){changeView(state.setupOrigin);return;}
  if(state.view==="home"&&state.hasBasic){changeView("start");return;}
  if(state.view==="modes"){++routeSeq;changeView("home");return;}
  if(state.view==="details"){changeView("start");return;}
  if(state.view==="routes"||state.view==="zones"){leaveRegionPage();return}
  if(state.view==="privacy"&&pcScreen==="Shield"&&!el("shieldList").hidden){shieldDetails(false);return;}
  if(state.view==="privacy"&&state.hasBasic&&pcScreen==="Choice")changeView(state.pcOrigin||"start");
  else if(state.view==="privacy"&&state.hasBasic&&["hub","Shield"].includes(pcScreen))showPrivacy("Choice");
  else if(state.view==="privacy" && pcScreen!=="hub")showPrivacy("hub");
  else if(state.view==="privacy")changeView(state.pcOrigin||"home");
  else changeView("home");
}
el("profileMode").addEventListener("click",backToParent);
el("tabMode").addEventListener("click",()=>{
  if (!selectedBrowser() && state.data?.browsers?.length) changeView("catalog","setup");
  else changeView("setup");
});
document.addEventListener("keydown",event=>{
  if (event.key==="Escape" && state.view!=="start" && (state.view!=="home"||state.hasBasic) && !state.busy) {
    event.preventDefault();
    backToParent();
  }
});

prepare.addEventListener("click", async () => {
  const err = el("exportError");
  err.hidden = true;
  if (pathField.value && (!isLiveSetup()||(linkState.registered&&!linkState.stale))) {
    try {
      await navigator.clipboard.writeText(pathField.value);
      if(isLiveSetup()){
        prepare.disabled=true;
        const opened=await openSetup("firefox");
        prepare.disabled=false;
        if(!isLiveSetup())return;
        if(!opened){
          err.replaceChildren(word("Open this address in Firefox, then copy the folder again. ","Откройте в Firefox этот адрес, затем снова скопируйте путь к папке. "),debugPath);
          err.hidden=false;
        }
        prepare.textContent=word("Folder path copied","Путь к папке скопирован");
        setTimeout(()=>{if(isLiveSetup()&&pathField.value)prepare.textContent=firefoxPickerLabel},3000);
        return;
      }
      prepare.textContent = word("Path copied","Путь скопирован");
      setTimeout(() => {prepare.textContent = word("Copy folder path","Скопировать путь");}, 1800);
    } catch {
      pathField.focus();
      pathField.select();
      prepare.textContent = word("Press Ctrl+C or ⌘C","Нажмите Ctrl+C или ⌘C");
    }
    return;
  }
  prepare.disabled = true;
  try {
    const format=prepare.dataset.format;
    const exportFormat=isLiveSetup()?"firefox-zip":format;
    const response = await fetch("/api/extension?format="+exportFormat, {method:"POST", headers:apiHeaders()});
    const result = await readJSONSafe(response);
    if (!response.ok || !result.directory) throw Error();
    if(format!==prepare.dataset.format||state.view!=="setup")return;
    if(isLiveSetup()&&(!linkState.registered||linkState.stale)&&!await changeLink("register"))return;
    if(format!==prepare.dataset.format||state.view!=="setup"||(isLiveSetup()&&linkState.connected))return;
    pathField.value = result.directory;
    pathField.title = result.directory;
    pathField.hidden = false;
    pathField.setAttribute("aria-label",word("Extension folder","Папка расширения"));
    prepare.textContent = isLiveSetup()?firefoxPickerLabel:word("Copy folder path","Скопировать путь");
    renderLinkSetup();
  } catch {
    const folder=prepare.dataset.format==="firefox"?"extension-firefox":"extension";
    err.textContent = word("Could not save files. Use "+folder+" from the ZIP.", "Не удалось записать файлы. Выберите папку "+folder+" из архива.");
    err.hidden = false;
  } finally { prepare.disabled = false; }
});

function apiHeaders(extra = {}) {
  return {
    "X-App-Token": apiToken,
    ...extra,
  };
}

async function readJSONSafe(res) {
  const ct = res.headers.get("content-type") || "";
  if (ct.includes("application/json")) {
    return await res.json();
  }
  const text = (await res.text()).trim();
  throw new Error(text || `HTTP ${res.status}`);
}

const clocks=new Map();
function formatClock(date, tz) {
  try {
    if(!clocks.has(tz)){
      if(clocks.size>32)clocks.delete(clocks.keys().next().value);
      clocks.set(tz,new Intl.DateTimeFormat("ru-RU", {
      timeZone: tz,
      hour: "2-digit",
      minute: "2-digit",
      second: "2-digit",
      hour12: false,
      }));
    }
    return clocks.get(tz).format(date);
  } catch {
    return "--:--:--";
  }
}

function updateClocks() {
  const now = new Date();
  const idle=!!state.data && (!state.hasPreview||!state.data.geo?.timezone) && !state.data.runningBrowserId && !state.busy;
  el("preview").hidden=!idle || !state.syncIP || !!state.data?.runningBrowserId || (!state.policy.site&&!state.policy.serviceOnly);
  if(state.zone&&!state.data?.runningBrowserId) {
    vpnTimeEl.textContent=formatClock(now,state.zone);
    vpnTzEl.textContent=state.zone;
    return;
  }
  if(idle || !state.syncIP && !state.data?.runningBrowserId){
    vpnTimeEl.textContent=formatClock(now,undefined);
    vpnTzEl.textContent=word("Local time","Местное время");
    return;
  }
  const vpnTZ = state.busy && !state.action && !state.data?.runningBrowserId ? "" : state.data?.geo?.timezone;
  if (vpnTZ) {
    vpnTimeEl.textContent = formatClock(now, vpnTZ);
    vpnTzEl.textContent = vpnTZ;
  } else {
    vpnTimeEl.textContent = "--:--:--";
    vpnTzEl.textContent = "";
  }
}

function highlightChoice(i) {
  const options = browserList.children;
  if (!options.length) { browserList.removeAttribute("aria-activedescendant");return; }
  state.highlight = Math.min(Math.max(0,i),options.length-1);
  for (const [index,row] of Array.from(options).entries()) row.classList.toggle("highlight",index===state.highlight);
  const active = options[state.highlight];
  browserList.setAttribute("aria-activedescendant",active.id);
  if (!el("catalog").hidden) active.scrollIntoView({block:"nearest"});
}

function catalogEntries(d){
  const detected=d.browsers||[];
  return d.canPick&&detected.length?[{id:"auto",name:word("Auto","Авто")},...detected]:detected;
}
let activeScan=false;
async function refreshActiveBrowsers(){
  if(!state.data?.canPick||state.data.runningBrowserId||state.busy||state.refreshing||activeScan||!["home","start"].includes(state.view))return;
  const id=++state.requestId;
  activeScan=true;
  try{
    const r=await fetch("/api/browsers",{method:"POST",headers:apiHeaders({"Content-Type":"application/json"}),body:JSON.stringify({action:"active"})});
    if(!r.ok)return;
    const result=await readJSONSafe(r);
    if(!result.appVersion||state.busy||state.refreshing||id!==state.requestId||!["start","home","catalog"].includes(state.view))return;
    const changed=state.data.selectedBrowserId!==result.selectedBrowserId;
    if(changed)state.hasPreview=false;
    state.data=result;
    render();
    if(changed&&state.view==="start"&&basicData&&!basicWriting)showBasic(basicData);
  }catch{ /* Keep the last known choice when discovery is unavailable. */ }
  finally{activeScan=false}
}
window.addEventListener("focus",()=>{if(document.visibilityState==="visible")refreshActiveBrowsers()});
function renderBrowsers(browsers, runningId) {
  const d=state.data;
  if (runningId && state.view==="catalog") state.view="home";
  const selected=selectedBrowser();
  state.selectedBrowserId = selected?.id || "";
  const listing=state.view==="catalog";
  const configuring=state.view==="setup";
  const isMissing=!selected && Boolean(d.selectedBrowserId||d.choiceMissing) && !runningId;
  choice.disabled=state.busy || !!runningId;
  choice.setAttribute("aria-expanded",String(listing));
  choice.classList.toggle("active",Boolean(runningId));
  el("choiceName").textContent = selected ? (d.autoBrowser&&!runningId?word("Auto · ","Авто · "):"")+description(selected) :
    runningId ? word("Running browser","Запущенный браузер") :
    word("Select a browser","Выберите браузер");
  choice.title = selected ? description(selected) : word("Open the list of supported browsers","Открыть список поддерживаемых браузеров");
  el("browserTitle").textContent = listing && state.intent==="setup"
    ? word("Browser for the extension","Браузер для расширения")
    : runningId ? word("Active profile","Активный профиль") : word("Preferred browser","Основной браузер");
  const pc=state.view==="privacy";
  const region=state.view==="routes"||state.view==="zones"||state.view==="modes";
  const start=state.view==="start", details=state.view==="details";
  const primary=start||state.view==="home";
  const modes=state.view==="home" && state.hasBasic;
  captionActions(d.trayAvailable);
  el("protection").hidden=!start;
  el("protectionDetails").hidden=!details;
  el("basicDetailsTitle").hidden=!details;
  document.body.classList.toggle("onStart",start);
  document.body.classList.toggle("withModes",Boolean(modes));
  el("routes").hidden=state.view!=="routes";
  el("zones").hidden=state.view!=="zones";
  document.body.classList.toggle("onHome",state.view==="home");
  el("privacyPage").hidden=!pc;
  el("pcButton").hidden=!d.hasPCPrivacy || !(primary || pc);
  el("pcButton").disabled=state.busy;
  el("browserTitle").hidden = start || configuring || pc || region || modes || details;
  el("profileMode").hidden = !configuring && !pc && !region && !details && !modes;
  el("profileMode").disabled=state.busy;
  updateSettingsButton();
  el("picker").hidden = configuring || pc || region || start || details;
  el("modePanel").hidden=state.view!=="modes";
  const current=usingCurrent();
  renderCurrent();
  el("sessionMode").hidden=state.view!=="home"||Boolean(runningId)||current;
  el("sessionMode").disabled=state.busy||state.refreshing;
  el("sessionName").textContent=sessionTitle();
  el("privateOnly").setAttribute("aria-pressed",String(state.privateMode&&!state.allowSite));
  el("privateSite").setAttribute("aria-pressed",String(state.privateMode&&state.allowSite));
  el("syncIP").setAttribute("aria-pressed",String(state.syncIP));
  el("localOnly").setAttribute("aria-pressed",String(!state.privateMode&&!state.syncIP&&!state.zone));
  el("manualZone").setAttribute("aria-pressed",String(Boolean(state.zone)));
  el("privateSite").disabled=el("privateOnly").disabled=el("localOnly").disabled=el("syncIP").disabled=el("manualZone").disabled=state.busy || state.refreshing;
  el("clockPanel").hidden=el("controls").hidden=state.view!=="home"||current;
  setup.hidden=!configuring;
  if(configuring) {
    const target=state.setupOrigin?{family:"firefox"}:selected;
    const format=familyOf(target).startsWith("firefox")?"firefox":"chromium";
    if(prepare.dataset.format!==format){
      prepare.dataset.format=format;
      pathField.hidden=true;
      pathField.value="";
      el("exportError").hidden=true;
      prepare.textContent=word("Prepare extension","Подготовить расширение");
    }
    setupFor(target);
  }
  el("catalog").hidden=!listing;
  el("tabMode").disabled=state.busy;
  el("browse").hidden=!d.canPick;
  el("forgetBrowser").hidden=!d.hasManual;
  el("rescan").disabled=el("browse").disabled=el("forgetBrowser").disabled=state.busy;
  el("rescanLabel").textContent=state.action==="refresh"?word("Looking…","Ищем…"):word("Refresh list","Найти заново");
  el("browseLabel").textContent=state.action==="browse"?word("Choosing…","Выбор…"):word("Browse…","Указать EXE…");
  browserList.hidden=!browsers.length;
  browserList.setAttribute("aria-disabled",String(state.busy));
  el("emptyList").hidden=!!browsers.length;
  el("catalogNote").hidden=!browsers.length || browsers.length>3 || d.hasManual || !!state.feedback || d.choiceTemporary || isMissing;
  const key=JSON.stringify([browsers,state.selectedBrowserId,d.activeBrowsers,d.autoBrowser]);
  if(state.renderedBrowsersKey!==key) {
    state.renderedBrowsersKey=key;
    choice.querySelector(".browser-icon").replaceWith(browserIcon(selected));
    browserList.replaceChildren();
    for(const [index,b] of catalogEntries(d).entries()) {
      const auto=b.id==="auto";
      const chosen=auto?d.autoBrowser:!d.autoBrowser&&b.id===state.selectedBrowserId;
      const row=document.createElement("div");
      row.id="browserOption"+index;
      row.dataset.browserId=b.id;
      row.dataset.family=familyOf(b);
      row.title=description(b);
      row.setAttribute("role","option");
      row.setAttribute("aria-selected",String(!!chosen));
      row.className=chosen?"selected":"";
      const text=document.createElement("span");
      text.textContent=description(b);
      if(auto)text.append(pcText("small",word("Last active browser or system default","Последний активный или системный")));
      else if(d.activeBrowsers?.includes(b.id))text.append(pcText("small",word("Open","Запущен")));
      row.append(browserIcon(auto?null:b),text);
      row.addEventListener("click",()=>auto?chooseBrowser("auto"):chooseBrowser("select",b.id));
      browserList.append(row);
    }
    highlightChoice(state.highlight);
  }
  return isMissing;
}

browserList.addEventListener("keydown",event=>{
  if (state.busy) return;
  const rows=browserList.children;
  const index=state.highlight;
  switch(event.key) {
    case "ArrowUp":highlightChoice(index-1);break;
    case "ArrowDown":highlightChoice(index+1);break;
    case "Home":highlightChoice(0);break;
    case "End":highlightChoice(rows.length-1);break;
    case "Enter":case " ":rows[index]?.click();break;
    default:{
      if(event.key.length!==1 || event.altKey || event.metaKey || event.ctrlKey) return;
      const prefix=event.key.toLowerCase();
      for(let i=1;i<=rows.length;i++){
        const next=(index+i)%rows.length;
        const row=rows[next];
        if(row.textContent.toLowerCase().startsWith(prefix)||row.dataset.browserId.startsWith(prefix)){highlightChoice(next);break;}
      }
    }
  }
  event.preventDefault();
});

async function chooseBrowser(action,browserId="") {
  if(state.busy||state.data?.runningBrowserId||state.view!=="catalog")return;
  state.busy=true;
  state.action=action;
  state.feedback="";
  ++state.requestId;
  render();
  let next="";
  try{
    const res=await fetch("/api/browsers",{method:"POST",headers:apiHeaders({"Content-Type":"application/json"}),
      body:JSON.stringify({action,browserId,language:langRU?"ru":"en"})});
    const result=await readJSONSafe(res);
    if(!result.appVersion)throw Error();
    if(res.ok && result.choiceResult!=="cancelled" && action!=="select"){
      iconStore.clear();
      state.renderedBrowsersKey="";
    }
    if(result.selectedBrowserId!==state.data?.selectedBrowserId)state.hasPreview=false;
    state.data=result;
    if(!res.ok) state.feedback=errors[result.choiceResult]||errors.network;
    else if(result.choiceResult!=="cancelled" && ["select","browse","auto"].includes(action)) next=state.intent;
    else if(action==="refresh"){
      const n=result.browsers?.length||0;
      state.feedback=n?word("Browsers found · ","Найдено браузеров · ")+n:"";
    }
  } catch { state.feedback=errors.network; }
  finally {
    state.busy=false;
    state.action="";
    if(next)changeView(next);
    else {
      render();
      if(state.view==="catalog"){
        (browserList.hidden ? el("rescan"):browserList).focus({preventScroll:true});
        const current=catalogEntries(state.data).findIndex(b=>b.id===(state.data.autoBrowser?"auto":state.selectedBrowserId));
        highlightChoice(Math.max(0,current));
      }
    }
  }
}
el("browse").addEventListener("click",()=>chooseBrowser("browse"));
el("rescan").addEventListener("click",()=>chooseBrowser("refresh"));
el("forgetBrowser").addEventListener("click",()=>chooseBrowser("forget"));

function locationWarning(d) {
  if (!d.runningBrowserId&&(state.busy||!state.hasPreview)) return "";
  if(d.routeWarning)return word("IP sync paused. Review the route or choose a time zone.","Синхронизация по IP приостановлена. Проверьте маршрут или выберите пояс.");
  if (d.geoUnavailable) {
    const checked = d.lastGeoSuccess && new Date(d.lastGeoSuccess).toLocaleTimeString();
    if (d.runningBrowserId) {
      return word("Location unavailable. The browser may still use the previous time zone.","Регион недоступен. Возможно, браузер сохранил предыдущий пояс.");
    }
    return checked
      ? word("Location unavailable. Last checked at " + checked + ". Try again.","Регион недоступен. Последняя проверка в " + checked + ". Повторите запуск.")
      : word("Could not check the location. Check your connection and try again.","Регион недоступен. Проверьте подключение и повторите запуск.");
  }
  if (d.geo && !d.manualZone && d.geo.hasCoordinates === false) {
    return word("Time zone only. Coordinates are unavailable.","Изменится только пояс. Координаты недоступны.");
  }
  return "";
}

function render() {
  const d = state.data;
  if (!d) return;

  const running = Boolean(d.runningBrowserId);
  const missing = renderBrowsers(d.browsers || [], d.runningBrowserId || "");
  const b = selectedBrowser();
  const privateWindow=state.privateMode&&!running;
  el("privateIntro").hidden=!privateWindow;
  vpnTimeEl.hidden=vpnTzEl.hidden=privateWindow;
  el("privateTitle").textContent=state.routeFallback?word("Local time","Местное время"):state.allowSite?word("Sign in for this session","Вход на время сеанса"):word("No cookies","Без cookie");
  const unsupported=privateWindow&&b&&!cookieCapable(b);
  el("profileHelp").textContent = running
    ? d.manualZone ? word("Fixed time zone. IP checks are off.","Выбранный пояс действует без проверок IP.") : word("Stop this profile to switch browsers.", "Чтобы сменить браузер, остановите профиль.")
    : unsupported ? errors.privateUnsupported
    : b && state.routeFallback ? word("Routes can differ by site. We’ll open a private window without sending your IP to a region service.","Маршрут зависит от сайта. Откроем окно без cookie и запроса региона.")
    : b && privateWindow ? (state.allowSite?
      word("Allow site cookies until you close all private windows of this profile.","Cookie сайта сохранятся, пока вы не закроете все приватные окна этого профиля."):
      word("Sites won’t be able to save cookies in this window. To sign in, choose the sign-in mode.","В новом окне сайты не смогут сохранять cookie. Для авторизации выберите режим «Для входа»."))
    : b && state.zone ? word("Only the profile time zone changes. No IP checks.","Часовой пояс только для профиля. Без запросов по IP.")
    : b && !state.syncIP ? word("Separate profile without an IP lookup.","Отдельный профиль без проверки IP.")
    : b ? word("IP check on launch, then every 15 seconds.","Сервис увидит IP при запуске и каждые 15 секунд.")
    : d.browsers?.length ? word("Choose a browser above to open a separate profile.", "Выберите браузер, чтобы открыть отдельный профиль.")
    : word("Open the list to check for installed browsers.", "Откройте список, чтобы найти установленные браузеры.");
  stopIcon.classList.toggle("hidden", !running);
  ctaBtn.classList.toggle("running", running);
  ctaBtn.disabled = state.busy || state.refreshing || (!running && !b) || Boolean(unsupported);
  ctaLabel.textContent = running ? word("Stop","Остановить")
    : state.busy && !state.action && !state.syncIP ? word("Opening…","Открываем…")
    : state.busy && !state.action ? word("Checking location…","Проверяем регион…")
    : b && privateWindow ? word("Open private window","Открыть приватное окно")
    : b ? word("Open ", "Открыть ") + browserName(b) : word("Open profile","Открыть профиль");
  ctaBtn.title = ctaLabel.textContent;

  const home=state.view==="home";
  el("routeLabel").hidden=!home||!(state.syncIP||state.routeFallback)||running;
  el("routeLabel").textContent=state.policy.site||(state.policy.serviceOnly?word("Service IP only","Только IP сервиса"):word("Check a site","Проверить для сайта"));
  const temporary = d.choiceTemporary && word("Choice saved for this session only.", "Выбор сохранён только до закрытия программы.");
  const early=d.lastError==="browserClosedBeforeReady";
  const warning = home && !usingCurrent() && (early ? word("The browser closed before sync started. Try the installed version or another browser.", "Браузер закрылся до синхронизации. Выберите установленную версию или другой браузер.") : ((state.syncIP || running) && locationWarning(d)) || errors[d.lastError] || (!d.geoUnavailable && d.lastError) || d.updateError);
  const errMsg = state.busy || (!home&&state.view!=="catalog") ? "" :
    (missing && !state.feedback ? errors.missing : state.feedback || warning || temporary || "");
  errorText.textContent = errMsg;
  errorText.classList.toggle("hidden", !errMsg);
  errorText.classList.toggle("neutral", Boolean(errMsg && (errMsg===temporary || state.feedback && !Object.values(errors).includes(errMsg))));

  renderUpdateButton(d);
  updateClocks();
}

function renderUpdateButton(d) {
  const avail = d.updateAvailable || "";
  const status = d.updateStatus || "";
  refreshVersion(d);
  if ((!avail && !status)||state.view==="privacy") {
    updateBtn.classList.add("hidden");
    return;
  }

  updateBtn.classList.remove("hidden");
  const isUpdating = status === "updating" || status === "restarting";
  updateBtn.disabled = state.busy || isUpdating;
  updateArrowIcon.classList.toggle("hidden", isUpdating);
  updateSpinIcon.classList.toggle("hidden", !isUpdating);

  if (status === "restarting") {
    updateLabel.textContent = word("Restarting…","Перезапуск…");
    updateBtn.title = word("Restart with the new version","Перезапуск новой версии");
  } else if (status === "updating") {
    updateLabel.textContent = word("Updating…","Обновление…");
    updateBtn.title = word("Downloading and verifying update","Загрузка и проверка обновления");
  } else {
    updateLabel.textContent = avail;
    updateBtn.title = word("Update to ","Обновить до ") + avail;
  }
}

async function fetchState() {
  if (state.busy || state.fetchingState) return;
  state.fetchingState = true;
  const requestId = state.requestId;
  try {
    const res = await fetch("/api/state", {
      cache: "no-store",
      headers: apiHeaders(),
    });
    if (!res.ok) return;
    const data = await readJSONSafe(res);
    if (state.busy || state.refreshing || requestId !== state.requestId) return;
    const first=!state.data;
    state.data = data;
    if(first){
      state.hasBasic=Boolean(data.basicAvailable);
      if(data.macBridge)el("tabLabel").textContent=word("Connect browser","Подключить браузер");
      if(state.hasBasic&&!data.runningBrowserId)state.view="start";
    }
    render();
    if(first && state.view==="start")updateBasic("status");
    if(first||state.view==="details"||state.view==="home"||state.view==="start")refreshChromium();
    if(state.hasBasic&&(first||isLiveSetup()||linkState.registered||usingCurrent()&&state.view==="home"))refreshConnection();
  } catch {
  } finally {
    state.fetchingState = false;
  }
}

async function refreshGeoOnFocus(preview=false) {
  if (state.refreshing || state.busy || state.view !== "home" || usingCurrent()) return;
  state.refreshing = true;
  el("preview").disabled=true;
  render();
  const requestId = ++state.requestId;
  try {
    const res = await fetch(preview ? "/api/preview" : "/api/refresh", {
      method: "POST",
      headers: apiHeaders({"Content-Type":"application/json"}),
      body:preview ? JSON.stringify({browserId:state.selectedBrowserId,...state.policy}):undefined,
    });
    if (!res.ok) return;
    const data = await readJSONSafe(res);
    if (state.busy || requestId !== state.requestId) return;
    if(preview){state.hasPreview=true;state.feedback=""}
    state.data = data;
    render();
  } catch {
  } finally {
    state.refreshing = false;
    el("preview").disabled=false;
    render();
  }
}

el("preview").textContent=word("Check region by IP","Проверить регион по IP");
el("preview").title=word("Contacts an external IP location service once.","Разовый запрос к внешнему сервису определения региона.");
el("preview").addEventListener("click",()=>refreshGeoOnFocus(true));
window.addEventListener("focus", ()=>{if (state.data?.runningBrowserId) refreshGeoOnFocus();});
document.addEventListener("visibilitychange", () => {
  if (document.visibilityState === "visible" && state.data?.runningBrowserId) {
    refreshGeoOnFocus();
  }
});

updateBtn.addEventListener("click", async () => {
  if (!state.data || state.busy) return;
  const requestId = ++state.requestId;
  const st = state.data.updateStatus || "";
  if (st === "updating" || st === "restarting") return;
  if(state.data.runningBrowserId){
    versionNote.hidden=false;
    versionNote.textContent=word("End the separate session first.","Сначала завершите отдельный сеанс.");
    if(state.view!=="privacy")changeView("privacy");
    return;
  }
  try {
    const res = await fetch("/api/update", {
      method: "POST",
      headers: apiHeaders(),
    });
    const update = await readJSONSafe(res);
    if (state.busy || requestId !== state.requestId) return;
    state.data = update;
    render();
  } catch (err) {
    if (state.data) {
      state.data.updateError = err instanceof Error ? err.message : String(err);
      render();
    }
  }
});

ctaBtn.addEventListener("click", async () => {
  if (usingCurrent() || state.busy || state.refreshing || !state.data || state.view !== "home" || (!state.data.runningBrowserId && !selectedBrowser())) return;
  state.feedback = "";
  state.busy = true;
  // Late polling and focus responses must not undo the result of Start or Stop.
  ++state.requestId;
  render();
  try {
    const running = Boolean(state.data.runningBrowserId);
    const url = running ? "/api/stop" : state.syncIP || state.zone ? "/api/launch" : "/api/local";
    const opts = {
      method: "POST",
      headers: apiHeaders({ "Content-Type": "application/json" }),
    };
    if (!running) {
      opts.body = JSON.stringify({ browserId: state.selectedBrowserId, ...(state.privateMode?{action:state.allowSite?"privateSite":"private"}:state.policy) });
    }
    const res = await fetch(url, opts);
    state.data = await readJSONSafe(res);
    state.hasPreview=state.syncIP&&!res.ok;
    if(res.ok && !running && !state.syncIP&&!state.zone) state.feedback=state.privateMode?
      word("Check the private browsing icon in the new window.","Проверьте значок приватного режима в новом окне."):
      word("Close this profile in the browser.","Закрыть профиль можно в самом браузере.");
    if(res.ok && running)resetRegion();
  } catch (err) {
    if (state.data) {
      state.data.lastError = err instanceof Error ? err.message : String(err);
    }
  } finally {
    state.busy = false;
    render();
  }
});

el("regionChoice").setAttribute("aria-label",word("Profile region","Регион профиля"));
el("sessionMode").onclick=()=>changeView("modes");
el("modeTitle").textContent=word("Separate window","Отдельное окно");
el("modeHint").textContent=word("Sites can still see your IP.","Сайты по-прежнему видят ваш IP.");
const sessionOptions={
  privateOnly:[word("No cookies","Без cookie"),word("For reading sites without signing in.","Для просмотра сайтов без входа.")],
  privateSite:[word("Sign in once","Вход на один сеанс"),word("Allow site cookies for one private session.","Разрешить cookie сайта на один сеанс.")],
  localOnly:[word("Keep sign-ins","Запомнить вход"),word("A separate profile that keeps site data.","Отдельный профиль запоминает ваши входы.")],
  syncIP:[word("Time by IP","Время по IP"),word("Check the route first. If unclear, use a private window.","Сначала проверим маршрут. Если он неясен, откроем приватное окно.")],
  manualZone:[word("Choose time zone","Выбрать часовой пояс"),word("Set the time for a separate profile by city.","Задайте время в отдельном профиле по городу.")]
};
document.addEventListener("DOMContentLoaded",()=>{
  for(const [id,[name,tip]] of Object.entries(sessionOptions)){
    el(id).append(pcText("strong",name));
    el(id).title=tip;
    el(id).setAttribute("aria-description",tip);
  }
});
function sessionTitle(){
  if(state.zone)return word("Time · ","Время · ")+state.zone;
  return sessionOptions[state.privateMode?(state.allowSite?"privateSite":"privateOnly"):state.syncIP?"syncIP":"localOnly"][0];
}

const eventSource = new EventSource(`/api/events?token=${encodeURIComponent(apiToken)}`);
const closeEvents = () => eventSource.close();
window.addEventListener("pagehide", closeEvents);
window.addEventListener("beforeunload", closeEvents);

document.addEventListener("DOMContentLoaded",()=>{
  updateClocks();
  // A hidden tray panel should not poll the local service every two seconds.
  const inTray=()=>document.body.classList.contains("nativeFrame")&&document.hidden;
  setInterval(()=>{if(!inTray())updateClocks()},1000);
  fetchState();
  setInterval(()=>{if(!inTray())fetchState()},2000);
  document.addEventListener("visibilitychange",()=>{
    if(!document.hidden){updateClocks();fetchState()}
  });
});
