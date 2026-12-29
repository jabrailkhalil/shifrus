import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import test from 'node:test';
import {setImmediate as tick} from 'node:timers/promises';
import {Worker, isMainThread, workerData} from 'node:worker_threads';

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
  const session = {}, local = {}, rules = new Map(), alarms = new Map();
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
    tabs:{onUpdated:event(),onRemoved:event(),async get(id){assert.equal(id,tab.id);return tab;}},
    action:{async setBadgeText(){},async setBadgeBackgroundColor(){}},
    scripting:{async executeScript(){return [{result:true}];}},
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
  globalThis.fetch = async (url,options)=>{
    if(url === base+'aliases.dat') {
      assets.push(url);
      return new Response(readFileSync(new URL('../src/aliases.dat',import.meta.url)));
    }
    external.push({url,options});
    return Response.json({ip:'192.0.2.123',timezone:'UTC'});
  };
  await import('../src/worker.js');
  const command = (action,extra={})=>new Promise(resolve=>{
    const message = {id:tab.id,origin,action,...extra};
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
  assert.equal((await command('vpn')).state.mode,'vpn');
  assert.equal(external.length,1);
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
  assert.equal(external.length,3);
}
