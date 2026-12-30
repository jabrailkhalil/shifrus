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
  assert.equal(matchesPageZone({zone:'UTC',offset:0},'UTC'),false);
  assert.equal(matchesPageZone({...stamp,instant:stamp.instant-86400000},stamp.zone),false);
  for (const key of ['local','formatted']) {
    const changed = structuredClone(stamp);
    changed[key][2]++;
    assert.equal(matchesPageZone(changed,stamp.zone),false);
  }
});

test('one instant across the date line, leap day, DST gaps and repeated hours',()=>{
  const {read,apply}=documentClock();
  const sample=read('('+readPageZone.toString()+')');
  for (const [zone,iso,local,offset] of [
    ['Pacific/Kiritimati','2026-12-31T10:00:00Z',[2027,1,1,0,0,0,5],-840],
    ['Pacific/Honolulu','2026-12-31T10:00:00Z',[2026,12,31,0,0,0,4],600],
    ['Asia/Kathmandu','2024-02-28T18:15:00Z',[2024,2,29,0,0,0,4],-345],
    ['America/New_York','2026-03-08T06:59:59Z',[2026,3,8,1,59,59,0],300],
    ['America/New_York','2026-03-08T07:00:00Z',[2026,3,8,3,0,0,0],240],
    ['America/New_York','2026-11-01T05:30:00Z',[2026,11,1,1,30,0,0],240],
    ['America/New_York','2026-11-01T06:30:00Z',[2026,11,1,1,30,0,0],300],
  ]) {
    const now=Date.parse(iso);
    read('native.now=()=>'+now);
    assert.ok(apply({zone,offset:0}));
    const value=sample('https://demo.test');
    assert.deepEqual([...value.local],local);
    assert.equal(value.offset,offset);
    assert.ok(matchesPageZone(value,zone,now+1200));
    assert.equal(read('new Date().toISOString()'),new Date(now).toISOString());
  }
});

test('existing dates and cached formatters follow a zone change and reset with the document',()=>{
  const {read,apply,leave}=documentClock();
  read('const oldDate = new Date("2026-12-31T11:00Z"); const previous = Date.prototype.getDate');
  assert.ok(apply({zone:'Pacific/Kiritimati',offset:0}));
  read('const cached = new Intl.DateTimeFormat("en-GB"); const show = cached.format; const utc = new Intl.DateTimeFormat("en-GB",{timeZone:"UTC"})');
  assert.equal(read('oldDate.getDate()'),1);
  assert.equal(read('show(oldDate)'),'01/01/2027');
  assert.equal(read('utc.format(oldDate)'),'31/12/2026');
  assert.ok(apply({zone:'America/Los_Angeles',offset:0}));
  assert.equal(read('show(oldDate)'),'31/12/2026');
  assert.equal(read('oldDate.getDate()'),31);
  assert.equal(read('oldDate.getHours()'),3);
  assert.equal(read('oldDate.toLocaleDateString("en-GB")'),'31/12/2026');
  assert.ok(apply({zone:'Asia/Tokyo',offset:0}));
  leave();
  assert.ok(read('Date===native && Date.prototype.getDate===previous && Intl.DateTimeFormat===fmt'));
  assert.equal(read('show(oldDate)'),read('oldDate.toLocaleDateString("en-GB")'));
});

test('respect explicit formatter options and leave later page changes intact',()=>{
  const {read,apply}=documentClock();
  assert.ok(apply({zone:'Pacific/Kiritimati',offset:0}));
  read(`let calls=0;
    const opt={get timeZone(){calls++;return 'UTC'}, year:'numeric'};
    const f=new Intl.DateTimeFormat('en',opt);
    const edited=()=>17;
    native.prototype.getDate=edited;`);
  assert.equal(read("f.format(new Date('2026-12-31T10:00:00Z'))"),'2026');
  assert.equal(read("calls"),1);
  assert.ok(apply(null));
  assert.ok(read("Date.prototype.getDate===edited && Intl.DateTimeFormat===fmt"));
});

test('disagreement between Temporal and the page calendar cannot pass verification',()=>{
  const {read,apply}=documentClock();
  const sample=read('('+readPageZone.toString()+')');
  assert.ok(apply({zone:'Asia/Tokyo',offset:0}));
  read('globalThis.Temporal={Now:{timeZoneId:()=>"Europe/Paris"}}');
  assert.equal(sample('https://demo.test'),null);
  assert.ok(apply(null));
  assert.equal(read('Temporal.Now.timeZoneId()'),'Europe/Paris');
});

test('rejects invalid provider timezone identifiers and oversized documents',async t=>{
  for (const data of [{timezone:'+12:00'},{timezone:'invalid/zone'},{timezone:'UTC',extra:'x'.repeat(33000)}]) {
    const mock=t.mock.method(globalThis,'fetch',async()=>Response.json(data));
    await assert.rejects(networkZone(undefined,1),/offline/);
    mock.mock.restore();
  }
  t.mock.method(globalThis,'fetch',async()=>Response.json({success:true,timezone:{id:'Pacific/Kiritimati'}}));
  assert.equal(await networkZone(undefined,2),'Pacific/Kiritimati');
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
test('only an unchanged route with an allowed source may supply the clock',async()=>{
  const statuses=['match','service','unknown','different','blocked'];
  const {signal}=new AbortController();
  for (const before of statuses) for (const mask of [0,1,2,3]) for (const after of statuses) {
    let checks=0,queries=0;
    const check=async()=>({status:checks++ ? after : before,stamp:'test',mask});
    const allowed=mask>0 && ['match','service'].includes(before);
    const outcome=await checkedZone(signal,'clock.test',check,async()=>{queries++;return 'Europe/Paris'}).catch(()=>null);
    assert.equal(queries,Number(allowed));
    assert.equal(checks,allowed?2:1);
    assert.equal(outcome?.zone??null,allowed&&before===after?'Europe/Paris':null);
  }
});
test('IP provider fallbacks respect route consent and send no cookies, referrer or site data',async t=>{
  const providers=['https://get.geojs.io/v1/ip/geo.json','https://ipwho.is/?fields=success,timezone'];
  const invalid=['{"timezone":"Local"}','{"timezone":"../UTC"}','{}','[]','null','"Europe/Paris"',
    '{"timezone":"Europe/Paris"}{}',new Uint8Array([0xff]),"x".repeat(32769),'{"success":false,"timezone":"Europe/Paris"}'];
  let success,malformed,seen;
  t.mock.method(globalThis,'fetch',async(url,options)=>{
    seen.push({url,options});
    return new Response(success & (1<<providers.indexOf(url)) ? '{"timezone":"Europe/Paris"}' : malformed);
  });
  for (const mask of [0,1,2,3]) for (success of [0,1,2,3]) for (malformed of invalid) {
    seen=[];
    const zone=await networkZone(undefined,mask).catch(()=>null);
    assert.equal(zone,success&mask?'Europe/Paris':null);
    const expected=providers.filter((_,i)=>(mask&(1<<i)) && !(i && (mask&success&1)));
    assert.deepEqual(seen.map(call=>call.url),expected);
    // Test outside the mock so a failed assertion cannot be caught as a normal fallback.
    for (const {options} of seen) {
      assert.equal(options.credentials,'omit');
      assert.equal(options.redirect,'error');
      assert.equal(options.referrerPolicy,'no-referrer');
      assert.equal(options.cache,'no-store');
      assert.ok(!options.headers && !options.body);
    }
  }
});

test('Pausing a tab retains only its origin and switches, and resume counts from a new interval',async t=>{
  const session={}, rules=new Map(), samples=[], requests=[];
  const asset='chrome-extension://test/aliases.dat';
  const tab={id:7,origin:'https://www.microsoft.com'};
  const key='filter:'+tab.id;
  const switches={external:true,aliases:true};
  let now=1000, fail=false;
  t.mock.method(Date,'now',()=>now);
  t.mock.method(globalThis,'fetch',async url=>{
    requests.push(url);
    return new Response(readFileSync(new URL('../src/aliases.dat',import.meta.url)));
  });
  globalThis.chrome={
    runtime:{getURL:name=>'chrome-extension://test/'+name},
    storage:{session:{
      async get(){return structuredClone(session)},
      async set(values){if(fail) throw Error('storage');Object.assign(session,structuredClone(values))},
      async remove(name){delete session[name]}
    }},
    declarativeNetRequest:{
      async getSessionRules(){return [...rules.values()]},
      async updateSessionRules({removeRuleIds,addRules}){
        for(const id of removeRuleIds) rules.delete(id);
        for(const rule of addRules) rules.set(rule.id,rule);
      },
      async getMatchedRules(query){
        samples.push(query);
        return {rulesMatchedInfo:[...rules.keys()].map(ruleId=>({rule:{ruleId,rulesetId:'_session'}}))};
      }
    }
  };
  t.after(()=>{delete globalThis.chrome;});
  const {filterCommand,checkFilter}=await import('../src/privacy.js');
  const send=action=>filterCommand({...tab,action,...switches});
  assert.equal((await send('filter')).blocked,2);
  assert.equal(rules.size,2);
  const active=structuredClone(session);
  fail=true;
  await assert.rejects(send('pause'),/storage/);
  assert.deepEqual(session,active);
  assert.equal(rules.size,2);
  fail=false;
  assert.equal((await send('pause')).paused,true);
  assert.equal((await send('stats')).blocked,null);
  assert.deepEqual(session,{[key]:{origin:tab.origin,paused:switches}});
  assert.equal(rules.size,0);
  assert.deepEqual(samples,[{tabId:tab.id,minTimeStamp:1000}]);
  fail=true;
  await assert.rejects(send('resume'),/storage/);
  assert.equal(rules.size,0);
  assert.deepEqual(session,{[key]:{origin:tab.origin,paused:switches}});
  fail=false;
  now=2000;
  const resumed=await send('resume');
  assert.equal(resumed.blocked,2);
  assert.equal(resumed.external && resumed.aliases,true);
  assert.deepEqual(samples.at(-1),{tabId:tab.id,minTimeStamp:2000});
  assert.deepEqual(requests,[asset]);
  await send('pause');
  await checkFilter(tab.id,'https://different.test');
  assert.deepEqual(session,{});
});
