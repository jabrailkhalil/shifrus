// This view only talks to the authenticated loopback API. Never navigate to
// the typed host or store it in history, URLs, settings or localStorage.
let routeSeq=0, originPage="", originPC="", checked=null, zoneChoices=[];
const routeNames={
  unknown:word("Unknown","Неизвестно"), direct:word("Direct","Напрямую"),
  proxy:word("Proxy","Прокси"), blocked:word("Blocked","Заблокирован")
};
const assessment={
  different:word("Routes differ. Pick a time zone.","Маршруты разные. Выберите пояс вручную."),
  blocked:word("A rule blocks the site or all region services.","Правила блокируют сайт или все сервисы региона."),
  match:word("Matching rules. Only matching services will be used.","Используем сервисы с тем же маршрутом."),
  unknown:word("No reliable match. Use a manual time zone.","Маршрут не определён. Выберите пояс вручную."),
  split:word("Sites take different routes. Local time is the default.","У сайтов разные маршруты. По умолчанию оставим местное время."),
  possible:word("Routes may differ. The region service only sees its own connection.","Маршруты могут различаться. Сервис видит только своё подключение."),
  service:word("No split detected. The site may still use a different route.","Разделение не обнаружено. У сайта всё равно может быть другой маршрут.")
};
el("manualZone").title=word("Pick a time zone without an IP lookup","Выбрать часовой пояс без проверки IP");
el("zoneTitle").textContent=word("Time zone","Часовой пояс");
el("zoneQuery").placeholder=word("Search city or UTC","Найти город или UTC");
el("zoneQuery").setAttribute("aria-label",el("zoneQuery").placeholder);
el("zoneHint").textContent=word("For this profile only. No IP checks or system clock changes.","Только в профиле. Без запросов по IP и изменений системного времени.");
el("routeTitle").textContent=word("Site routing","Маршрут сайта");
el("siteName").placeholder=word("Domain, e.g. claude.ai","Домен, например claude.ai");
el("siteName").setAttribute("aria-label",el("siteName").placeholder);
el("compare").textContent=word("Compare","Сравнить");
el("chooseZone").textContent=word("Pick time zone","Выбрать пояс");
el("netRoutes").textContent=word("Check site routing","Проверить маршрут сайта");
el("shieldRoutes").textContent=word("Check VPN compatibility","Проверить совместимость с VPN");
el("routeLabel").title=word("Review the routing rules","Проверить правила маршрутизации");

function resetRegion(){
 state.syncIP=false;state.privateMode=true;state.allowSite=false;state.routeFallback=false;
 state.zone="";state.policy={};state.feedback="";state.hasPreview=false;
 el("siteName").value="";
}
function enterPage(view) {
 if(state.busy||state.refreshing)return;
 originPage=state.view;
 originPC=originPage==="privacy"?pcScreen:"";
 changeView(view);
}
function leaveRegionPage(){
 routeSeq++;checked=null;
 el("siteName").value="";
 el("zoneQuery").value="";
 el("routeTable").replaceChildren();
 el("zoneItems").replaceChildren();
 if(originPage==="privacy"){
  changeView("privacy");
  showPrivacy(originPC);
 }else changeView("home");
}
function setMode(mode,policy={}){
 if(state.data?.runningBrowserId)return;
 resetRegion();state.policy=policy;
 state.privateMode=mode==="private"||mode==="privateSite"||mode==="fallback";
 state.allowSite=mode==="privateSite";
 state.routeFallback=mode==="fallback";
 state.syncIP=mode==="ip";
 state.zone=policy.zone||"";
 originPage="home";
 leaveRegionPage();
}
el("privateOnly").onclick=()=>setMode("private");
el("privateSite").onclick=()=>setMode("privateSite");
el("localOnly").onclick=()=>setMode("local");
el("manualZone").onclick=()=>enterPage("zones");
for(const id of ["routeLabel","netRoutes","shieldRoutes"])el(id).onclick=()=>enterPage("routes");
// Selecting IP mode only reads local routing rules. A location request needs
// a separate launch or explicit preview. Never guess a site on split routes.
el("syncIP").onclick=async()=>{
 if(state.busy||state.refreshing||state.view!=="modes")return;
 const seq=++routeSeq;
 state.refreshing=true;
 el("syncIP").setAttribute("aria-busy","true");
 render();
 let eligible=false,policy={};
 try{
   const reply=await panelFetch("/api/routes",{method:"POST",headers:{"Content-Type":"application/json"},
     body:JSON.stringify({browserId:state.selectedBrowserId}),signal:AbortSignal.timeout(6000)});
   const report=await readJSONSafe(reply);
   eligible=reply.ok&&report.status==="service"&&!report.split;
   // Distinguish an ordinary service route from the user's separate
   // override that allows a service lookup even on split routes.
   if(eligible)policy={expected:report.target||"service"};
 }catch{ /* Local time is safe when route checks fail. */ }
 finally{
   state.refreshing=false;
   el("syncIP").removeAttribute("aria-busy");
   if(seq===routeSeq&&state.view==="modes")setMode(eligible?"ip":"fallback",policy);
   else render();
 }
};
el("chooseZone").onclick=()=>changeView("zones");
function startRegionPage(view){
 if(view==="routes"){
  el("siteName").value=state.policy.site||"";
  compareRoutes();
 }else{
  ++routeSeq;
  el("zoneQuery").value="";
  listZones();
  el("zoneQuery").focus({preventScroll:true});
 }
}

const localNames={"Europe/Moscow":"Москва","Europe/Berlin":"Берлин","Europe/Paris":"Париж","Europe/London":"Лондон","Europe/Amsterdam":"Амстердам","Asia/Tokyo":"Токио","America/New_York":"Нью-Йорк","America/Los_Angeles":"Лос-Анджелес","Asia/Dubai":"Дубай","Europe/Warsaw":"Варшава","Asia/Almaty":"Алматы","Europe/Istanbul":"Стамбул","Asia/Yekaterinburg":"Екатеринбург","Asia/Novosibirsk":"Новосибирск","Europe/Helsinki":"Хельсинки","Asia/Tbilisi":"Тбилиси","Asia/Yerevan":"Ереван","Asia/Shanghai":"Шанхай","America/Chicago":"Чикаго","Europe/Riga":"Рига","Europe/Minsk":"Минск","Europe/Madrid":"Мадрид","Europe/Stockholm":"Стокгольм","Europe/Zurich":"Цюрих"};
function listZones(){
 const list=el("zoneItems");
 const q=el("zoneQuery").value.trim().toLowerCase().replaceAll("_"," ");
 if (!zoneChoices.length){
  const local=Intl.DateTimeFormat().resolvedOptions().timeZone;
  const all=Intl.supportedValuesOf?.("timeZone")||Object.keys(localNames);
  zoneChoices=Array.from(new Set([local,"UTC",...all])).filter(x=>x==="UTC"||x?.includes("/"));
 }
  const frag=document.createDocumentFragment();
 for(const zone of zoneChoices){
  const city=langRU&&localNames[zone]?localNames[zone]:zone.split("/").pop().replaceAll("_"," ");
  if(q&&!(city+" "+zone.replaceAll("_"," ")+" "+(localNames[zone]||"")).toLowerCase().includes(q))continue;
  const btn=pcBtn("","zoneItem");
  btn.dataset.zone=zone;
  btn.setAttribute("aria-pressed",String(zone===state.zone));
  btn.title=zone;
  const name=pcText("span",city);
  if(city!==zone&&zone!=="UTC")name.append(pcText("small",zone));
  const clock=pcText("time","");
  clock.dataset.zone=zone;
  btn.append(name,clock);
  btn.onclick=()=>setMode("manual",{zone});
  frag.append(btn);
 }
 if(!frag.childNodes.length)frag.append(pcText("p",word("Try a city name in English.","Попробуйте название города на английском.")));
 list.replaceChildren(frag);
 list.scrollTop=0;
 updateZoneTimes();
}
// Only format the visible rows. Constructing hundreds of Intl formatters
// per keystroke stalls the small browser panel on older machines.
let pendingTimes=false;
function updateZoneTimes(){
 if(pendingTimes)return;
 pendingTimes=true;
 requestAnimationFrame(()=>{
  pendingTimes=false;
  if(state.view!=="zones")return;
  const list=el("zoneItems"),height=list.firstElementChild?.offsetHeight||50;
  const start=Math.max(0,Math.floor(list.scrollTop/height)-3),end=Math.min(list.children.length,start+Math.ceil(list.clientHeight/height)+9);
  const now=new Date();
  for(let i=start;i<end;i++){
   const clock=list.children[i].querySelector("time");
   if(clock)clock.textContent=formatClock(now,clock.dataset.zone).slice(0,5);
  }
 });
}
el("zoneItems").addEventListener("scroll",updateZoneTimes,{passive:true});
window.addEventListener("resize",updateZoneTimes);
setInterval(()=>{if(state.view==="zones")updateZoneTimes()},15000);
el("zoneQuery").oninput=listZones;
el("zones").addEventListener("keydown",event=>{
 const current=document.activeElement;
 if(current===el("zoneQuery")&&event.key==="Enter"){el("zoneItems").querySelector("button")?.click();event.preventDefault();return}
 if(!["ArrowUp","ArrowDown"].includes(event.key))return;
 event.preventDefault();
 const down=event.key==="ArrowDown";
 if(current===el("zoneQuery")){if(down)el("zoneItems").querySelector("button")?.focus();return}
 (down?current.nextElementSibling:current.previousElementSibling||el("zoneQuery"))?.focus();
});
function domainInput(){
 const text=el("siteName").value.trim();
 if(!text)return "";
 const url=new URL(text.includes("://")?text:"https://"+text);
 if(!["https:","http:"].includes(url.protocol)||url.username||url.password||!url.hostname.includes("."))throw Error();
 return url.hostname.replace(/\.$/,"");
}
function routeRow(title,value){
 const row=pcText("div","");
 row.append(pcText("span",title),pcText("strong",value));
 el("routeTable").append(row);
}
function showReport(r,site){
 checked={site,r};
 const summary=[r.client==="multiple"?word("Several clients","Несколько клиентов"):r.client,r.tunnel?"TUN":"",r.proxy?word("Proxy","Прокси"):""].filter(Boolean);
 el("routeInfo").hidden=false;
 el("routeTable").replaceChildren();
 if(summary.length)routeRow(word("Network","Сеть"),summary.join(" · "));
 if(site)routeRow(site,routeNames[r.target]);
 const steps=r.lookups;
 if(steps.every(x=>x.route===steps[0].route&&x.eligible===steps[0].eligible)){
  routeRow(word("Region services","Сервисы региона")+" · "+steps.length,routeNames[steps[0].route]);
 }else for(const item of steps){
  routeRow(item.host,routeNames[item.route]+(site&&item.eligible?" ✓":""));
 }
 const count=r.trackerCount;
 el("routeDNS").hidden=count<0;
 el("routeDNS").textContent=count===0?osWord("Windows tracker filter is off.","Фильтр Windows выключен."):
  osWord("Windows rules · ","Правил Windows · ")+count+". "+(r.hosts==="enabled"?word("System hosts enabled. Remote DNS can bypass it.","Учтён hosts. Удалённый DNS может обойти фильтр."):
    r.hosts==="disabled"?word("The client ignores hosts. Some trackers may get through.","Клиент игнорирует hosts. Часть трекеров может пройти."):
    word("The client’s DNS behavior is unknown.","Учёт hosts клиентом не подтверждён."));
 el("routeStatus").textContent=assessment[r.status];
 el("routeHint").textContent=word("Local HTTPS rules. Actual IPs may differ.","Оценка по правилам HTTPS. IP может отличаться.");
 el("routeStatus").classList.toggle("matching",r.status==="match");
 el("useRoute").hidden=!!state.data.runningBrowserId||(!site?r.status==="blocked":r.status!=="match");
 el("useRoute").textContent=site?word("Use for profile","Для профиля"):word("Service IP only","Только IP сервиса");
 el("useRoute").title=site?word("Only use services with matching rules","Использовать только сервисы с совпадающими правилами"):word("Allow IP checks without matching a site","Разрешить проверки IP без сравнения с сайтом");
 el("routes").scrollTop=0;
}
function resetCheck(){
 ++routeSeq; checked=null;
 el("routeStatus").classList.remove("matching");
 el("routeStatus").textContent=word("Compare locally. No requests to the site.","Сверяем на устройстве, без обращения к сайту.");
 el("routeInfo").hidden=el("useRoute").hidden=true;
 el("chooseZone").hidden=!!state.data.runningBrowserId;
 el("routeHint").textContent="";
}
async function compareRoutes(){
 resetCheck();
 const seq=routeSeq;
 let site;
 try{site=domainInput()}catch{
  el("routeStatus").textContent=word("Enter a domain such as claude.ai.","Введите домен, например claude.ai.");return;
 }
 el("siteName").value=site;
 el("routeStatus").textContent=word("Checking local rules…","Проверяем локальные правила…");
 try{
  const res=await panelFetch("/api/routes",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({site,browserId:state.selectedBrowserId})});
  if(!res.ok)throw Error();
  const report=await readJSONSafe(res);
  if(seq===routeSeq&&state.view==="routes")showReport(report,site);
 }catch{
  if(seq===routeSeq)el("routeStatus").textContent=word("Could not verify rules. Check the domain or choose a time zone.","Проверка не удалась. Проверьте домен или выберите пояс.");
 }
}
el("siteForm").onsubmit=event=>{event.preventDefault();compareRoutes()};
el("siteName").oninput=resetCheck;
installDomainPaste(el("siteName"));
document.addEventListener("visibilitychange",()=>{
 if(!document.hidden||state.view!=="routes"||!state.data)return;
 el("siteName").value="";
 el("routeTable").replaceChildren();
 resetCheck();
});
el("useRoute").onclick=()=>{
 if(!checked||el("useRoute").hidden)return;
 const {r,site}=checked;
 setMode("ip",site?{site,expected:r.target}:{serviceOnly:true});
};
