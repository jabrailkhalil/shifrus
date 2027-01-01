"use strict";

async function reviewCall(action,fields={},endpoint="review",signal){
  const response=await fetch("/api/privacy/"+endpoint,{method:"POST",headers:apiHeaders({"Content-Type":"application/json"}),
    cache:"no-store",body:JSON.stringify({action,ru:langRU,...fields}),signal});
  if(!response.ok)throw Error("service");
  const data=await response.json();
  if(data.error)throw Error(data.error);
  return data;
}
const observe=(action)=>reviewCall(action,{},"observe");
const reviewErrors={
  file:word("Choose a readable file on a local disk.","Выберите доступный файл на локальном диске."),
  changed:word("Selection expired or changed. Choose it again.","Файл изменился или время выбора истекло. Выберите заново."),
  cancel:word("Cancelled","Отменено"),
  key:word("Check the personal key and API access.","Проверьте личный ключ и доступ к API."),
  quota:word("Request limit reached. Try later.","Достигнут лимит запросов. Попробуйте позже."),
  unknown:word("No analysis available. The file was not uploaded.","Отчёта нет. Файл не отправлялся."),
  storage:word("Windows Credential Manager is unavailable.","Диспетчер учётных данных Windows недоступен."),
  busy:word("A check is in progress. Try again shortly.","Проверка ещё идёт. Повторите чуть позже."),
  open:word("Could not open your browser.","Не удалось открыть браузер."),
  response:word("Could not verify this report.","Не удалось проверить данные отчёта."),
  network:word("VirusTotal unavailable. Check your connection.","VirusTotal недоступен. Проверьте соединение.")
};
const reviewError=e=>reviewErrors[e.message]||word("Could not complete the check.","Не удалось завершить проверку.");
const reviewText=(id,en,ru)=>{el(id).textContent=word(en,ru)};
reviewText("vtInfo","Only the SHA-256 goes to VirusTotal on request. The service sees your IP. The file stays here.",
  "По нажатию VirusTotal получит SHA-256 и увидит IP. Сам файл останется на компьютере.");
reviewText("fileLookup","Get report with my key","Проверить по моему ключу");
reviewText("fileReport","Open report in browser","Открыть отчёт в браузере");
reviewText("fileClear","Clear selection","Убрать файл");
reviewText("fileDefender","Scan with Defender","Проверить в Defender");
reviewText("scanTitle","Scan with Windows","Проверить средствами Windows");
reviewText("fileAmsi","Check content via AMSI","Проверить содержимое через AMSI");
reviewText("amsiInfo","Up to 64 MiB. The Windows antivirus provider receives the file content and path. Cloud protection settings apply.",
  "До 64 МиБ. Антивирус Windows получит содержимое и путь к файлу. Возможна отправка в облако по его настройкам.");
reviewText("healthTitle","Windows protection","Защита Windows");
reviewText("healthOpen","Windows Security ↗","Безопасность Windows ↗");
reviewText("healthRefresh","Refresh","Обновить");
el("healthOpen").onclick=()=>el("setting-security").click();
let defenderReady=false,healthSeq=0;
const healthNames={
 antivirus:word("Antivirus","Антивирус"),firewall:word("Firewall","Брандмауэр"),defender:word("Defender service","Служба Defender")
};
const healthStates={
 good:word("OK","В норме"),poor:word("Needs attention","Требует внимания"),
 unknown:word("Unknown","Нет данных"),unmonitored:word("Not monitored","Нет наблюдения"),
 snoozed:word("Paused","Приостановлен"),running:word("Running","Запущена"),stopped:word("Stopped","Остановлена")
};
async function refreshProtection(){
  const seq=++healthSeq;
  defenderReady=false;
  el("fileDefender").disabled=true;
  el("healthRefresh").disabled=true;
  reviewText("healthList","Checking…","Проверяем…");
  const data=await reviewCall("health").catch(()=>({}));
  if(seq!==healthSeq)return;
  el("healthRefresh").disabled=false;
  defenderReady=data.defender==="running";
  el("fileDefender").disabled=!defenderReady||el("reviewPick").disabled;
  if(!defenderReady)reviewText("fileDefender",data.defender==="stopped"?"Defender stopped":"Defender status unknown",
    data.defender==="stopped"?"Служба Defender остановлена":"Нет данных о службе Defender");
  else reviewText("fileDefender","Scan with Defender","Проверить в Defender");
  el("healthList").replaceChildren(...Object.entries(healthNames).map(([id,label])=>{
    const row=document.createElement("div"),value=document.createElement("span");
    value.textContent=healthStates[data[id]]||healthStates.unknown;
    value.dataset.warn=String(!["good","running"].includes(data[id]));
    row.append(label,value);
    return row;
  }));
}
el("healthRefresh").onclick=refreshProtection;
reviewText("defenderInfo","May request elevation, quarantine threats or send samples according to Windows settings.",
  "Может запросить права администратора, поместить угрозу в карантин или отправить образец по правилам Windows.");
reviewText("keyTitle","Personal VirusTotal key","Личный ключ VirusTotal");
reviewText("keyHelp","Free for personal, noncommercial reference only. No antivirus replacement. Up to 4 requests/min, 500/day. Confirm your email, sign in and copy API key from your profile.",
  "Бесплатно для личной справки. Не заменяет антивирус. До 4 запросов в минуту и 500 в сутки. Подтвердите почту, войдите и скопируйте API key из профиля.");
reviewText("keyRegister","Sign up for free ↗","Регистрация ↗");
reviewText("keyAccount","My key at VirusTotal ↗","Мой ключ на VirusTotal ↗");
reviewText("keyRememberText","Remember in Windows Credential Manager","Запомнить в диспетчере учётных данных Windows");
reviewText("keySave","Use key","Подключить");
reviewText("keyForget","Remove key","Удалить ключ");
el("reviewPick").querySelector("strong").textContent=word("Choose a file","Выбрать файл");
el("reviewPick").querySelector("small").textContent=word("Or drop one here for a SHA-256 check","Или перетащите сюда для проверки по SHA-256");

let reviewCard,reviewJob,watchTimer;
function resetReview(){
  reviewJob?.abort();
  reviewJob=null;
  if(reviewCard)reviewCall("clear",{token:reviewCard.token}).catch(()=>{});
  reviewCard=null;
  el("fileCard").hidden=el("fileResult").hidden=true;
  el("fileLabel").textContent=el("fileHash").textContent=el("fileSignature").textContent=el("fileSize").textContent=el("fileResult").textContent="";
  el("defenderBox").open=false;
  el("scanResult").textContent="";
  el("reviewCancel").hidden=true;
  el("reviewInfo").dataset.warn="false";
  reviewBusy(false);
  reviewText("reviewInfo","Selecting a local file does not run or upload it.","При выборе файла Шифрус не запускает и не отправляет его.");
}
function leaveReview(){
  healthSeq++;
  clearInterval(watchTimer);
  resetReview();
  el("vtKey").value="";
  el("keyBox").open=false;
  el("runList").replaceChildren();
  el("runStatus").textContent=el("netRecent").textContent="";
  el("runReset").hidden=true;
  el("runCheck").disabled=false;
}
function reviewBusy(on){
  for(const id of ["reviewPick","fileLookup","fileReport","fileAmsi","keySave","keyForget","keyAccount","keyRegister"])el(id).disabled=on;
  el("fileDefender").disabled=on||!defenderReady;
}
function reviewNotice(message,warn=false){
  el("reviewInfo").textContent=message;
  el("reviewInfo").dataset.warn=String(warn);
}
function reviewResult(message,warn=false){
  el("fileResult").hidden=false;
  el("fileResult").textContent=message;
  el("fileResult").dataset.warn=String(warn);
  el("fileResult").scrollIntoView({block:"nearest"});
}
function showReviewKey(data){
  el("keyState").dataset.warn="false";
  el("keyForget").hidden=el("fileLookup").hidden=!data.configured;
  el("keyRemember").checked=!!data.saved;
  el("keyState").textContent=!data.configured?word("Browser reports work without a key.","В браузере отчёты доступны без ключа."):
    data.saved?word("Stored in Windows.","Сохранён в Windows."):word("In memory until exit.","В памяти до выхода из приложения.");
}
async function reviewKey(action){
  const seq=pcRequest,fields={};
  if(action==="setKey"){
    fields.key=el("vtKey").value.trim();
    fields.remember=el("keyRemember").checked;
    el("vtKey").value="";
    if(!/^[a-f0-9]{64}$/i.test(fields.key)){
      el("keyState").dataset.warn="true";
      reviewText("keyState","Expected 64 hexadecimal characters.","В ключе должно быть 64 символа от 0 до 9 и от a до f.");
      return;
    }
  }
  try{
    const data=await reviewCall(action,fields);
    if(seq!==pcRequest||["account","register"].includes(action))return;
    showReviewKey(data);
    if(action==="setKey")el("keyState").textContent+=word(" Access is checked on report request."," Доступ проверим при запросе отчёта.");
  }catch(e){if(seq===pcRequest){el("keyState").dataset.warn="true";el("keyState").textContent=reviewError(e)}}
}
let keyReady;
function enterReview(){
  el("keyState").textContent="";
  el("fileLookup").hidden=true;
  refreshProtection();
  keyReady=reviewKey("keyStatus");
}
for(const [id,action] of [["keySave","setKey"],["keyForget","forgetKey"],["keyAccount","account"],["keyRegister","register"]])
  el(id).onclick=async()=>{
    const seq=pcRequest;
    reviewBusy(true);
    try{
      await keyReady;
      if(seq===pcRequest)await reviewKey(action);
    }finally{if(seq===pcRequest)reviewBusy(false)}
  };

const fileSignatures={
 valid:word("Valid signature · cached trust data","Подпись действительна по данным кеша"),
 unsigned:word("No embedded signature found","Встроенная подпись не найдена"),
 invalid:word("Windows rejected the signature","Windows отклонила подпись"),
 unverified:word("Signature unverified offline","Подпись не удалось подтвердить автономно"),
 unsupported:word("Signature check unavailable for this format","Формат без проверки подписи"),
 dropped:word("Choose the file with the button for signature and Windows checks.","Для проверки подписи и проверок Windows выберите файл кнопкой.")
};
async function selectReviewFile(action,fields={},file){
  if(el("reviewPick").disabled)return;
  resetReview();
  const job=reviewJob=new AbortController();
  reviewBusy(true);
  el("reviewCancel").hidden=false;
  reviewNotice(word("Checking locally…","Проверяем локально…"));
  try{
    await keyReady;
    if(job.signal.aborted)return;
    if(file){
      if(file.size>128*1024*1024)throw Error("large");
      const digest=await crypto.subtle.digest("SHA-256",await file.arrayBuffer());
      fields.hash=Array.from(new Uint8Array(digest),b=>b.toString(16).padStart(2,"0")).join("");
    }
    const card=await reviewCall(action,fields,"review",job.signal);
    if(job!==reviewJob)return;
    if(file){
      card.name=file.name.replace(/[\p{Cf}\p{Cc}]/gu,"");
      card.size=file.size;
    }
    reviewCard=card;
    el("fileLabel").textContent=card.name;
    el("fileSize").textContent=Number(card.size).toLocaleString(langRU?"ru":"en")+word(" bytes"," байт");
    el("fileSignature").textContent=fileSignatures[card.signature]+(card.publisher?" · "+card.publisher:"");
    el("fileSignature").dataset.warn=String(card.signature==="invalid");
    el("fileHash").textContent="SHA-256 · "+word("Copy","Копировать")+"\n"+card.hash;
    el("defenderBox").hidden=!!file;
    el("fileCard").hidden=false;
    reviewNotice(action==="inspectApp"?word("Current file on disk. It may differ from the running process.",
      "Проверяется файл на диске. Запущенная копия может отличаться."):word("A signature alone cannot prove safety.","Подпись сама по себе не гарантирует безопасность."));
  }catch(e){
    if(job===reviewJob)reviewNotice(e.message==="large"?word("Over 128 MiB. Use Choose a file.","Больше 128 МиБ. Используйте кнопку «Выбрать файл»."):reviewError(e),true);
  }finally{if(job===reviewJob){reviewBusy(false);el("reviewCancel").hidden=true}}
}
el("reviewPick").onclick=()=>selectReviewFile("choose");
el("fileClear").onclick=resetReview;
reviewText("reviewCancel","Cancel check","Отменить проверку");
el("reviewCancel").onclick=resetReview;
el("fileHash").onclick=async()=>{
  try{await navigator.clipboard.writeText(reviewCard.hash);reviewNotice(word("SHA-256 copied","SHA-256 скопирован"))}
  catch{reviewNotice(word("Select and copy the digest manually.","Выделите и скопируйте хеш вручную."))}
};
for(const name of ["dragover","dragleave","drop"])document.addEventListener(name,e=>{
  if(!e.dataTransfer?.types.includes("Files"))return;
  e.preventDefault();
  if(state.view!=="privacy"||pcScreen!=="Review")return;
  el("reviewPick").classList.toggle("over",name==="dragover");
  if(name!=="drop")return;
  if(e.dataTransfer.files.length!==1){reviewNotice(word("Drop one file at a time.","Перетащите один файл."),true);return}
  selectReviewFile("dropped",{},e.dataTransfer.files[0]);
});
const defenderMessages={
 cancel:reviewErrors.cancel,
 unavailable:word("Defender unavailable. Check Windows Security.","Defender недоступен. Проверьте «Безопасность Windows»."),
 complete:word("Defender finished. Threats may have been removed. Check Protection history.","Defender завершил проверку. Угрозы могли быть устранены. Сверьтесь с журналом защиты."),
 attention:word("Threat or scan error. Open Windows Security.","Угроза или ошибка проверки. Откройте «Безопасность Windows»."),
 pending:word("No final answer yet. Check Windows Security.","Итог пока неизвестен. Проверьте «Безопасность Windows».")
};
const amsiMessages={
  size:word("Choose a non-empty file up to 64 MiB.","Подходит непустой файл до 64 МиБ."),
  unavailable:word("AMSI could not check this file.","AMSI не удалось проверить файл."),
  detected:word("Threat reported. Do not open this file.","Обнаружена угроза. Не открывайте файл."),
  blocked:word("Blocked by security policy.","Заблокировано политикой безопасности."),
  noSignal:word("No signal from AMSI. This does not confirm a full scan or safety.","AMSI не сообщил об угрозе. Полная проверка и безопасность не подтверждены."),
  inconclusive:word("AMSI result is inconclusive.","AMSI не дал однозначного ответа.")
};
function scanNotice(text,warn=false){
  const result=el("scanResult");
  result.textContent=text;
  result.dataset.warn=String(warn);
  result.scrollIntoView({block:"nearest"});
}
async function checkSelected(action){
  const card=reviewCard;
  if(!card)return;
  reviewBusy(true);
  if(action==="lookup")reviewResult(word("Fetching report…","Получаем отчёт…"));
  const scanning=action==="defender"||action==="amsi";
  if(scanning)scanNotice(word("Waiting for Windows…","Ждём ответ Windows…"));
  try{
    const data=await reviewCall(action,{token:card.token},"review",reviewJob.signal);
    if(card!==reviewCard)return;
    if(scanning){
      const messages=action==="amsi"?amsiMessages:defenderMessages;
      scanNotice(messages[data.scan]||reviewErrors.response,data.scan!=="complete");
      if(data.scan==="unavailable")refreshProtection();
    }
    if(action==="lookup"){
      const s=data.last_analysis_stats;
      const date=new Date(data.last_analysis_date*1000).toLocaleDateString(langRU?"ru":"en");
      const skipped=s.failure+s.timeout+s["confirmed-timeout"]+s["type-unsupported"];
      const risky=s.malicious+s.suspicious>0;
      const title=risky?word("Do not open this file.","Не открывайте файл."):
        word("This report cannot confirm safety.","Отчёт не гарантирует безопасность.");
      reviewResult([title,word("Report from ","Отчёт от ")+date,
        word("Malicious ","Угрозы ")+s.malicious+" · "+word("Suspicious ","Подозрения ")+s.suspicious,
        word("Undetected ","Без обнаружений ")+s.undetected+" · "+word("Harmless ","Безвредно ")+s.harmless,
        word("Skipped or failed ","Без результата ")+skipped].join("\n"),risky||s.undetected+s.harmless===0);
    }
  }catch(e){
    if(card!==reviewCard)return;
    if(e.message==="changed"){resetReview();reviewNotice(reviewError(e),true)}
    else if(scanning)scanNotice(reviewError(e),true);
    else reviewResult(reviewError(e),true);
  }finally{if(card===reviewCard)reviewBusy(false)}
}
for(const [id,action] of [["fileLookup","lookup"],["fileReport","report"],["fileDefender","defender"],["fileAmsi","amsi"]])
  el(id).onclick=()=>checkSelected(action);

function renderWatch(data){
  const active=!!data.watching;
  el("netWatch").disabled=false;
  el("netWatch").setAttribute("aria-pressed",String(active));
  el("netWatch").textContent=active?word("Stop watching","Выключить уведомления"):word("Notify about new apps","Уведомлять о новых программах");
  el("netRecent").textContent=active?word("Every 10 seconds until exit. New apps observed · ","Раз в 10 секунд до выхода. Замечены впервые · ")+
    (data.recent?.join(", ")||word("none yet","пока нет")):word("Optional TCP snapshots until exit. Short connections and UDP can be missed.",
    "Снимки TCP до выхода из программы. Краткие подключения и UDP могут быть пропущены.");
}
async function readWatch(action="status"){
  clearInterval(watchTimer);
  if(state.view!=="privacy"||pcScreen!=="Net")return;
  const seq=pcRequest;
  el("netWatch").disabled=true;
  try{
    const data=await observe(action);
    if(seq!==pcRequest)return;
    renderWatch(data);
    if(data.watching)watchTimer=setInterval(()=>readWatch(),10000);
    if(action==="stop")clearPCResults();
  }catch(e){if(seq===pcRequest){el("netWatch").disabled=false;pcStatus(reviewError(e))}}
}
el("netWatch").onclick=()=>readWatch(el("netWatch").getAttribute("aria-pressed")==="true"?"stop":"start");

reviewText("runHelp","Compare Run, RunOnce and both Startup folders in this session. Entries can be disabled in Windows. Nothing is launched or removed.",
 "Сравнение Run, RunOnce и обеих папок автозагрузки до выхода из приложения. Запись может быть отключена в Windows. Ничего не запускаем и не удаляем.");
reviewText("runCheck","Check startup","Проверить автозагрузку");
reviewText("runReset","Forget baseline","Забыть исходный список");
reviewText("runWindows","Open Windows startup settings","Автозагрузка в Windows");
el("runWindows").onclick=()=>el("setting-startup").click();
el("runReset").onclick=async()=>{
  const seq=pcRequest;
  try{await observe("resetStartup");if(seq===pcRequest){
    el("runList").replaceChildren();el("runStatus").textContent="";el("runReset").hidden=true;
  }}catch(e){if(seq===pcRequest)pcStatus(reviewError(e))}
};
el("runCheck").onclick=async()=>{
  const seq=pcRequest;
  el("runCheck").disabled=true;
  try{
    const {first,items,partial}=await observe("startup");
    if(seq!==pcRequest)return;
    const labels={new:word("New","Добавлено"),changed:word("Changed","Изменено"),removed:word("Removed","Удалено")};
    const list=el("runList");
    list.replaceChildren();
    for(const entry of items){
      const row=pcText("div","");
      row.dataset.changed=String(!!entry.change);
      row.append(pcText("strong",entry.name||word("Unnamed","Без имени")),
        pcText("small",[labels[entry.change],entry.source].filter(Boolean).join(" · ")));
      list.append(row);
    }
    const changes=items.filter(i=>i.change).length;
    el("runStatus").textContent=(partial?word("Incomplete list","Неполные данные"):first?word("Baseline in memory","Исходный список в памяти"):
      word("Changes since first check · ","Изменений с первой проверки · ")+changes)+" · "+items.length+word(" rows"," записей");
    el("runReset").hidden=first&&partial;
  }catch(e){if(seq===pcRequest)pcStatus(reviewError(e))}
  finally{if(seq===pcRequest)el("runCheck").disabled=false}
};
