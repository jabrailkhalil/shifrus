"use strict";

const shieldGroupNames={
  measurement:word("Site counters","Счётчики сайтов"),
  app:word("App analytics","Аналитика приложений"),
  ads:word("Ad networks","Рекламные сети")
};
const shieldErrors={
  changed:word("Another app changed the file. Check the current rules and try again.","Файл изменён другой программой. Проверьте обновлённый список."),
  modified:word("The filter section was edited. Restore it before applying changes.","Блок Shifrus в hosts изменён вручную. Проверьте файл перед повторной попыткой."),
  format:word("The hosts file is too large or uses an unsupported format.","Файл hosts слишком большой или имеет неподдерживаемый формат."),
  denied:word("Windows could not read or replace hosts. Check permissions.","Windows не удалось прочитать или заменить hosts. Проверьте права доступа."),
  elevation:word("Administrator approval was not granted.","Изменения не подтверждены администратором."),
  verify:word("Could not verify the file. Check the status again.","Проверка результата не прошла. Обновите статус."),
  busy:word("A change is in progress. Refresh in a moment.","Изменения сохраняются. Обновите статус чуть позже.")
};
el("shieldIntro").textContent=word(
 "Blocks selected tracker domains for all Windows users, even after Shifrus exits. Uses the local hosts file.",
 "Фильтр в hosts действует для всех пользователей Windows и после выхода из Shifrus."
);
el("shieldDetails").textContent=word("Domains and exceptions","Домены и исключения");
el("shieldDisable").textContent=word("Turn off","Отключить");
el("shieldReload").textContent=word("Refresh status","Обновить статус");
el("shieldDone").textContent=word("Back to categories","К категориям");
el("shieldSearch").placeholder=word("Find a domain","Найти домен");
el("shieldSearch").setAttribute("aria-label",el("shieldSearch").placeholder);
el("shieldListTip").textContent=word("Checked domains are blocked after saving. Uncheck to allow.","Блокируются отмеченные домены. Для исключения снимите отметку и сохраните.");
let shieldSeq=0,shieldData=null,shieldBusy=false,shieldSelected=new Set(),shieldExisting=new Set();
function leaveShield(){
  ++shieldSeq;
  shieldData=null;
  shieldSelected.clear();
  shieldExisting.clear();
  el("shieldSearch").value="";
  el("shieldGroups").replaceChildren();
  el("shieldDomains").replaceChildren();
  el("shieldList").hidden=true;
  el("shieldMain").hidden=false;
  el("shieldBody").hidden=true;
  el("shieldReload").hidden=true;
}
function shieldDetails(open){
  el("shieldList").hidden=!open;
  el("shieldNote").hidden=open;
  el("shieldMain").hidden=open;
  el("privacyPage").scrollTop=0;
  if(open){
    el("shieldSearch").value="";
    showShieldDomains();
    el("shieldSearch").focus({preventScroll:true});
  }else{
    showShieldGroups();
    el("shieldDetails").focus({preventScroll:true});
  }
}
function shieldRow(label,checked,partial,locked,select){
  const row=document.createElement("label");
  const mark=document.createElement("input");
  mark.type="checkbox";
  mark.checked=checked;
  mark.indeterminate=partial;
  mark.disabled=locked||shieldBusy;
  mark.addEventListener("change",()=>{
    select(mark.checked);
    updateShieldActions();
  });
  const title=pcText("bdi",label);
  row.append(mark,title);
  return row;
}
function showShieldGroups(){
  const target=el("shieldGroups");
  target.replaceChildren();
  if(!shieldData)return;
  for(const [id,title] of Object.entries(shieldGroupNames)){
    const names=shieldData.rules.filter(r=>r.group===id&&!shieldExisting.has(r.host)).map(r=>r.host);
    const count=()=>names.filter(n=>shieldSelected.has(n)).length;
    const howMany=()=>count()+" / "+names.length;
    const num=pcText("small",howMany());
    const row=shieldRow(title,!!names.length&&count()===names.length,count()>0&&count()<names.length,!names.length,on=>{
      for(const name of names)on?shieldSelected.add(name):shieldSelected.delete(name);
      num.textContent=howMany();
    });
    row.append(num);
    target.append(row);
  }
}
function showShieldDomains(){
  const target=el("shieldDomains");
  target.replaceChildren();
  if(!shieldData)return;
  const query=el("shieldSearch").value.trim().toLowerCase();
  for(const {host} of shieldData.rules){
    if(!host.includes(query))continue;
    const locked=shieldExisting.has(host);
    const row=shieldRow(host,shieldSelected.has(host),false,locked,on=>on?shieldSelected.add(host):shieldSelected.delete(host));
    if(locked)row.append(pcText("small",word("External","Внешний")));
    target.append(row);
  }
  if(!target.children.length)target.append(pcText("p",word("No matches","Ничего не найдено")));
  target.scrollTop=0;
}
function updateShieldActions(){
  if(!shieldData)return;
  const active=shieldData.active||[];
  const enabled=active.length>0;
  const count=shieldSelected.size;
  const changed=active.length!==count||active.some(h=>!shieldSelected.has(h));
  const apply=el("shieldApply");
  apply.textContent=(enabled?word("Save","Сохранить"):word("Enable","Включить"))+" · "+count;
  apply.hidden=enabled&&!changed;
  apply.disabled=shieldBusy||!count||!changed;
  el("shieldDisable").hidden=!enabled;
  el("shieldDisable").disabled=shieldBusy;
  el("shieldNote").textContent=shieldExisting.size?
    word("Existing hosts entries are left untouched.","Существующие записи hosts пропущены.")+" ("+shieldExisting.size+")":
    word("Some apps use their own DNS. If a feature breaks, allow the domain or turn off the filter.",
    "Программы со своим DNS могут обойти фильтр. При сбое добавьте исключение или отключите фильтр.");
}
function setShieldStatus(data){
  const n=data?.active?.length||0;
  const error=data.error;
  const status=el("shieldStatus"),nav=el("navShield").querySelector("small");
  const last=n%10,teens=n%100>=11&&n%100<=14;
  const noun=!teens&&last===1?"домен":!teens&&last>=2&&last<=4?"домена":"доменов";
  const caption=n?word("On · "+n+(n===1?" domain":" domains"),"Включён · "+n+" "+noun):word("Off · for all Windows users","Выключен · для всей Windows");
  nav.textContent=error&&!data.rules?word("Check the status","Проверьте статус"):caption;
  el("navShield").classList.toggle("enabled",n>0&&!error);
  if(pcScreen!=="Shield")return;
  status.textContent=error?(shieldErrors[error]||pcUnavailable):caption;
  status.className=error?"issue":n?"enabled":"";
  el("shieldReload").hidden=!error;
  el("shieldBody").hidden=!data.rules||!!error;
  if(!data.rules||error)return;
  shieldData=data;
  shieldExisting=new Set(data.existing||[]);
  const active=new Set(data.active||[]);
  shieldSelected=new Set(data.rules.map(r=>r.host).filter(name=>!shieldExisting.has(name)&&(!n||active.has(name))));
  el("shieldMain").hidden=false;
  el("shieldNote").hidden=false;
  el("shieldList").hidden=true;
  el("shieldDomains").replaceChildren();
  showShieldGroups();
  updateShieldActions();
}
async function loadShield(action="status"){
  if(shieldBusy)return;
  const changing=action!=="status";
  if(changing&&(!shieldData||pcScreen!=="Shield"||state.view!=="privacy"))return;
  const seq=++shieldSeq;
  const payload={action};
  if(changing){
    payload.revision=shieldData.revision;
    if(action==="save")payload.selected=Array.from(shieldSelected);
    shieldBusy=true;
  }
  if(pcScreen==="Shield"){
    el("shieldStatus").textContent=changing?word("Saving…","Сохранение…"):word("Checking…","Проверка…");
    el("shieldStatus").className="";
    el("shieldBody").hidden=true;
    el("shieldReload").hidden=true;
    el("privacyPage").scrollTop=0;
  }
  let data;
  try{
    const reply=await fetch("/api/privacy/shield",{method:"POST",headers:apiHeaders({"Content-Type":"application/json"}),body:JSON.stringify(payload),cache:"no-store"});
    data=await readJSONSafe(reply);
    if(!data||(!data.error&&(!reply.ok||!Array.isArray(data.rules))))throw Error();
  }catch{data={error:"unavailable"};}
  finally{if(changing)shieldBusy=false;}
  if(seq===shieldSeq)setShieldStatus(data);
  else if(changing&&state.view==="privacy"&&(pcScreen==="hub"||pcScreen==="Shield"))loadShield();
}
el("shieldDetails").addEventListener("click",()=>shieldDetails(true));
el("shieldDone").addEventListener("click",()=>shieldDetails(false));
el("shieldSearch").addEventListener("input",showShieldDomains);
el("shieldApply").addEventListener("click",()=>loadShield("save"));
el("shieldDisable").addEventListener("click",()=>loadShield("disable"));
el("shieldReload").addEventListener("click",()=>loadShield());
