"use strict";

function switchPair(left,right,next){
  for(const [id,on] of [[left,!next],[right,next]]){
    const button=el(id);
    button.setAttribute("aria-pressed",String(on));
    el(button.getAttribute("aria-controls")).hidden=!on;
  }
  pcStatus("");
  el("privacyPage").scrollTop=0;
}

let historySeq=0;
const sensorNames={
  mic:word("Microphone","Микрофон"),camera:word("Camera","Камера"),
  location:word("Location","Геопозиция"),capture:word("Screen capture","Захват экрана")
};
const readLabel=word("Show recent access","Показать обращения");
el("tabPermissions").textContent=word("Permissions","Разрешения");
el("tabHistory").textContent=word("Last 7 days","За 7 дней");
el("tabHistory").title=word("Last recorded access per app and permission","Последняя отметка Windows по каждому приложению и разрешению");
el("historyTip").textContent=word(
  "Windows records some requests for the camera, microphone, location and screen. The last timestamp alone does not establish recording or transmission.",
  "Последний доступ к камере, микрофону, геопозиции или экрану по данным Windows. Факт передачи данных неизвестен."
);
el("clearHistory").textContent=word("Hide","Скрыть");
el("clearHistory").title=word("Remove the list from this window","Убрать список из окна. Записи Windows сохранятся.");
function hideHistory(){
  ++historySeq;
  el("historyList").replaceChildren();
  el("historyStatus").textContent="";
  for(const id of ["clearHistory","historyStatus","historyList"])el(id).hidden=true;
  el("readHistory").textContent=readLabel;
  el("readHistory").disabled=false;
}
function toggleActivity(history){
  hideHistory();
  switchPair("tabPermissions","tabHistory",history);
}
el("tabPermissions").addEventListener("click",()=>toggleActivity(false));
el("tabHistory").addEventListener("click",()=>toggleActivity(true));
el("clearHistory").addEventListener("click",()=>{hideHistory();el("readHistory").focus({preventScroll:true});});
el("readHistory").addEventListener("click",async()=>{
  hideHistory();
  const seq=historySeq,btn=el("readHistory"),list=el("historyList"),status=el("historyStatus");
  btn.textContent=word("Checking…","Проверяем…");
  btn.disabled=true;
  try{
    const reply=await fetch("/api/privacy/activity",{method:"POST",cache:"no-store",headers:apiHeaders()});
    const result=await readJSONSafe(reply);
    if(seq!==historySeq)return;
    if(!reply.ok||!Array.isArray(result.items))throw Error();
    const clock=new Intl.DateTimeFormat(langRU?"ru-RU":"en-GB",{day:"numeric",month:"short",hour:"2-digit",minute:"2-digit"});
    for(const entry of result.items){
      const label=sensorNames[entry.sensor];
      if(!label||!Number.isSafeInteger(entry.when)||!el("setting-"+entry.sensor))continue;
      const row=document.createElement("li"),name=pcText("bdi",entry.app||word("Name unavailable","Имя недоступно"));
      const time=pcText("time",clock.format(entry.when*1000));
      const button=pcBtn(label,"link-button");
      button.title=word("Review Windows permissions for ","Проверить разрешения Windows — ")+label;
      button.addEventListener("click",()=>el("setting-"+entry.sensor).click());
      row.append(name,button,time);
      list.append(row);
    }
    const empty=!list.children.length;
    list.hidden=empty;
    el("clearHistory").hidden=empty;
    status.textContent=result.partial?word("Partial results. Some records could not be shown.","Часть записей недоступна или не поместилась в список."):
      empty?word("No recent records found. Windows does not track all apps.","Отметок за 7 дней нет. Windows учитывает не все программы."):
        word("Select a permission to review it in Windows. Some apps may be missing.","Нажмите на разрешение для проверки в Windows. Список может быть неполным.");
    status.hidden=false;
    btn.textContent=word("Refresh","Обновить");
  }catch{
    if(seq===historySeq){
      status.textContent=word("Unable to read access records.","Не удалось прочитать отметки Windows.");
      status.hidden=false;
      btn.textContent=readLabel;
    }
  }finally{if(seq===historySeq)btn.disabled=false;}
});

let isoSeq=0,pollTimer,choiceTicket="",sessionTicket="";
el("tabPortable").textContent=word("Single EXE","Один EXE");
el("tabPortable").title=word("Run a standalone tool in Windows AppContainer","Запуск автономной утилиты в Windows AppContainer");
el("tabSandbox").title=word("Prepare a Windows Sandbox configuration","Подготовить настройки Песочницы Windows");
el("portableIntro").textContent=word(
  "Windows runs a temporary copy with restricted access to files, no network permissions and no shared clipboard.",
  "Временная копия с ограниченным доступом к файлам, без сети и общего буфера обмена."
);
el("portableCaveat").textContent=word(
  "For trusted tools only. Some system information remains visible. Use Windows Sandbox for stronger isolation.",
  "Только для проверенных утилит. Часть сведений о системе остаётся видна."
);
const isoMessages={
  idle:word("Choose a local tool up to 256 MB that works without extra files or child processes.","Один локальный EXE до 256 МБ без дополнительных файлов и дочерних процессов."),
  picking:word("Choose a file in the Windows dialog.","Выберите файл в окне Windows."),
  confirm:word("The copy and its changes will be removed after exit. Closing Shifrus ends this session.","После выхода временная копия и изменения в её папке будут удалены. Выход из Shifrus завершит сеанс."),
  starting:word("Preparing the isolated profile…","Подготовка изолированного профиля…"),
  running:word("Close the program to end this session. Keep Shifrus running.","Закройте окно утилиты, чтобы завершить сеанс. До этого оставьте Shifrus запущенным."),
  stopping:word("Closing the copy…","Завершаем сеанс…"),
  stopped:word("Session stopped. The temporary profile was removed.","Сеанс завершён. Временный профиль удалён."),
  completed:word("The app exited and Windows removed the temporary profile.","Программа завершилась. Windows удалила временный профиль."),
  incompatible:word("The program returned an error. It may require other files or processes. Try Windows Sandbox.","Программа вернула ошибку. Возможно, ей нужны другие файлы или процессы. Попробуйте Windows Sandbox."),
  expired:word("Selection expired. Choose the file again.","Время подтверждения истекло. Выберите файл заново."),
  unsupported:word("Choose a standalone local EXE up to 256 MB. Network drives, redirects and system files are excluded.","Нужен отдельный EXE до 256 МБ. Сетевые папки, ссылки и файлы Windows исключены."),
  zone:word("Windows marked the file as downloaded or its origin is unavailable. Use Windows Sandbox instead.","Windows отметила загрузку из интернета или источник не удалось проверить. Используйте Песочницу Windows."),
  changed:word("The chosen file changed or is unavailable. Nothing was started.","Файл изменился или недоступен. Запуск отменён."),
  failed:word("Windows could not complete the isolated session. No normal launch was attempted.","Windows не удалось выполнить изолированный запуск. Обычный запуск не выполнялся."),
  cleanup:word("Windows could not confirm profile removal. The temporary copy may remain on this PC.","Windows не подтвердила удаление профиля. На диске могла остаться временная копия."),
  picker:word("Windows could not open the file dialog.","Не удалось открыть окно выбора файла."),
  unknown:word("Session status unavailable. Check again before launching.","Статус сеанса недоступен. Проверьте ещё раз перед запуском.")
};
const chooseLabel=word("Choose EXE…","Выбрать EXE…");
el("portableStart").textContent=word("Start isolated copy","Запустить в изоляции");
el("portableStop").textContent=word("End session","Завершить сеанс");
el("portableCancel").textContent=word("Cancel","Отмена");

function clearIsolationScreens(){
  hideHistory();
  ++isoSeq;
  clearTimeout(pollTimer);
  choiceTicket=sessionTicket="";
  el("portableName").textContent="";
  el("portableInfo").textContent="";
}
function toggleSandbox(sandbox){
  clearIsolationScreens();
  switchPair("tabPortable","tabSandbox",sandbox);
  if(!sandbox)isolate("status");
}
function displayPhase(state){
  const phase=Object.hasOwn(isoMessages,state.phase)?state.phase:"unknown";
  const confirm=phase==="confirm"&&!!state.ticket,active=["running","starting","picking","stopping"].includes(phase);
  choiceTicket=confirm?state.ticket:"";
  sessionTicket=phase==="running"&&state.ticket||"";
  el("portableStop").hidden=!sessionTicket;
  el("portableCard").dataset.phase=phase;
  el("portableName").textContent=confirm?state.name:active?word("Isolated session","Изолированный сеанс"):word("Portable program","Портативная программа");
  el("portableInfo").textContent=isoMessages[phase];
  el("portableStart").hidden=el("portableCancel").hidden=!confirm;
  el("portableChoose").hidden=confirm||active;
  el("portableChoose").textContent=phase==="unknown"?word("Check status","Проверить статус"):chooseLabel;
  for(const id of ["portableStart","portableCancel","portableChoose","portableStop"])el(id).disabled=false;
  if(active)pollTimer=setTimeout(()=>isolate("status"),1200);
}
async function isolate(action){
  if(pcScreen!=="Offline"||state.view!=="privacy"||el("portableView").hidden)return;
  const seq=++isoSeq;
  clearTimeout(pollTimer);
  const payload={action};
  if(action==="stop")payload.ticket=sessionTicket;
  if(action==="choose")payload.language=langRU?"ru":"en";
  if(action==="start"||action==="discard")payload.ticket=choiceTicket;
  for(const id of ["portableStart","portableCancel","portableChoose","portableStop"])el(id).disabled=true;
  if(action==="choose")el("portableInfo").textContent=isoMessages.picking;
  try{
    const reply=await fetch("/api/privacy/isolate",{method:"POST",headers:apiHeaders({"Content-Type":"application/json"}),body:JSON.stringify(payload)});
    const result=await readJSONSafe(reply);
    if(seq!==isoSeq)return;
    if(!reply.ok||!result.phase)throw Error();
    displayPhase(result);
  }catch{if(seq===isoSeq)displayPhase({phase:"unknown"});}
}
el("tabPortable").addEventListener("click",()=>toggleSandbox(false));
el("tabSandbox").addEventListener("click",()=>toggleSandbox(true));
el("portableChoose").addEventListener("click",()=>isolate(el("portableCard").dataset.phase==="unknown"?"status":"choose"));
el("portableStart").addEventListener("click",()=>isolate("start"));
el("portableStop").addEventListener("click",()=>{
  if(sessionTicket&&confirm(word("End this copy and discard its unsaved changes?","Завершить временную копию? Несохранённые изменения пропадут.")))isolate("stop");
});
el("portableCancel").addEventListener("click",()=>isolate("discard"));
