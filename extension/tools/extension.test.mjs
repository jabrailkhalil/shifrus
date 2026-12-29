import test from 'node:test';
import assert from 'node:assert/strict';
import vm from 'node:vm';
import {readFileSync} from 'node:fs';
import {setPageClock} from '../src/clock.js';
import {readPageZone, matchesPageZone, networkZone, checkedZone, clockAccess} from '../src/region.js';
import {domains} from '../src/domains.js';

function documentClock() {
  const events = new EventTarget();
  const context = vm.createContext({
    addEventListener: events.addEventListener.bind(events),
    removeEventListener: events.removeEventListener.bind(events),
    location: {origin:'https://demo.test'}
  });
  const read = expression => vm.runInContext(expression, context);
  read('globalThis.window = globalThis.top = globalThis; const native = Date; const fmt = Intl.DateTimeFormat;');
  const apply = read('(' + setPageClock.toString() + ')');
  return {read, apply: (opts,site = context.location.origin)=>apply(site,opts), leave:()=>events.dispatchEvent(new Event('pagehide'))};
}

test('Time check reads the expected origin only and requires matching zone AND offset',()=>{
  const {read, apply} = documentClock();
  const sample = read('(' + readPageZone.toString() + ')');
  assert.equal(apply({zone:'Asia/Kathmandu',offset:0}),true);
  assert.equal(sample('https://other.test'),null);
  const stamp=sample('https://demo.test');
  assert.equal(stamp.offset,-345);
  assert.equal(matchesPageZone(stamp,'Asia/Kathmandu'),true);
  assert.equal(matchesPageZone({...stamp,offset:-330},'Asia/Kathmandu'),false);
  assert.equal(matchesPageZone({zone:'Asia/Tokyo',offset:-345},'Asia/Kathmandu'),false);
  assert.equal(matchesPageZone({zone:'<img onerror=alert()>',offset:0},'UTC'),false);
  assert.equal(matchesPageZone({zone:'UTC',offset:0},'UTC'),true);
  const zone='America/New_York';
  assert.equal(matchesPageZone({zone,offset:240},zone,Date.UTC(2026,6,9)),true);
  assert.equal(matchesPageZone({zone,offset:240},zone,Date.UTC(2026,0,9)),false);
});

test('manual time is a moving offset, does not change timestamps or zone, and resets exactly',()=>{
  const {read, apply} = documentClock();
  const original = read('Intl.DateTimeFormat().resolvedOptions().timeZone');
  assert.equal(apply({offset:86400000}),true);
  assert.ok(Math.abs(read('Date.now() - native.now()')-86400000)<50);
  assert.equal(read('new Date(0).toISOString()'),'1970-01-01T00:00:00.000Z');
  assert.equal(read('Intl.DateTimeFormat().resolvedOptions().timeZone'),original);
  assert.equal(apply({offset:5000}),true);
  assert.ok(Math.abs(read('+new Date()-native.now()')-5000)<50);
  assert.equal(apply(null),true);
  assert.ok(read('Date === native && Intl.DateTimeFormat === fmt'));
});

test('DST, half-hour and quarter-hour zones, explicit formatting, leaving the page',()=>{
  const {read,apply,leave}=documentClock();
  assert.ok(apply({zone:'America/New_York',offset:0}));
  assert.equal(read('new Date("2025-03-09T06:59:00Z").getHours()'),1);
  assert.equal(read('new Date("2025-03-09T07:00:00Z").getHours()'),3);
  assert.equal(read('new Date("2025-03-09T07:00:00Z").getTimezoneOffset()'),240);
  assert.equal(read('Intl.DateTimeFormat("en",{timeZone:"UTC"}).resolvedOptions().timeZone'),'UTC');
  assert.ok(apply({zone:'Asia/Kathmandu',offset:0}));
  assert.equal(read('new Date("2025-01-01T00:00Z").getTimezoneOffset()'),-345);
  assert.ok(apply({zone:'Asia/Kolkata',offset:0}));
  assert.equal(read('new Date("2025-01-01T00:00Z").getTimezoneOffset()'),-330);
  assert.ok(Math.abs(read('Date.now() - native.now()'))<50);
  leave();
  assert.ok(read('Date === native && Intl.DateTimeFormat === fmt'));
});

test('rejects a stale origin, invalid zone and embedded frames',()=>{
  const {read,apply}=documentClock();
  assert.equal(apply({offset:100},'https://other.test'),false);
  assert.equal(apply({offset:0,zone:'not-a-zone'}),false);
  read('window.top = {}');
  assert.equal(apply({offset:100}),false);
  assert.ok(read('Date === native && Intl.DateTimeFormat === fmt'));
});

test('domain snapshot is sorted, filtered and neither all-sites nor debugger access is requested',()=>{
  assert.deepEqual(domains,Array.from(new Set(domains)).sort());
  assert.ok(domains.includes('google-analytics.com'));
  assert.ok(domains.every(d=>/^[a-z0-9.-]+\.[a-z]+$/.test(d)));
  for(const name of ['localhost','test','com','github.com','google.com','example.org'])assert.ok(!domains.includes(name));
  const mf=JSON.parse(readFileSync(new URL('../src/manifest.json',import.meta.url)));
  assert.equal(mf.host_permissions,undefined);
  assert.deepEqual(mf.permissions,['activeTab','scripting','storage','alarms','declarativeNetRequest']);
  assert.deepEqual(mf.optional_host_permissions,['https://get.geojs.io/*','https://ipwho.is/*']);
});

test('split routes never contact a direct source or reuse an earlier VPN result',async()=>{
  const ctrl=new AbortController(), signal=ctrl.signal;
  let queried=0;
  const ip=async()=>{queried++;return 'Europe/Paris'};
  for(const plan of [null,{status:'different',mask:0},{status:'blocked',mask:0},{status:'unknown',mask:3}]){
    await assert.rejects(checkedZone(signal,'test.example',async()=>plan,ip));
  }
  assert.equal(queried,0);
  let stamp=0;
  await assert.rejects(checkedZone(signal,'test.example',async()=>({status:'match',mask:1,stamp:++stamp}),ip),/changed/);
  const ok=await checkedZone(signal,'test.example',async()=>({status:'match',mask:2,stamp:'bb'}),ip);
  assert.equal(ok.zone,'Europe/Paris');
  assert.equal(queried,2);
  assert.deepEqual(clockAccess(true,true).data_collection,['locationInfo','browsingActivity']);
  assert.equal(clockAccess(false,true).data_collection,undefined);
});
test('IP provider fallbacks respect per-route consent and omit credentials',async t=>{
  const seen=[];
  t.mock.method(globalThis,'fetch',async(url,options)=>{
    seen.push(new URL(url).hostname);
    assert.equal(options.credentials,'omit');assert.equal(options.redirect,'error');
    return {ok:false};
  });
  await assert.rejects(networkZone(undefined,2));assert.deepEqual(seen,['ipwho.is']);
  await assert.rejects(networkZone(undefined,1));assert.deepEqual(seen,['ipwho.is','get.geojs.io']);
});
