"use strict";

el("mainModes").setAttribute("aria-label",word("Main sections","Разделы"));
el("safetyMode").textContent=word("Privacy","Защита");
el("browserMode").textContent=word("Browser","Браузер");
el("pcButton").setAttribute("aria-label",word("Privacy settings","Настройки приватности"));
el("safetyMode").onclick=()=>{if(state.view!=="start")changeView("start")};
el("browserMode").onclick=()=>{if(state.view!=="home")changeView("home")};
el("basicDetails").onclick=()=>changeView("details");
el("basicDetailsTitle").textContent=word("What’s included","Базовая защита");
let basicData=null, basicSeq=0, basicWriting=false, lastCheck=0;
const limited=status=>status==="limited"||status==="reversible";
const available=status=>status==="available"||status==="default";
const basicReasons={
  ads:word("Limit ad tracking across apps.","Приложения не получат рекламный ID."),
  offers:word("Keep diagnostics out of recommendations.","Без подбора рекламы по диагностике."),
  language:word("Some sites may switch languages.","Язык некоторых сайтов может измениться."),
  usage:word("Fewer suggestions in Start and Search.","Меньше подсказок в «Пуске» и поиске.")
};

function basicError(key){
  return shieldErrors[key]||pcErrors[key]||errors.network;
}

function basicRows(d){
  const area=el("basicList");
  const rows=document.createDocumentFragment();
  function add(name,status,detail){
    const row=document.createElement("div");
    row.className="basicRow";
    const line=pcText("div","");
    line.append(pcText("strong",name),pcText("span",status));
    row.append(line,pcText("p",detail));
    rows.append(row);
  }
  const enabled=limited(d.filter);
  const count=String(d.domains);
  add(word("Tracker filter","Фильтр трекеров"),enabled?word("On","Включён"):d.filter==="available"?word("Off","Выключен"):optionStatus.unavailable,
    d.filter==="unavailable"?word("Could not check the hosts file.","Не удалось проверить файл hosts."):
    (enabled?word("Blocked on this PC","Доменов в фильтре"):word("Domains to block for all users","Доменов для блокировки на всём ПК"))+" · "+count);
  for(const item of d.items){
    const [label]=optionText[item.id];
    const status=available(item.status)?word("To restrict","Ограничим"):
      item.status==="reversible"?word("Applied","Применено"):optionStatus[item.status];
    add(label,status,basicReasons[item.id]);
  }
  area.replaceChildren(rows);
  el("basicNote").textContent=d.error?basicError(d.error):d.canUndo?
    word("Only quick changes will be undone.","Вернём только то, что изменили этой кнопкой."):
    word("Some sites may need exceptions.","Сайтам могут понадобиться исключения.");
  el("undoBasic").hidden=!d.canUndo;
  el("applyBasic").hidden=d.canUndo||!d.canApply;
  el("applyBasic").textContent=word("Improve privacy","Стать безопаснее");
  el("undoBasic").textContent=word("Undo quick changes","Вернуть как было");
}

function basicText(title,description,button,extra=""){
  el("basicTitle").textContent=title;
  el("basicDescription").textContent=description;
  el("protect").textContent=button;
  el("basicDetails").textContent=extra;
  el("basicDetails").hidden=!extra;
}

function showBasic(d,action){
  const ok=Boolean(d?.revision&&d?.items?.length);
  basicData=ok?d:null;
  const root=el("protection");
  root.classList.remove("checking","enabled");
  el("protect").disabled=false;
  el("applyBasic").disabled=false;
  el("undoBasic").disabled=false;
  if(!ok){
    basicText(word("Check unavailable","Проверка недоступна"),basicError(d?.error),word("Retry","Повторить"));
    el("basicList").replaceChildren();
    el("basicNote").textContent=basicError(d?.error);
    el("undoBasic").hidden=true;
    el("applyBasic").hidden=true;
    return;
  }
  basicRows(d);
  const active=limited(d.filter);
  const finished=active&&d.items.every(x=>limited(x.status));
  const pending=d.items.filter(x=>available(x.status)).map(x=>x.id);
  const more=word("View details","Подробнее");
  if(d.error){
    basicText(d.error==="elevation"?word("Permission required","Нужно разрешение"):word("Review changes","Проверьте изменения"),
      basicError(d.error),d.canApply?word("Try again","Повторить"):more,d.canApply?more:"");
  }else if(finished){
    root.classList.add("enabled");
    basicText(word("Basic protection is on","Базовая защита включена"),
      word("Tracker domains in the filter","Доменов в фильтре")+" · "+d.domains+"\n"+
      word("Protection stays on when you close Shifrus.","Защита работает и после выхода из Shifrus."),
      word("View protection","Что включено"));
  }else if(!d.canApply){
    basicText(word("Partially protected","Частичная защита"),
      word("Some settings are unavailable or managed outside Shifrus.","Часть настроек недоступна или задана вне Shifrus."),more);
  }else{
    const names={
      ads:word("ad ID","рекламный ID"),offers:word("tailored offers","персональные предложения"),
      usage:word("app launch tracking","учёт запусков"),language:word("language sharing","доступ к списку языков")
    };
    const list=new Intl.ListFormat(langRU?"ru":"en").format(pending.map(id=>names[id]));
    let desc=d.filter==="available"?word("Block trackers for all PC users.","Включим фильтр трекеров для всего ПК."):
       active?word("Your tracker filter is already on.","Фильтр трекеров уже включён."):word("Tracker filter unavailable.","Фильтр трекеров недоступен.");
    if(pending.length===4&&d.filter==="available"){
      desc=word("Block known trackers for all PC users\nand adjust four Windows privacy settings.","Включим фильтр трекеров для всего ПК\nи настроим приватность Windows.");
    }else if(pending.length===4)desc+=" "+word("Restrict ad ID, offers, language access and app launch tracking.","Ограничим рекламный ID, персонализацию, учёт запусков и доступ к списку языков.");
    else if(pending.length)desc+=" "+word("Limit ","Ограничим ")+list+".";
    basicText(word("Basic protection","Базовая защита"),desc,word("Improve privacy","Стать безопаснее"),word("What will change?","Что изменится?"));
  }
  if(action==="undo"&&!d.error){
    el("basicNote").textContent=word("Quick changes undone.","Прежние настройки восстановлены.");
    el("basicNote").focus({preventScroll:true});
  }
}

async function updateBasic(action){
  if(basicWriting||!["start","details"].includes(state.view))return;
  const writing=action!=="status";
  if(writing&&(!basicData||state.busy))return;
  const seq=++basicSeq;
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
    const undoing=action==="undo";
    const progress=undoing?word("Restoring…","Восстанавливаем…"):writing?word("Applying…","Применяем…"):word("Checking…","Проверяем…");
    basicText(word("Basic protection","Базовая защита"),
      writing&&basicData?.filter==="available"?word("Confirm the Windows prompt to turn on the filter.","Подтвердите запрос Windows для включения фильтра."):
      word("Checking your current settings.","Проверяем текущие настройки."),progress);
    if(!undoing&&writing){
      el("applyBasic").textContent=progress;
      el("basicNote").textContent=el("basicDescription").textContent;
    }else if(undoing){
      el("undoBasic").textContent=progress;
      el("basicNote").textContent=basicData?.filter==="reversible"?
        word("Approve the Windows prompt to remove the filter.","Подтвердите снятие фильтра в Windows."):progress;
    }
  }
  el("protect").disabled=el("undoBasic").disabled=el("applyBasic").disabled=true;
  let result;
  try{
    const r=await fetch("/api/privacy/basic",{method:"POST",headers:apiHeaders({"Content-Type":"application/json"}),body:JSON.stringify(payload)});
    result=await readJSONSafe(r);
  }catch{result={error:"network"}}
  finally{
    if(seq===basicSeq){
      if(writing){state.busy=false;basicWriting=false;render()}
      lastCheck=Date.now();
      showBasic(result,action);
    }
  }
}

el("protect").onclick=()=>{
  if(!basicData)updateBasic("status");
  else if(basicData.canApply)updateBasic("apply");
  else changeView("details");
};
el("undoBasic").onclick=()=>updateBasic("undo");
el("applyBasic").onclick=()=>updateBasic("apply");
window.addEventListener("focus",()=>{
  if(Date.now()-lastCheck>1500&&!state.busy&&document.visibilityState==="visible")updateBasic("status");
});
