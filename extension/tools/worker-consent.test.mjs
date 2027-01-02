import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import test from 'node:test';
import {setImmediate as tick} from 'node:timers/promises';
import {Worker, isMainThread, workerData} from 'node:worker_threads';
import vm from 'node:vm';

// Each extension module captures its browser API at import time. Give each
// browser a fresh module graph, including the cached local alias directory.
if (isMainThread) {
  for (const browser of ['Chromium','Firefox']) {
    test(browser + ' worker keeps tab controls local until IP time is enabled', {timeout:10000}, async t=>{
      const worker = new Worker(new URL(import.meta.url), {workerData:browser});
      t.after(()=>worker.terminate());
      await new Promise((resolve,reject)=>{
        worker.once('error',reject);
        worker.once('exit',code=>code ? reject(Error('Worker exited with code '+code)) : resolve());
      });
    });
  }
} else {
  await exercise(workerData === 'Firefox');
}

function event() {
  const listeners = [];
  return {
    addListener(fn) { listeners.push(fn); },
    send(...args) { return listeners.map(fn=>fn(...args)); }
  };
}

async function exercise(firefox) {
  const base = (firefox ? 'moz-extension' : 'chrome-extension') + '://test/';
  const sender = {id:'test',url:base+'popup.html'};
  const origin = 'https://www.microsoft.com';
  const tab = {id:7,active:true,url:origin+'/private-path?q=search-secret#fragment-secret'};
  const external = [], assets = [], writes = [], requests = [], peers = [], replies = [];
  const session = {}, local = {}, rules = new Map(), alarms = new Map(), enabled = new Set();
  const documents = new Map();
  let badDate = false, rejectClock = false;
  // Previously granted provider access alone must never activate a lookup.
  let allowed = true;
  const storage = values=>({
    async get(key) { return structuredClone(key == null ? values : {[key]:values[key]}); },
    async set(change) {
      writes.push(structuredClone(change));
      Object.assign(values,structuredClone(change));
    },
    async remove(key) { delete values[key]; }
  });
  const api = {
    runtime:{
      id:sender.id, getURL:path=>base+path,
      onStartup:event(), onInstalled:event(), onMessage:event(),
      connectNative(name) {
        assert.equal(name,'dev.clickn.shifrus');
        const peer = {onMessage:event(),onDisconnect:event(),disconnect(){},
          postMessage(value){replies.push(value);}};
        peers.push(peer);
        return peer;
      }
    },
    tabs:{onUpdated:event(),onRemoved:event(),async get(id){
      assert.ok([tab.id,8].includes(id));return {...tab,id};
    }},
    action:{async setBadgeText(){},async setBadgeBackgroundColor(){}},
    scripting:{async executeScript({target:{tabId},func,args}){
      if (!['setPageClock','readPageZone'].includes(func.name)) return [{result:true}];
      if (rejectClock && func.name==='setPageClock' && args[1]) throw Error('frame closed');
      if (!documents.has(tabId)) {
        const doc=vm.createContext({location:{origin},addEventListener(){},removeEventListener(){}});
        vm.runInContext('window=top=globalThis; const native=Date;',doc);
        documents.set(tabId,doc);
      }
      const result=vm.runInContext('('+func.toString()+')',documents.get(tabId))(...args);
      if (badDate && func.name==='readPageZone') result.local[2]++;
      return [{documentId:'fixture-'+tabId,result}];
    }},
    storage:{session:storage(session),local:storage(local)},
    permissions:{
      onRemoved:event(),
      async contains(grant){return allowed && !grant.data_collection?.includes('browsingActivity');},
      async request(grant){requests.push(grant);return allowed;}
    },
    alarms:{
      onAlarm:event(), async get(key){return alarms.get(key);},
      async create(key,value){alarms.set(key,value);}, async clear(key){return alarms.delete(key);}
    },
    declarativeNetRequest:{
      async getEnabledRulesets(){return [...enabled];},
      async updateEnabledRulesets({enableRulesetIds,disableRulesetIds}){
        for(const n of disableRulesetIds) enabled.delete(n);
        for(const n of enableRulesetIds) enabled.add(n);
      },
      async getSessionRules(){return [...rules.values()];},
      async updateSessionRules({removeRuleIds,addRules}){
        for(const id of removeRuleIds) rules.delete(id);
        for(const rule of addRules) rules.set(rule.id,rule);
      },
      async getMatchedRules(){return {rulesMatchedInfo:[]};}
    }
  };
  if (firefox) {
    api.runtime.getBrowserInfo = ()=>({});
    globalThis.browser = api;
  } else globalThis.chrome = api;
  // Install the interceptor before the real worker and its dependencies load.
  // Even an unexpected URL gets a synthetic response, never a network request.
  let delayed;
  function delayNextLookup(){
    const pending = Promise.withResolvers();
    delayed = pending.promise;
    return pending.resolve;
  }
  globalThis.fetch = async (url,options)=>{
    if(url === base+'aliases.dat') {
      assets.push(url);
      return new Response(readFileSync(new URL('../src/aliases.dat',import.meta.url)));
    }
    external.push({url,options});
    if(delayed){
      // Simulate a reply that reaches JS after a browser abort.
      const result = delayed;
      delayed = null;
      return result;
    }
    return Response.json({ip:'192.0.2.123',timezone:'UTC'});
  };
  await import('../src/worker.js');
  const command = (action,extra={})=>new Promise(resolve=>{
    const message = {id:tab.id,origin,action,repeat:action==='vpn',...extra};
    assert.ok(api.runtime.onMessage.send(message,sender,resolve).includes(true));
  });
  async function alarm() {
    await Promise.all(api.alarms.onAlarm.send({name:'network-clock'}));
    await tick();
  }

  api.runtime.onInstalled.send();
  api.runtime.onStartup.send();
  await tick();
  assert.equal(peers.length,Number(firefox));
  if (firefox) {
    peers[0].onMessage.send({enabled:false,claude:true});
    await tick();
    assert.deepEqual(replies,[{state:'off',claude:'on'}]);
  }
  await alarm();
  assert.deepEqual([...enabled],[]);
  assert.equal((await command('adsRead')).state.enabled,false);
  assert.equal((await command('adsSet',{enabled:true,sources:['ru']})).state.enabled,true);
  const bad={...sender,url:base+'untrusted.html'};
  for (const action of ['shieldStatus','shieldSet','fingerprint']) {
    assert.ok(!api.runtime.onMessage.send({action,enabled:true},bad,()=>{}).includes(true));
  }
  assert.deepEqual(await command('shieldSet',{enabled:'yes'}),{error:'shield'});
  assert.equal(local.shifrusBrowserShield,undefined);
  if (!firefox) {
    const both=await Promise.all([command('shieldSet',{enabled:true}),command('shieldSet',{enabled:false})]);
    assert.deepEqual(both.map(x=>x.state.active),[true,false]);
    assert.equal(local.shifrusBrowserShield,undefined);
    assert.equal((await command('shieldSet',{enabled:true})).state.ok,true);
    const [rule]=[...rules.values()].filter(r=>r.id===1000003);
    assert.ok(rule.condition.requestDomains.includes('s-cdn.anthropic.com'));
    rules.delete(rule.id);
    assert.equal((await command('shieldStatus')).state.ok,false);
    api.runtime.onStartup.send();
    await tick();
    assert.equal((await command('shieldStatus')).state.active,true);
    await command('shieldSet',{enabled:false});
    assert.equal(rules.has(rule.id),false);
    assert.deepEqual([...enabled],['ru']);
  }
  assert.ok(!api.runtime.onMessage.send({action:'adsSet',enabled:false,sources:['ru']},bad,()=>{}).includes(true));
  assert.equal((await command('adsSite',{pause:true,origin:'https://stale.example'})).error,'ads');
  assert.equal((await command('adsSite',{pause:true})).state.paused,'www.microsoft.com');
  assert.deepEqual([...enabled],['ru']);
  assert.ok(!JSON.stringify(local).includes('www.microsoft.com'));
  assert.equal((await command('adsSet',{enabled:false,sources:['ru']})).state.enabled,false);
  assert.equal(rules.size,Number(firefox),'leave the independent desktop rule alone');
  assert.deepEqual(local.adLists,{enabled:false,sources:['ru']});
  delete local.adLists;
  for (const action of ['read','privacy','stats','manual','zone','filter','pause','resume']) {
    const reply = await command(action,{when:Date.now(),zone:'UTC',external:true,aliases:true});
    assert.equal(reply.error,undefined,action);
    if(action === 'pause') assert.deepEqual(session['filter:7'],{origin,paused:{external:true,aliases:true}});
  }
  api.tabs.onUpdated.send(tab.id,{status:'complete'});
  await tick();
  await alarm();
  assert.deepEqual(assets,[base+'aliases.dat']);
  assert.deepEqual(requests,[]);
  assert.deepEqual(external,[]);

  allowed = false;
  assert.equal((await command('vpn')).error,'permission');
  allowed = true;
  if(firefox) {
    // Location is allowed, but the optional local hostname check is not.
    assert.equal((await command('vpn',{verify:true})).error,'permission');
    assert.deepEqual(replies,[{state:'off',claude:'on'}]);
  }
  assert.deepEqual(external,[]);
  // An absent or non-boolean repeat flag must never opt into background polling.
  for (const repeat of [undefined,false,'true']) {
    const before=external.length;
    const once=await command('vpn',{repeat});
    assert.deepEqual(once.state,{origin,zone:'UTC',mode:'zone',offset:0});
    assert.deepEqual(session['clock:7'],once.state);
    if (!firefox) assert.deepEqual(requests.at(-1),{origins:['https://get.geojs.io/*']});
    assert.equal(alarms.has('network-clock'),false);
    api.tabs.onUpdated.send(tab.id,{status:'complete'});
    await tick();
    await alarm();
    assert.equal(external.length,before+1);
    assert.equal(external.at(-1).url,'https://get.geojs.io/v1/ip/geo.json');
    assert.deepEqual((await command('read')).state,once.state);
  }
  assert.equal((await command('vpn')).state.mode,'vpn');
  const failOnce=delayNextLookup();
  const countOnce=external.length;
  const singleCheck=command('vpn',{repeat:false});
  await tick();
  failOnce(new Response('unavailable',{status:503}));
  assert.equal((await singleCheck).error,'offline');
  assert.equal(alarms.has('network-clock'),false);
  assert.equal(session['clock:7'],undefined);
  await alarm();
  assert.equal(external.length,countOnce+1,'no fallback or old timer after a single check');
  external.length=requests.length=0;
  assert.equal((await command('vpn')).state.mode,'vpn');
  assert.equal(external.length,1);
  assert.equal(session['clock:7'].instant,undefined);
  assert.equal(session['clock:7'].local,undefined);
  assert.deepEqual(alarms.get('network-clock'),{periodInMinutes:1});
  await alarm();
  assert.equal(external.length,2);
  allowed = false;
  api.permissions.onRemoved.send({origins:['https://get.geojs.io/*']});
  await tick();
  assert.equal(session['clock:7'],undefined);
  assert.equal(alarms.has('network-clock'),false);
  allowed = true;
  await alarm();
  assert.equal(external.length,2);

  assert.equal((await command('vpn')).state.mode,'vpn');
  api.tabs.onRemoved.send(tab.id);
  await tick();
  await alarm();
  assert.equal(external.length,3);
  for(const {url,options} of external) {
    assert.equal(url,'https://get.geojs.io/v1/ip/geo.json');
    assert.deepEqual({...options,signal:undefined},{
      credentials:'omit',cache:'no-store',redirect:'error',referrerPolicy:'no-referrer',signal:undefined
    });
  }
  assert.equal(session['clock:7'],undefined);
  assert.equal(session['filter:7'],undefined);
  // An earlier network selection must not override a newer manual choice,
  // even when a Chromium permission prompt outlives the original popup.
  const prompt = Promise.withResolvers();
  const request = api.permissions.request;
  if (!firefox) api.permissions.request = () => prompt.promise;
  const superseded = command('vpn');
  assert.equal((await command('zone',{zone:'Europe/Paris'})).state.zone,'Europe/Paris');
  prompt.resolve(true);
  assert.ok((await superseded).error);
  api.permissions.request = request;
  assert.equal(session['clock:7'].mode,'zone');
  assert.equal(session['clock:7'].zone,'Europe/Paris');
  assert.equal(external.length,3);
  await command('reset');
  badDate=true;
  assert.equal((await command('zone',{zone:'Asia/Tokyo'})).error,'calendar');
  assert.equal(session['clock:7'],undefined);
  assert.equal(vm.runInContext('Date===native',documents.get(7)),true);
  badDate=false;
  await command('zone',{zone:'Europe/Paris'});
  rejectClock=true;
  assert.equal((await command('zone',{zone:'Asia/Tokyo'})).error,'calendar');
  assert.equal(session['clock:7'],undefined);
  assert.equal(vm.runInContext('Date===native',documents.get(7)),true);
  rejectClock=false;

  await command('vpn');
  const count = external.length;
  api.tabs.onUpdated.send(tab.id,{status:'complete'});
  await tick();
  assert.equal(external.length,count);
  session['clock:7'].checkedAt-=61000;
  const resume=delayNextLookup();
  api.tabs.onUpdated.send(tab.id,{status:'complete'});
  await tick();
  assert.equal(external.length,count+1);
  resume(Response.json({timezone:'Pacific/Kiritimati'}));
  await tick();
  assert.equal(session['clock:7'].zone,'Pacific/Kiritimati');
  allowed=false;
  api.tabs.onUpdated.send(tab.id,{status:'complete'});
  await tick();
  assert.equal(session['clock:7'],undefined);
  assert.equal(vm.runInContext('Date===native',documents.get(7)),true);
  assert.equal(external.length,count+1);
  allowed=true;
  for (const cancel of ['revoke','late','reset','close','navigate']) {
    const before = external.length;
    const complete = delayNextLookup();
    const result = command('vpn');
    await tick();
    assert.equal(external.length,before+1);
    const signal = external.at(-1).options.signal;
    assert.equal(signal.aborted,false);
    assert.equal(session['clock:7'],undefined);
    let cleanup = [];
    if(cancel==='revoke') {
      allowed = false;
      cleanup = api.permissions.onRemoved.send(firefox ? {data_collection:['locationInfo']} :
        {origins:['https://get.geojs.io/*']});
    } else if(cancel==='late') {
      // A permissions change may be visible before the event is delivered.
      allowed = false;
    } else if(cancel==='reset') {
      cleanup = [command('reset')];
    } else if(cancel==='close') {
      api.tabs.onRemoved.send(tab.id);
    } else {
      api.tabs.onUpdated.send(tab.id,{url:'https://other.example/',status:'loading'});
    }
    if(cancel!=='late')assert.equal(signal.aborted,true,cancel);
    complete(cancel==='late'||cancel==='revoke'?Response.json({timezone:'UTC'}):new Response(null,{status:503}));
    assert.ok((await result).error,cancel);
    await Promise.all(cleanup);
    await tick();
    allowed = true;
    await alarm();
    assert.equal(external.length,before+1,'unexpected fallback or scheduled lookup after '+cancel);
    assert.equal(session['clock:7'],undefined);
    assert.equal(alarms.has('network-clock'),false);
  }
  // Two tabs may share a lookup. Losing one leaves the other able to finish.
  for (const id of [7,8]) assert.equal((await command('vpn',{id})).state.mode,'vpn');
  const before = external.length;
  const complete = delayNextLookup();
  const refresh = alarm();
  await tick();
  assert.equal(external.length,before+1);
  api.tabs.onRemoved.send(7);
  assert.equal(external.at(-1).options.signal.aborted,false);
  complete(Response.json({timezone:'Europe/Paris'}));
  await refresh;
  assert.equal(session['clock:7'],undefined);
  assert.equal(session['clock:8'].zone,'Europe/Paris');
  const release = delayNextLookup();
  const updating = alarm();
  await tick();
  allowed = false;
  const revoked = api.permissions.onRemoved.send({origins:['https://ipwho.is/*']});
  assert.equal(external.at(-1).options.signal.aborted,true);
  release(new Response(null,{status:503}));
  await Promise.all([updating,...revoked]);
  assert.equal(session['clock:8'],undefined);
  assert.equal(alarms.has('network-clock'),false);
  assert.equal(external.length,before+2);
  // The global stop is available even on an internal page. Only the extension
  // popup may request it. Manual clocks and ad blocking stay independent.
  const grants={origins:['https://get.geojs.io/*','https://ipwho.is/*','https://unrelated.test/*']};
  if(firefox)grants.data_collection=['locationInfo','browsingActivity'];
  api.permissions.getAll=async()=>structuredClone(grants);
  let deny=false;
  api.permissions.remove=async change=>{
    if(deny)return false;
    for (const [k,v] of Object.entries(change)){
      grants[k]=grants[k].filter(value=>!v.includes(value));
    }
    if(change.origins)allowed=false;
    return true;
  };
  assert.ok(!api.runtime.onMessage.send({action:'stopNetworkClock'},bad,()=>{}).includes(true));
  allowed=true;
  await command('zone',{zone:'Europe/Paris'});
  await command('vpn',{id:8});
  await command('adsSet',{enabled:true,sources:['privacy']});
  const finish=delayNextLookup();
  const refreshing=alarm();
  await tick();
  const checking=external.at(-1).options.signal;
  assert.equal(checking.aborted,false);
  const stop=command('stopNetworkClock',{id:undefined,origin:undefined});
  assert.equal(checking.aborted,true);
  finish(Response.json({timezone:'UTC'}));
  assert.deepEqual(await stop,{stopped:true});
  await refreshing;
  assert.equal(session['clock:8'],undefined);
  assert.equal(session['clock:7'].zone,'Europe/Paris');
  assert.equal(vm.runInContext('Date===native',documents.get(8)),true);
  assert.deepEqual([...enabled],['privacy']);
  assert.deepEqual(grants.origins,['https://unrelated.test/*']);
  if(firefox)assert.deepEqual(grants.data_collection,[]);
  assert.equal(alarms.has('network-clock'),false);
  await command('reset');
  await command('adsSet',{enabled:false,sources:['privacy']});
  delete local.adLists;
  // Do not claim a partial removal as successful.
  deny=true;
  grants.origins.push('https://ipwho.is/*');
  assert.deepEqual(await command('stopNetworkClock'),{error:'permission'});
  deny=false;
  assert.deepEqual(await command('stopNetworkClock'),{stopped:true});
  assert.deepEqual(grants.origins,['https://unrelated.test/*']);
  await alarm();
  assert.equal(external.length,before+4);
  if(firefox) {
    peers[0].onMessage.send({enabled:false,claude:false,quit:true});
    await tick();
    peers[0].onDisconnect.send();
    await tick();
    await Promise.all(api.runtime.onMessage.send({action:'desktopStatus'},sender));
    assert.equal(session.desktopQuit,true);
    assert.equal(peers.length,1);
    assert.deepEqual(replies,[{state:'off',claude:'on'},{state:'off',claude:'off'}]);
  }
  assert.equal(rules.size,0);
  assert.deepEqual(local,{});
  assert.doesNotMatch(JSON.stringify(writes),/private-path|search-secret|fragment-secret|192\.0\.2\.123/);
  assert.equal(external.length,before+4);
}
