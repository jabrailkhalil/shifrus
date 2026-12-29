"use strict";

const shieldGroupNames={
  measurement:word("Site counters","Счётчики сайтов"),
  app:word("App analytics","Аналитика приложений"),
  ads:word("Ad networks","Рекламные сети")
};
const shieldErrors={
  history:word("Check the filter and undo data before retrying.","Проверьте фильтр и данные отката в настройках."),
  changed:word("Another app changed the file. Check the current rules and try again.","Файл изменён другой программой. Проверьте обновлённый список."),
  modified:word("The filter section was edited. Restore it before applying changes.","Блок Shifrus в hosts изменён вручную. Проверьте файл перед повторной попыткой."),
  format:word("The hosts file is too large or uses an unsupported format.","Файл hosts слишком большой или имеет неподдерживаемый формат."),
  denied:osWord("Windows could not read or replace hosts. Check permissions.","Windows не удалось прочитать или заменить hosts. Проверьте права доступа."),
  elevation:word("Administrator approval was not granted.","Изменения не подтверждены администратором."),
  verify:word("Could not verify the file. Check the status again.","Проверка результата не прошла. Обновите статус."),
  busy:word("A change is in progress. Refresh in a moment.","Изменения сохраняются. Обновите статус чуть позже.")
};
el("shieldAlwaysLabel").textContent=word("Keep until exit","Сохранять до выхода");
el("shieldDetails").textContent=word("Domains and exceptions","Домены и исключения");
el("shieldReload").textContent=word("Refresh status","Обновить статус");
el("shieldDone").textContent=word("Back to categories","К категориям");
el("shieldSearch").placeholder=word("Domain, category or link","Домен, категория или ссылка");
el("shieldSearch").setAttribute("aria-label",el("shieldSearch").placeholder);
el("shieldListTip").textContent=onMac
  ?word("Select domains for the hosts filter. Clear a checkbox to exclude a domain.","Отметьте домены для фильтра hosts. Чтобы исключить домен, снимите отметку.")
  :word("Checked domains are blocked after saving. Uncheck to allow.","Блокируются отмеченные домены. Для исключения снимите отметку и сохраните.");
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
  const found=domainMatches(shieldData.rules,shieldGroupNames,el("shieldSearch").value);
  el("matchCount").textContent=found.length+" / "+shieldData.rules.length;
  for(const {host,group,ranges} of found){
    const locked=shieldExisting.has(host);
    const row=shieldRow(host,shieldSelected.has(host),false,locked,on=>on?shieldSelected.add(host):shieldSelected.delete(host));
    const name=row.querySelector("bdi");
    name.replaceChildren();
    let last=0;
    for(const [a,b] of ranges){
      if(a<last)continue;
      name.append(host.slice(last,a),pcText("mark",host.slice(a,b)));
      last=b;
    }
    name.append(host.slice(last));
    row.title=shieldGroupNames[group];
    if(locked)row.append(pcText("small",word("External","Внешний")));
    target.append(row);
  }
  if(!target.children.length)target.append(pcText("p",word("No matches","Ничего не найдено")));
  target.scrollTop=0;
}
function updateShieldActions(){
  if(!shieldData)return;
  const saved=shieldData.selected;
  const count=shieldSelected.size;
  const changed=saved.length!==count||saved.some(h=>!shieldSelected.has(h));
  const apply=el("shieldApply");
  apply.textContent=count?word("Save selection","Сохранить выбор")+" · "+count:word("Clear all categories","Снять все категории");
  el("shieldActions").hidden=!changed;
  apply.disabled=shieldBusy||!changed;
  const toggle=el("shieldAlways");
  toggle.checked=shieldData.alwaysOn;
  toggle.disabled=shieldBusy||!count||changed;
  el("shieldIntro").textContent=changed?word("Save categories before changing this.","Сначала сохраните выбор категорий."):
    !count?word("Choose at least one category.","Выберите хотя бы одну категорию."):
    toggle.checked?word("Stays on until you exit Shifrus.","Даже с выключенным щитом. До выхода из Shifrus."):
    word("Turns on and off with the shield.","Включается и выключается вместе со щитом.");
  el("shieldNote").textContent=changed&&!shieldData.enabled&&!toggle.checked&&count?
    word("These rules will take effect next time you turn on the shield.","Выбор начнёт действовать при включении щита."):
    onMac?word("The hosts file applies to all Mac users. Apps with their own DNS may ignore these entries.",
    "Файл hosts общий для всех пользователей Mac. Программы со своим DNS могут не учитывать эти записи."):
    word("Applies to all users. A browser or VPN with its own DNS may skip these rules.",
    "Для всех пользователей ПК. Браузер или VPN со своим DNS может обойти фильтр.");
}
function setShieldStatus(data){
  const n=data?.active?.length||0;
  const error=data.error;
  const status=el("shieldStatus"),nav=el("navShield").querySelector("small");
  const last=n%10,teens=n%100>=11&&n%100<=14;
  const noun=!teens&&last===1?"домен":!teens&&last>=2&&last<=4?"домена":"доменов";
  const caption=n?word("On · "+n+(n===1?" domain":" domains"),"Включён · "+n+" "+noun):word("Off","Выключен");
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
  shieldSelected=new Set(data.selected.filter(name=>!shieldExisting.has(name)));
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
  const switchMode=action==="always"||action==="linked";
  const payload={action};
  if(changing){
    payload.revision=switchMode?shieldData.basicRevision:shieldData.revision;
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
    if(switchMode){
      const applied=await panelFetch("/api/privacy/basic",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify(payload),cache:"no-store"});
      const result=await readJSONSafe(applied);
      if(result.error||!applied.ok){data={error:result.error||"unavailable"};return}
      basicData=result;
    }
    const reply=await panelFetch("/api/privacy/shield",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify(switchMode?{action:"status"}:payload),cache:"no-store"});
    data=await readJSONSafe(reply);
    if(!data||(!data.error&&(!reply.ok||!Array.isArray(data.rules)||!Array.isArray(data.selected))))throw Error();
  }catch{data={error:"unavailable"};}
  finally{
    if(changing)shieldBusy=false;
    if(seq===shieldSeq)setShieldStatus(data);
    else if(changing&&state.view==="privacy"&&(pcScreen==="hub"||pcScreen==="Shield"))loadShield();
    else if(changing&&state.view==="start")updateBasic("status");
  }
}
el("shieldDetails").addEventListener("click",()=>shieldDetails(true));
el("shieldDone").addEventListener("click",()=>shieldDetails(false));
const searchField=el("shieldSearch");
installDomainPaste(searchField);
searchField.addEventListener("input",showShieldDomains);
document.addEventListener("visibilitychange",()=>{
  if(document.hidden&&searchField.value){
    searchField.value="";
    showShieldDomains();
  }
});
el("shieldList").addEventListener("keydown",event=>{
  if(event.isComposing || event.altKey || event.ctrlKey || event.metaKey)return;
  const field=el("shieldSearch");
  if(event.key==="Escape"){
    event.preventDefault();
    event.stopPropagation();
    if(field.value){field.value="";showShieldDomains();field.focus()}
    else {shieldDetails(false);el("shieldDetails").focus()}
    return;
  }
  if(!["ArrowUp","ArrowDown"].includes(event.key))return;
  const rows=Array.from(el("shieldDomains").querySelectorAll("input:enabled"));
  const at=rows.indexOf(event.target);
  if(event.target!==field&&at===-1)return;
  event.preventDefault();
  const next=at<0?(event.key==="ArrowDown"?0:rows.length-1):at+(event.key==="ArrowDown"?1:-1);
  (rows[next]||field).focus();
});
el("shieldApply").addEventListener("click",()=>loadShield("save"));
el("shieldAlways").addEventListener("change",e=>loadShield(e.target.checked?"always":"linked"));
el("shieldReload").addEventListener("click",()=>loadShield());
