import {readFileSync} from "node:fs";
import {runInNewContext} from "node:vm";
import {test} from "node:test";
import assert from "node:assert/strict";

const source=readFileSync(new URL("./web/app.js",import.meta.url),"utf8");
const clocks=source.slice(source.indexOf("const clocks="),source.indexOf("function highlightChoice"));
const instant="2026-12-31T10:00:00Z";
function panel(langRU=true) {
  const state={data:{runningBrowserId:"demo",geo:{}},policy:{},syncIP:true};
  const context={state,langRU,word:(en,ru)=>langRU?ru:en,el:()=>({}),
    Date:class extends Date {constructor(){super(instant)}},vpnTimeEl:{},vpnTzEl:{}};
  runInNewContext(clocks,context);
  return context;
}

test("the running browser uses the VPN calendar at midnight, even with a manual preview",()=>{
  const p=panel();
  p.state.zone="Asia/Kathmandu";
  p.state.data.geo.timezone="Pacific/Kiritimati";
  p.updateClocks();
  assert.equal(p.vpnTimeEl.textContent,"00:00:00");
  assert.equal(p.vpnTzEl.textContent,"01.01.2027 · Pacific/Kiritimati");
  p.state.data.geo.timezone="Pacific/Honolulu";
  p.updateClocks();
  assert.equal(p.vpnTimeEl.textContent,"00:00:00");
  assert.equal(p.vpnTzEl.textContent,"31.12.2026 · Pacific/Honolulu");
  for (const zone of ["","Bad/Zone"]) {
    p.state.data.geo.timezone=zone;
    p.updateClocks();
    assert.equal(p.vpnTimeEl.textContent,"--:--:--");
    assert.equal(p.vpnTzEl.textContent,"");
  }
});

test("manual preview includes the date, city clocks still expose hours and minutes",()=>{
  const p=panel(false);
  p.state.data.runningBrowserId="";
  p.state.zone="Asia/Kathmandu";
  p.updateClocks();
  assert.equal(p.vpnTimeEl.textContent,"15:45:00");
  assert.equal(p.vpnTzEl.textContent,"31/12/2026 · Asia/Kathmandu");
  assert.equal(p.formatClock(new Date("2024-03-10T07:00:00Z"),"America/New_York"),"03:00:00");
  assert.equal(p.clockValues(new Date("2024-02-28T18:15:00Z"),"Asia/Kathmandu").calendar,"29/02/2024");
  p.state.zone="";
  p.updateClocks();
  assert.match(p.vpnTzEl.textContent,/ · Local time$/);
});
