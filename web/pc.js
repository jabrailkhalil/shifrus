"use strict";

const pcName=word("PC privacy","Приватность ПК");
el("pcLabel").textContent=pcName;
el("pcButton").title=word("Manage Windows privacy, permissions and web profiles","Настройки Windows, разрешения и отдельный профиль для Claude");
el("pcButton").addEventListener("click",()=>changeView("privacy"));
let pcScreen="hub",pcRequest=0;

const pcScreens={
  Shield:[word("Tracker filter","Фильтр трекеров"),word("Background protection for Windows","Фоновая защита Windows"),"m12 2 8 3v6c0 5-4 9-8 11-4-2-8-6-8-11V5z M8 12l3 3 5-6"],
  Options:[word("Windows privacy","Приватность Windows"),word("Personalization and activity","Персонализация и история запусков"),"M4 6h7m4 0h5M4 12h2m4 0h10M4 18h10m4 0h2 M15 6a2 2 0 1 1-4 0 2 2 0 1 1 4 0M10 12a2 2 0 1 1-4 0 2 2 0 1 1 4 0M18 18a2 2 0 1 1-4 0 2 2 0 1 1 4 0"],
  Web:[word("Claude in your browser","Claude в браузере"),word("Separate profile, no desktop client","Отдельный профиль без Claude Desktop"),"M3 5h18v14H3zM3 9h18M6 7h.1M9 7h.1M9 14h6m-2-2 2 2-2 2"],
  Links:[word("Access and activity","Доступ и активность"),word("Permissions and recent use","Разрешения и обращения за 7 дней"),"M5 10h14v11H5zM8 10V7a4 4 0 0 1 8 0v3M12 14v3"],
  Net:[word("Network connections","Подключения к сети"),word("See apps with open TCP connections","Какие программы подключены сейчас"),"M3 13h4l3-7 4 12 3-7h4M4 4h16M4 21h16"],
  Offline:[word("Offline isolation","Изоляция без сети"),word("Run a portable tool or prepare Sandbox","Отдельный EXE или Песочница Windows"),"m12 2 9 5v10l-9 5-9-5V7zM3 7l9 5 9-5m-9 5v10"]
};
function pcIcon(path){
  const ns="http://www.w3.org/2000/svg";
  const svg=document.createElementNS(ns,"svg"), line=document.createElementNS(ns,"path");
  for(const [key,value] of Object.entries({viewBox:"0 0 24 24",fill:"none",stroke:"currentColor","aria-hidden":"true","stroke-width":"1.65","stroke-linecap":"round","stroke-linejoin":"round"}))svg.setAttribute(key,value);
  line.setAttribute("d",path);
  svg.append(line);
  return svg;
}
function pcText(tag,text){
  const e=document.createElement(tag);
  e.textContent=text;
  return e;
}
function pcBtn(label,cls="sub-btn"){
  const button=pcText("button",label);
  button.className=cls;
  button.type="button";
  return button;
}
el("privacyHub").setAttribute("aria-label",pcName);
for(const [id,[title,description,symbol]] of Object.entries(pcScreens)){
  const button=pcBtn("","pcCard");
  button.id="nav"+id;
  const left=document.createElement("span");
  left.className="pcIcon";
  left.append(pcIcon(symbol));
  const content=document.createElement("span");
  content.append(pcText("strong",title),pcText("small",description));
  button.append(left,content,pcIcon("m9 6 6 6-6 6"));
  button.addEventListener("click",()=>showPrivacy(id));
  el("privacyHub").append(button);
}
function pcStatus(text){
  el("pcStatus").textContent=text;
  el("pcStatus").hidden=!text;
}
function closePrivacy(){
  leaveShield();
  clearIsolationScreens();
  clearPCResults();
  el("wsbDirectory").value="";
  el("wsbDirectory").hidden=true;
  el("settingRows").replaceChildren();
  el("webLaunch").replaceChildren();
}
function showPrivacy(id){
  const previous=pcScreen;
  closePrivacy();
  pcScreen=id;
  el("pcTitle").textContent=id==="hub"?pcName:pcScreens[id][0];
  el("privacyHub").hidden=id!=="hub";
  for(const key of Object.keys(pcScreens))el("privacy"+key).hidden=key!==id;
  el("privacyPage").scrollTop=0;
  if(id==="Shield"||id==="hub")loadShield();
  if(id==="Options")loadOptions();
  if(id==="Web")renderWeb();
  if(id==="Links")toggleActivity(false);
  if(id==="Offline"){
    toggleSandbox(false);
    el("offlineTip").textContent=state.data.sandboxLauncher
      ?word("Open the folder in Windows Sandbox. The configuration only applies to this session.","Для запуска нужна Песочница Windows. Ограничения действуют только внутри неё.")
      :word("Windows Sandbox launcher not found. You can prepare a folder, but the file may not open on this PC.","Песочница Windows не найдена. Папку можно подготовить, но файл на этом ПК может не открыться.");
  }
  if(id==="hub" && previous!=="hub")el("nav"+previous).focus({preventScroll:true});
  else el("pcTitle").focus({preventScroll:true});
}

const optionText={
  ads:[word("Advertising ID","Рекламный ID"),word("Restrict apps from using the Windows ad ID. Ads may still appear.","Ограничить рекламный ID Windows для приложений. Реклама останется.")],
  offers:[word("Personalized offers","Личные предложения"),word("Stop using diagnostics to tailor offers. Diagnostic uploads are separate.","Не использовать диагностику для предложений. Отправка данных настраивается отдельно.")],
  language:[word("Language list","Список языков"),word("Limit access to your Windows language list. Sites may choose another language.","Ограничить доступ сайтов к списку языков Windows. Язык страницы может измениться.")],
  usage:[word("App launches","История запусков"),word("Limit launch tracking. Start and Search may show fewer suggestions.","Сократить учёт запусков. В «Пуске» и поиске может стать меньше подсказок.")]
};
const optionStatus={
  external:word("Changed outside Shifrus","Изменено вне Shifrus"),
  managed:word("Managed by policy","Задано политикой"),
  limited:word("Already restricted","Уже ограничено"),
  reversible:word("Restricted by Shifrus","Ограничено в Shifrus"),
  available:word("Allowed","Разрешено"),
  default:word("Windows default","Как в Windows"),
  unavailable:word("Unavailable","Недоступно")
};
const pcErrors={
  history:word("Undo data is unavailable. Check file access and refresh.","Не удалось прочитать или сохранить откат. Проверьте доступ к файлам и обновите список."),
  write:word("Windows did not allow the change.","Windows не разрешила изменить настройку."),
  changed:word("The setting changed. Check the refreshed value.","Значение изменилось. Проверьте обновлённый статус."),
  verify:word("Could not verify the new value. Refresh to check.","Не удалось подтвердить результат. Обновите список."),
  missing:word("Browser unavailable. Refresh the browser list.","Браузер недоступен. Обновите список браузеров."),
  launch:word("Could not start this browser. Check for an open profile.","Не удалось запустить браузер. Возможно, профиль уже открыт.")
};
const pcUnavailable=word("Action unavailable. Please try again.","Действие недоступно. Повторите попытку.");
el("pcTip").textContent=word("Only your Windows account. You can undo each change.","Только ваша учётная запись. Каждое изменение можно отменить.");
el("recheck").textContent=word("Refresh status","Обновить статус");
el("recheck").addEventListener("click",()=>loadOptions());
let changing=false;
function renderOptions(items){
  const rows=el("settingRows");
  rows.replaceChildren();
  for(const item of items){
    const labels=optionText[item.id];
    if(!labels)continue;
    const row=document.createElement("article");
    row.className="pcSetting";
    const text=document.createElement("div");
    const status=pcText("small",optionStatus[item.status]);
    status.className="pcState "+item.status;
    text.append(pcText("strong",labels[0]),status);
    row.append(text);
    const action=({reversible:"restore",available:"limit",default:"limit",external:"discard"})[item.status];
    if(action){
      const label=action==="limit"?word("Restrict","Ограничить"):action==="restore"?word("Undo","Вернуть"):word("Forget undo","Забыть откат");
      const button=pcBtn(label);
      button.id="protect-"+item.id;
      button.title=action==="discard"?word("Remove the old undo entry without changing Windows.","Удалить старую запись отката. Windows останется без изменений."):labels[0]+" · "+label;
      button.setAttribute("aria-label",labels[0]+" · "+label);
      button.addEventListener("click",()=>loadOptions({action,id:item.id,expected:item.value}));
      row.append(button);
    }
    const explanation=pcText("p",labels[1]);
    row.append(explanation);
    rows.append(row);
  }
}
async function loadOptions(payload={action:"read"}){
  if(changing){
    el("pcTip").textContent=word("Waiting for Windows…","Ожидание Windows…");
    return;
  }
  const seq=++pcRequest;
  changing=true;
  const normal=word("Only your Windows account. You can undo each change.","Только ваша учётная запись. Каждое изменение можно отменить.");
  const report=el("pcTip");
  report.textContent=payload.action==="read"?word("Checking settings…","Проверяем настройки…"):word("Saving…","Сохранение…");
  el("recheck").disabled=true;
  for(const btn of el("settingRows").querySelectorAll("button"))btn.disabled=true;
  const y=el("privacyPage").scrollTop;
  const keyboard=document.activeElement?.matches(":focus-visible");
  try{
    const reply=await fetch("/api/privacy/controls",{method:"POST",headers:apiHeaders({"Content-Type":"application/json"}),body:JSON.stringify(payload)});
    const data=await readJSONSafe(reply);
    if(seq!==pcRequest)return;
    if(!data.items&&!data.error)throw Error();
    renderOptions(data.items||[]);
    report.textContent=data.error ? pcErrors[data.error]||pcUnavailable : normal;
    el("privacyPage").scrollTop=y;
    if(keyboard && payload.id) el("protect-"+payload.id)?.focus({preventScroll:true});
    if(data.error)el("privacyPage").scrollTop=0;
  }catch{
    if(seq===pcRequest){el("settingRows").replaceChildren();report.textContent=pcUnavailable;}
  }finally{
    changing=false;
    el("recheck").disabled=false;
    if(seq!==pcRequest && state.view==="privacy" && pcScreen==="Options")loadOptions();
  }
}

el("webTip").textContent=word("Open claude.ai in a separate profile. New profiles deny precise location by default.",
  "Откройте claude.ai в отдельном профиле. В новом профиле доступ к точной геопозиции закрыт по умолчанию.");
el("webNotice").textContent=word("The site sees your public IP and may infer VPN use. To use only the browser, quit Claude Desktop and check startup apps.",
  "Сайт видит внешний IP и может определить VPN. Чтобы пользоваться только веб-версией, закройте Claude Desktop и проверьте автозагрузку.");
function renderWeb(){
  const allowed=state.data.webBrowsers||[];
  const browsers=(state.data.browsers||[]).filter(b=>allowed.includes(b.id));
  const first=selectedBrowser()?.id;
  browsers.sort((a,b)=>Number(b.id===first)-Number(a.id===first));
  const list=el("webLaunch");
  if(!browsers.length)list.append(pcText("p",word("Choose Firefox, Chrome or Edge in the main panel first.","Сначала добавьте Firefox, Chrome или Edge на главной панели.")));
  for(const b of browsers){
    const button=pcBtn("","sub-btn");
    const label=word("Open in ","Открыть в ")+description(b);
    button.append(browserIcon(b),pcText("span",label));
    button.addEventListener("click",async()=>{
      if(pcScreen!=="Web"||state.view!=="privacy")return;
      const seq=++pcRequest;
      for(const row of list.children)row.disabled=true;
      pcStatus(word("Opening browser…","Открываем браузер…"));
      try{
        const reply=await fetch("/api/privacy/claude",{method:"POST",headers:apiHeaders({"Content-Type":"application/json"}),body:JSON.stringify({browserId:b.id})});
        const data=await readJSONSafe(reply);
        if(seq!==pcRequest)return;
        if(!reply.ok)pcStatus(pcErrors[data.error]||pcUnavailable);
        else pcStatus(word("Check the browser window.","Перейдите в окно браузера."));
      }catch{if(seq===pcRequest)pcStatus(pcUnavailable);}
      finally{if(seq===pcRequest)for(const row of list.children)row.disabled=false;}
    });
    list.append(button);
  }
}

for(const [en,ru] of [
  ["Each click creates a new folder.","Кнопка внизу создаёт новую папку."],
  ["Put only the files for this session in Input. They will be shared read-only.","В Input положите только файлы для проверки. Они будут доступны из песочницы только для чтения."],
  ["Open Shifrus-Offline.wsb. Network, clipboard, camera and microphone are disabled in this configuration.","Откройте Shifrus-Offline.wsb. В настройках отключены сеть, общий буфер, камера и микрофон."],
  ["After closing Sandbox, remove the copies in Input.","После закрытия песочницы удалите копии из Input."]
])el("offlineSteps").append(pcText("li",word(en,ru)));
el("wsbDirectory").setAttribute("aria-label",word("Workspace folder","Папка песочницы"));
el("wsbDirectory").addEventListener("click",()=>el("wsbDirectory").select());
el("createWSB").textContent=word("Prepare folder","Подготовить папку");
el("createWSB").addEventListener("click",async()=>{
  const seq=++pcRequest;
  el("createWSB").disabled=true;
  try{
    const reply=await fetch("/api/privacy/offline",{method:"POST",headers:apiHeaders()});
    const result=await readJSONSafe(reply);
    if(seq!==pcRequest)return;
    if(!reply.ok||!result.directory)throw Error();
    el("wsbDirectory").value=result.directory;
    el("wsbDirectory").hidden=false;
    el("wsbDirectory").scrollIntoView({block:"nearest"});
    pcStatus(result.opened?"":word("Open this folder manually.","Скопируйте путь и откройте папку в Проводнике."));
  }catch{if(seq===pcRequest)pcStatus(pcUnavailable);}
  finally{el("createWSB").disabled=false;}
});

el("winLimits").textContent=word("Some desktop apps are outside these permission controls.","Эти разрешения действуют не для всех настольных программ.");

el("pcHelp").textContent=word("See apps with open external TCP connections. Names stay in this window. A connection alone does not mean data collection.",
  "Покажем программы с внешними TCP-соединениями. Имена останутся в этом окне. Подключение само по себе не означает сбор данных.");
const tcpLabel=word("Show connected apps","Показать программы");
el("checkTCP").textContent=tcpLabel;


function clearPCResults(){
  ++pcRequest;
  el("clearTCP").hidden=true;
  el("connectionTitle").hidden=true;
  el("appConnections").replaceChildren();
  el("appConnections").hidden=true;
  el("pcStatus").hidden=true;
  el("pcStatus").textContent="";
  el("checkTCP").textContent=tcpLabel;
  el("checkTCP").disabled=false;
}


for(const [id,en,ru] of [
  ["camera","Camera","Камера"],["mic","Microphone","Микрофон"],
  ["location","Location","Геопозиция"],["diagnostics","Diagnostics","Диагностика"],
  ["files","File system","Доступ к файлам"],["capture","Screen capture","Захват экрана"],
  ["clipboard","Clipboard","Буфер обмена"],["startup","Startup apps","Автозагрузка"],
  ["appinfo","App diagnostics","Диагностика приложений"],["account","Account info","Данные профиля"],
  ["general","Recommendations","Рекомендации"],["security","Windows Security","Безопасность Windows"]
]){
  const btn=document.createElement("button");
  btn.type="button";
  btn.className="sub-btn";
  btn.id="setting-"+id;
  btn.textContent=word(en,ru);
  btn.title=word("Open Windows settings for ","Открыть в параметрах Windows — ")+btn.textContent;
  btn.addEventListener("click",async()=>{
    if(state.view!=="privacy")return;
    btn.disabled=true;
    const seq=pcRequest;
    try{
      const result=await fetch("/api/privacy/"+id,{method:"POST",headers:apiHeaders()});
      if(!result.ok)throw Error();
    }catch{
      if(seq===pcRequest)pcStatus(word("Open Settings in Windows to review this permission.","Проверьте этот раздел в параметрах Windows."));
    }finally{btn.disabled=false;}
  });
  el("pcActions").append(btn);
  if(id==="startup"){
    const startup=pcBtn(word("Review startup apps","Проверить автозагрузку"));
    startup.title=btn.title;
    startup.addEventListener("click",()=>btn.click());
    el("privacyWeb").append(startup);
  }
}

el("clearTCP").textContent=word("Clear list","Скрыть список");
el("clearTCP").title=word("Remove the list from this window","Удалить результат проверки из окна");
el("clearTCP").addEventListener("click",()=>{
  clearPCResults();
  el("checkTCP").focus({preventScroll:true});
});
el("checkTCP").addEventListener("click",async()=>{
  if(state.view!=="privacy")return;
  clearPCResults();
  const seq=pcRequest;
  const btn=el("checkTCP"), list=el("appConnections");
  btn.disabled=true;
  btn.textContent=word("Checking…","Проверяем…");
  try{
    const reply=await fetch("/api/privacy/connections",{method:"POST",headers:apiHeaders(),cache:"no-store"});
    if(!reply.ok)throw Error();
    const data=await reply.json();
    if(seq!==pcRequest)return;
    for(const entry of data.apps){
      const row=document.createElement("li"),name=document.createElement("bdi"),num=document.createElement("span");
      name.textContent=entry.name||word("Name unavailable","Имя недоступно");
      num.textContent=String(entry.count);
      row.append(name,num);
      list.append(row);
    }
    list.hidden=!data.apps.length;
    list.scrollTop=0;
    el("clearTCP").hidden=list.hidden;
    const message=data.apps.length?word("App · TCP connections","Программа · соединения TCP"):word("No external TCP connections found.","Внешних TCP-соединений не найдено.");
    el("connectionTitle").textContent=message+(data.partial?word(" · Partial results"," · Неполные данные"):"");
    el("connectionTitle").hidden=false;
    btn.textContent=word("Refresh","Обновить");
    btn.disabled=false;
  }catch{
    if(seq!==pcRequest)return;
    btn.textContent=tcpLabel;
    pcStatus(word("Windows could not provide this list.","Не удалось прочитать список подключений Windows."));
  }finally{if(seq===pcRequest)btn.disabled=false;}
});
window.addEventListener("pagehide",closePrivacy);
