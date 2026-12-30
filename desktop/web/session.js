"use strict";

// Only a window opened by the app receives an invitation. Remove it before
// loading the rest of the panel. Keep credentials out of the DOM and storage.
const panelFetch = (() => {
  const match = /^#(panel|open)=([0-9a-f]{64})$/.exec(location.hash);
  if(location.hash) history.replaceState(null,"",match?.[1]==="panel"?"/#panel":"/");
  const policy={credentials:"omit",redirect:"error",cache:"no-store",referrerPolicy:"no-referrer"};
  const authorize=async()=>{
    if(!match)return null;
    try {
      const response=await fetch("/api/panel-session",{
        ...policy,method:"POST",headers:{"X-Panel-Invite":match[2]},signal:AbortSignal.timeout(12000)
      });
      if(!response.ok)return null;
      const {token}=await response.json();
      return typeof token==="string"&&/^[0-9a-f]{64}$/.test(token)?token:null;
    } catch {return null}
  };
  const authorized=authorize();
  const unavailable=()=>setPanelConnectivity("closed");
  document.addEventListener("DOMContentLoaded",async()=>{
    if(!await authorized)unavailable();
  });
  return async (path,options={})=>{
    const url=new URL(path,location.origin);
    if(url.origin!==location.origin||!url.pathname.startsWith("/api/")||url.username||url.password)
      throw new Error("Local panel requests only");
    const token=await authorized;
    if(!token) throw new Error("Panel is disconnected");
    const headers=new Headers(options.headers);
    headers.set("X-App-Token",token);
    const response=await fetch(url.href,{...options,...policy,headers});
    if(response.status===401)unavailable();
    return response;
  };
})();

// Hide any previously confirmed status until a complete local state response
// arrives. A revoked credential must not be reactivated by a late response.
function setPanelConnectivity(next) {
  const page=document.documentElement.dataset;
  if(page.session==="closed"||page.session===next)return;
  page.session=next;
  const main=document.querySelector("main");
  if(main)main.inert=next!=="connected";
  const old=document.querySelector(".sessionNotice");
  if(next==="connected"){old?.remove();return}
  document.title="Shifrus";
  const note=old||document.createElement("p");
  note.className="sessionNotice";
  note.setAttribute("role","alert");
  const ru=(globalThis.shifrusLanguage || navigator.language).toLowerCase().startsWith("ru");
  note.textContent=next==="closed"?(ru?
    "Нет связи с приложением. Закройте это окно и откройте Shifrus заново.":
    "This panel is disconnected. Close this window and reopen Shifrus."):(ru?
    "Состояние защиты неизвестно. Восстанавливаем связь с Shifrus…":
    "Protection status is unknown. Reconnecting to Shifrus…");
  if(!old)document.body.append(note);
}

// This stream only keeps the native lifetime in sync. fetch allows a private
// request header, whereas EventSource would put the credential in the URL.
const watchPanel=(()=>{
  let controller,retry;
  const stop=()=>{clearTimeout(retry);controller?.abort()};
  const watch=async()=>{
    stop();
    const current=controller=new AbortController();
    try {
      const response=await panelFetch("/api/events",{signal:current.signal});
      if(!response.ok)return;
      const reader=response.body.getReader();
      while(!current.signal.aborted&&!(await reader.read()).done){}
    } catch { /* retry a transient disconnect below */ }
    if(!current.signal.aborted&&document.documentElement.dataset.session!=="closed")
      retry=setTimeout(watch,900);
  };
  window.addEventListener("pagehide",stop);
  window.addEventListener("pageshow",event=>{if(event.persisted)watch()});
  return watch;
})();
