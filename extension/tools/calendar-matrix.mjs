// Run in a dedicated Node process. TZ is changed only in this process, never
// on the host. Compare the page clock with the engine's *native* local clock.
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {setPageClock} from '../src/clock.js';
import {readPageZone, matchesPageZone} from '../src/region.js';

const origin = 'https://calendar.test';
const zones = new Set(['UTC','Asia/Kathmandu','Asia/Calcutta',...Intl.supportedValuesOf('timeZone')]);
const day = 86400000;
let total = 0, transitions = 0;

function instants() {
  const samples = new Set([Date.UTC(2024,1,29),Date.UTC(2024,2,1)-1]);
  const offset = time => new Date(time).getTimezoneOffset();
  for (let year=2024; year<=2029; year++) {
    samples.add(+new Date(year,0,1));
    samples.add(+new Date(year,6,1,12,30,15,876));
  }
  // If the offsets at the ends of a week differ, locate the boundary to
  // millisecond precision. Include repeated civil times and skipped hours.
  const end = Date.UTC(2030,0,1);
  for (let start=Date.UTC(2024,0,1); start<end; start+=7*day) {
    let a=start, b=Math.min(start+7*day,end);
    if (offset(a)===offset(b)) continue;
    while (b-a>1) {
      const mid=Math.floor((a+b)/2);
      if (offset(mid)===offset(a)) a=mid;
      else b=mid;
    }
    transitions++;
    for (const delta of [-day,-1800000,-1,0,1,1800000,day]) samples.add(b+delta);
  }
  return samples;
}

function observe(timestamp) {
  const d=new Date(timestamp);
  const parts=[d.getFullYear(),d.getMonth(),d.getDate(),d.getHours(),d.getMinutes(),d.getSeconds(),d.getMilliseconds()];
  const civil=new Date(timestamp-d.getTimezoneOffset()*60000).toISOString().slice(0,-1);
  const x=new Date(timestamp), y=new Date(timestamp);
  // Represent values as JSON for comparison across two different VM realms.
  return JSON.stringify([parts,d.getDay(),d.getTimezoneOffset(),d.toISOString(),
    +new Date(...parts),Date.parse(civil),x.setMinutes(x.getMinutes()+35),y.setDate(y.getDate()+1),
    d.toLocaleString('ru-RU'),d.toLocaleString('de-DE',{timeZone:'UTC'})]);
}

function compare(zone) {
  process.env.TZ=zone;
  const expected=Array.from(instants(),ts=>[ts,observe(ts)]);
  process.env.TZ=zone==='America/Los_Angeles'?'Asia/Tokyo':'America/Los_Angeles';
  const events=new EventTarget();
  const context=vm.createContext({
    location:{origin},addEventListener:events.addEventListener.bind(events),
    removeEventListener:events.removeEventListener.bind(events)
  });
  const read=source=>vm.runInContext(source,context);
  read('globalThis.window=globalThis.top=globalThis; const native=Date, fmt=Intl.DateTimeFormat; native.now=()=>globalThis.tick;');
  const [apply,sample,view]=[setPageClock,readPageZone,observe].map(fn=>read('('+fn.toString()+')'));
  context.tick=expected[0][0];
  assert.ok(apply(origin,{zone,offset:0}),zone);
  for (const [ts,reference] of expected) {
    context.tick=ts;
    const label=zone+' '+new Date(ts).toISOString();
    assert.equal(view(ts),reference,label);
    const result=sample(origin);
    assert.ok(matchesPageZone(result,zone,ts),label);
    assert.equal(matchesPageZone(result,zone,ts+6000),false,label);
    total++;
  }
  events.dispatchEvent(new Event('pagehide'));
  assert.ok(read('Date===native && Intl.DateTimeFormat===fmt'),zone);
}

const saved=process.env.TZ;
try {
  for (const zone of zones) compare(zone);
} finally {
  if (saved===undefined) delete process.env.TZ;
  else process.env.TZ=saved;
}
console.log('Calendar matrix passed:',zones.size,'zones,',transitions,'offset changes,',total,'samples');
