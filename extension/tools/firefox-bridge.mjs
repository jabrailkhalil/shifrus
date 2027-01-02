import assert from 'node:assert/strict';
import test from 'node:test';
import {readFileSync} from 'node:fs';
import {setImmediate as tick} from 'node:timers/promises';
import {firefoxSettings, startFirefoxBridge} from '../src/firefox-bridge.js';
import {claudeFilter, claudeRuleID} from '../src/claude-filter.js';
import {domains} from '../src/domains.js';
import {createBrowserShield,shieldRuleID} from '../src/browser-shield.js';

const target = 'reject_trackers_and_partition_foreign';
const available = 'controllable_by_this_extension';
const owner = 'controlled_by_this_extension';
const other = 'controlled_by_other_extensions';
const sender = {id: 'shifrus@clickn.dev', url:'moz-extension://test/popup.html'};

function event() {
  let listener;
  return {addListener(fn) { listener = fn; }, send(...args) { return listener(...args); }};
}

function setting(original, control = available) {
  return {
    writes: [], clears: 0, current: original, level: control,
    async get() { return {value:this.current, levelOfControl:this.level}; },
    async set({value}) {
      this.writes.push(value);
      this.current = value;
      this.level = owner;
      return true;
    },
    async clear() {
      ++this.clears;
      if (this.level === owner) {
        this.current = original;
        this.level = control;
      }
      return true;
    }
  };
}

function fixture(behavior = 'allow_all', control = available) {
  const local = {}, session = {}, alarms = new Map(), peers = [];
  const manual = {id:1,action:{type:'block'},condition:{tabIds:[19],initiatorDomains:['demo.test']}};
  const rules = new Map([[manual.id, manual]]);
  const updates = [];
  const cookies = setting({behavior,nonPersistentCookies:true},control);
  const tracking = setting('private_browsing');
  const storage = data => ({
    async get() { return structuredClone(data); },
    async set(values) { Object.assign(data, structuredClone(values)); },
    async remove(key) { delete data[key]; }
  });
  const api = {
    declarativeNetRequest:{
      async getSessionRules() { return structuredClone([...rules.values()]); },
      async updateSessionRules({removeRuleIds,addRules}) {
        updates.push({removeRuleIds,addRules});
        for (const id of removeRuleIds) rules.delete(id);
        for (const rule of addRules) rules.set(rule.id, structuredClone(rule));
      }
    },
    privacy: {websites:{cookieConfig:cookies, trackingProtectionMode:tracking}},
    storage: {local:storage(local), session:storage(session)},
    runtime: {
      id:sender.id, getURL:p=>'moz-extension://test/'+p,
      onMessage:event(),onStartup:event(),onInstalled:event(),
      connectNative(name) {
        assert.equal(name,'dev.clickn.shifrus');
        const peer = {
          replies: [], onMessage:event(), onDisconnect:event(),
          postMessage(data) { this.replies.push(data); },
          disconnect() { this.closed = true; }
        };
        peers.push(peer);
        return peer;
      }
    },
    alarms: {onAlarm:event(), async get(key) { return alarms.get(key); },
      async create(key,alarm) { alarms.set(key, alarm); }, async clear(key) { alarms.delete(key); }}
  };
  return {api,cookies,tracking,peers,local,session,alarms,manual,rules,updates};
}

test('The Firefox adapter before engine integration adds only the desktop and privacy permissions, never cookies or host access',()=>{
  const read = path => JSON.parse(readFileSync(new URL('../'+path+'/manifest.json',import.meta.url)));
  const firefox = read('firefox'), chromium = read('src');
  assert.equal(firefox.version,'1.5.1');
  assert.equal(firefox.browser_specific_settings.gecko.id,sender.id);
  assert.deepEqual(firefox.permissions, [...chromium.permissions,'privacy','nativeMessaging']);
  assert.deepEqual(firefox.optional_host_permissions,chromium.optional_host_permissions);
  assert.equal(firefox.host_permissions,undefined);
  assert.equal(firefox.content_scripts,undefined);
});

test('Firefox applies two private layers, preserves lifetime and restores after worker restart',async()=>{
  const {api,cookies,tracking,local} = fixture('reject_trackers');
  assert.ok(await firefoxSettings(api).enable(false));
  assert.deepEqual(cookies.writes,[{behavior:target,nonPersistentCookies:true}]);
  assert.deepEqual(tracking.writes,['always']);
  assert.ok(await firefoxSettings(api).release());
  assert.deepEqual(cookies.current,{behavior:'reject_trackers',nonPersistentCookies:true});
  assert.equal(tracking.current,'private_browsing');
  assert.deepEqual(local,{});
});

test('One browser click survives restart and releases only the changes it owns',async()=>{
  for (const original of [false,true]) {
    const {api,rules,local,cookies,tracking,manual}=fixture();
    const native=api.privacy.websites.resistFingerprinting=setting(original);
    const start=()=>createBrowserShield(api,firefoxSettings(api));
    const shield=start();
    assert.deepEqual(await shield.set(true),{local:true,desktop:false,active:true,ok:true});
    assert.equal(native.current,original);
    assert.equal(tracking.current,'always');
    assert.equal(cookies.current.behavior,target);
    assert.equal(local.shifrusBrowserShield,true);
    rules.delete(shieldRuleID);
    assert.equal((await shield.status()).ok,false);
    assert.ok(!rules.has(shieldRuleID),'status must not silently repair a lost rule');
    const restarted=start();
    assert.equal(await restarted.restore(),'on');
    assert.deepEqual(await restarted.fingerprint('native'),{active:original,locked:original});
    assert.deepEqual(await restarted.set(false),{local:false,desktop:false,active:false,ok:true});
    assert.equal(native.current,original);
    assert.equal(native.clears,0);
    assert.equal(cookies.current.behavior,'allow_all');
    assert.equal(tracking.current,'private_browsing');
    assert.deepEqual([...rules.values()],[manual]);
    assert.deepEqual(local,{});
  }
});

test('The desktop and the browser can each keep the shield active independently',async()=>{
  const {api,peers,cookies,rules}=fixture();
  const native=api.privacy.websites.resistFingerprinting=setting(false);
  const shield=createBrowserShield(api,firefoxSettings(api));
  startFirefoxBridge(api,undefined,shield);
  await tick();
  const peer=peers[0];
  const pulse=async enabled=>{
    peer.onMessage.send({enabled,claude:false});
    await tick();
    assert.equal(peer.replies.at(-1).state,enabled?'on':'off');
  };
  await shield.set(true);
  await pulse(true);
  await shield.set(false);
  assert.deepEqual(await shield.status(),{local:false,desktop:true,active:true,ok:true});
  await shield.set(true);
  await pulse(false);
  await pulse(true);
  peer.onDisconnect.send();
  await tick();
  assert.deepEqual(await shield.status(),{local:true,desktop:false,active:true,ok:true});
  assert.equal(cookies.writes.length,1);
  assert.equal(native.clears,0);
  await shield.set(false);
  assert.equal(native.clears,0);
  assert.ok(!rules.has(shieldRuleID));
});

test('Older automatic resistance is cleared once and manual changes survive desktop pulses',async()=>{
  const {api,local}=fixture();
  const native=api.privacy.websites.resistFingerprinting=setting(false);
  await native.set({value:true});
  local.desktopShieldLayers={resistFingerprinting:true};
  const shield=createBrowserShield(api,firefoxSettings(api));
  assert.equal(await shield.desktop(true),'on');
  assert.equal(native.current,false);
  assert.equal(local.desktopShieldLayers.resistFingerprinting,undefined);
  await shield.fingerprint('native',true);
  assert.equal(await shield.desktop(true,true),'on');
  assert.equal(native.current,true);
  assert.equal(native.clears,1);
  await shield.fingerprint('native',false);
  assert.equal(native.current,false);
});

test('Browser shield leaves manually enabled resistance and script filter on',async()=>{
  const {api}=fixture();
  const native=api.privacy.websites.resistFingerprinting=setting(false);
  const shield=createBrowserShield(api,firefoxSettings(api));
  await shield.fingerprint('native',true);
  await shield.fingerprint('scripts',true);
  await shield.set(true);
  await shield.set(false);
  assert.equal(native.clears,0);
  assert.equal((await shield.fingerprint('native')).active,true);
  assert.equal((await shield.fingerprint('scripts')).active,true);
});

test('An unconfirmed Firefox setting rolls back fresh changes and preserves managed controls',async()=>{
  const {api,cookies,tracking,rules}=fixture();
  tracking.level=other;
  const native=api.privacy.websites.resistFingerprinting=setting(false,other);
  const shield=createBrowserShield(api,firefoxSettings(api));
  assert.equal((await shield.set(true)).ok,false);
  assert.ok(!rules.has(shieldRuleID));
  assert.equal(cookies.current.behavior,'allow_all');
  assert.equal(tracking.current,'private_browsing');
  assert.equal(native.writes.length+native.clears,0);
  assert.equal((await shield.set(false)).ok,true);
});

test('A failed restore can be retried and a colliding rule is never removed',async()=>{
  const {api,rules,cookies,manual}=fixture();
  const shield=createBrowserShield(api,firefoxSettings(api));
  await shield.set(true);
  const clear=cookies.clear;
  cookies.clear=async()=>{throw Error('busy');};
  assert.equal((await shield.set(false)).ok,false);
  cookies.clear=clear;
  assert.equal((await shield.set(false)).ok,true);
  rules.set(shieldRuleID,{...manual,id:shieldRuleID});
  await assert.rejects(shield.set(true),/conflict/);
  await assert.rejects(shield.set(false),/conflict/);
  assert.ok(rules.has(shieldRuleID));
});

test('Firefox preserves strong controls and does not change settings owned by another extension',async()=>{
  for (const behavior of ['reject_all','reject_third_party',target]) {
    const {api,cookies,tracking} = fixture(behavior,other);
    tracking.level = other;
    tracking.current = 'always';
    const settings = firefoxSettings(api);
    assert.ok(await settings.enable(false));
    assert.ok(await settings.release());
    assert.equal(cookies.writes.length + tracking.writes.length + cookies.clears + tracking.clears,0);
  }
  for (const [mode,level] of [['allow_visited',available],['unknown',available],['allow_all',other],['allow_all','not_controllable']]) {
    const {api,cookies,tracking} = fixture(mode,level);
    const settings = firefoxSettings(api);
    assert.equal(await settings.enable(false),false);
    assert.ok(await settings.release());
    assert.equal(cookies.writes.length + tracking.writes.length + cookies.clears + tracking.clears,0);
  }
});

test('Firefox handles incompatible isolation, no optional tracking API, and a newer add-on',async()=>{
  const {api,cookies} = fixture();
  const settings = firefoxSettings(api);
  api.privacy.websites.firstPartyIsolate = setting(true);
  assert.equal(await settings.enable(false),false);
  assert.equal(cookies.writes.length,0);
  delete api.privacy.websites.firstPartyIsolate;
  delete api.privacy.websites.trackingProtectionMode;
  assert.ok(await settings.enable(false));
  cookies.level = other;
  cookies.current = {behavior:'reject_all'};
  assert.ok(await settings.release());
  assert.equal(cookies.clears,1);
  assert.equal(cookies.current.behavior,'reject_all');
});

test('Firefox replies with state only, rechecks heartbeats and restores on disconnect',async()=>{
  const {api,cookies,tracking,peers,session,alarms} = fixture();
  startFirefoxBridge(api);
  await tick();
  const [peer] = peers;
  for (const enabled of [true,true,false,true]) {
    peer.onMessage.send({enabled});
    await tick();
  }
  assert.deepEqual(peer.replies,[{state:'on'},{state:'on'},{state:'off'},{state:'on'}]);
  assert.equal(cookies.writes.length,2);
  assert.equal(tracking.writes.length,2);
  peer.onDisconnect.send();
  await tick();
  assert.equal(session.desktopShield,'offline');
  assert.equal(cookies.clears,2);
  assert.equal(tracking.clears,2);
  assert.equal(alarms.size,1);
  const [[name,timer]] = alarms;
  assert.ok(timer.delayInMinutes >= 1);
  assert.deepEqual(await api.runtime.onMessage.send({action:'desktopStatus'},sender),
    {desktop:'offline',claude:'off'});
  assert.equal(alarms.get(name),timer);
  api.alarms.onAlarm.send({name:'network-clock'});
  api.runtime.onStartup.send();
  await tick();
  assert.equal(peers.length,1);
  api.alarms.onAlarm.send({name});
  await tick();
  assert.equal(peers.length,2);
  peer.onMessage.send({enabled:true});
  peers[1].onMessage.send({enabled:true,site:'must-not-be-accepted'});
  await tick();
  assert.equal(cookies.writes.length,2);
  assert.equal(peers[1].replies.length,0);
});

test('Desktop Quit restores Firefox, ends tab sessions, and does not keep waking the host',async()=>{
  const {api,cookies,peers,session,alarms} = fixture();
  let resets = 0;
  startFirefoxBridge(api,async () => {resets++;});
  await tick();
  const [peer] = peers;
  peer.onMessage.send({enabled:true,claude:true});
  await tick();
  peer.onMessage.send({enabled:false,claude:false});
  await tick();
  assert.equal(resets,0);
  peer.onMessage.send({enabled:true,claude:true});
  await tick();
  peer.onMessage.send({enabled:false,claude:false,quit:true});
  await tick();
  assert.deepEqual(peer.replies.at(-1),{state:'off',claude:'off'});
  peer.onDisconnect.send();
  await tick();
  assert.equal(resets,1);
  assert.equal(session.desktopQuit,true);
  assert.equal(session.desktopShield,'offline');
  assert.equal(cookies.clears,2);
  assert.equal(alarms.size,0);
  api.runtime.onStartup.send();
  await tick();
  assert.equal(peers.length,1);
  assert.deepEqual(await api.runtime.onMessage.send({action:'desktopStatus'},sender),
    {desktop:'offline',claude:'off'});
  assert.equal(peers.length,1);
  assert.equal(session.desktopQuit,true);
  await api.runtime.onMessage.send({action:'desktopReconnect'},sender);
  assert.equal(peers.length,2);
  assert.equal(session.desktopQuit,undefined);
  peers[1].onMessage.send({enabled:true,claude:false,quit:true});
  await tick();
  assert.equal(resets,1);
  assert.equal(peers[1].closed,true);
});

test('After Quit the popup shows Connect and only clicking it replaces the old port',async t=>{
  const {api,peers,session}=fixture();
  startFirefoxBridge(api);
  await tick();
  const [peer]=peers;
  peer.onMessage.send({enabled:false,claude:false,quit:true});
  await tick();
  // The host can still be closing its port while the popup is opened.
  const nodes=new Map();
  const getElementById=id=>{
    if(!nodes.has(id)) nodes.set(id,{hidden:true,dataset:{},classList:{toggle(){}},add(){},setAttribute(){},addEventListener(){}});
    return nodes.get(id);
  };
  api.runtime.getBrowserInfo=()=>({});
  api.runtime.sendMessage=request=>api.runtime.onMessage.send(request,sender);
  api.storage.onChanged=event();
  api.i18n={getUILanguage:()=>'en'};
  api.tabs={query:async()=>[{url:'about:blank'}]};
  globalThis.browser=api;
  getElementById('form').elements={mode:{value:'zone'}};
  globalThis.document={documentElement:{},getElementById};
  globalThis.Option=class {};
  t.after(()=>{delete globalThis.browser;delete globalThis.document;delete globalThis.Option;});
  await import('../src/popup.js');
  await tick();
  const button=getElementById('desktopRetry');
  assert.equal(getElementById('desktopShield').hidden,false);
  assert.equal(button.hidden,false);
  assert.equal(button.textContent,'Connect');
  assert.equal(session.desktopQuit,true);
  assert.equal(peers.length,1);
  await button.onclick();
  assert.equal(peer.closed,true);
  assert.equal(peers.length,2);
  assert.equal(session.desktopQuit,undefined);
  peers[1].onMessage.send({enabled:true,claude:true});
  await tick();
  assert.deepEqual(peers[1].replies.at(-1),{state:'on',claude:'on'});
  peers[1].onDisconnect.send();
  await tick();
});

test('After Quit failed restoration retries locally across worker restarts',async()=>{
  const {api,peers,cookies,local,session,alarms}=fixture();
  startFirefoxBridge(api);
  await tick();
  peers[0].onMessage.send({enabled:true,claude:true});
  await tick();
  const clear=cookies.clear;
  cookies.clear=async()=>{throw Error('temporarily unavailable')};
  peers[0].onMessage.send({enabled:false,claude:false,quit:true});
  await tick();
  peers[0].onDisconnect.send();
  await tick();
  assert.equal(session.desktopShield,'restore');
  const [[name,timer]]=alarms;
  assert.equal(timer.delayInMinutes,1);
  startFirefoxBridge(api);
  await tick();
  assert.equal(peers.length,1);
  assert.equal(session.desktopQuit,true);
  cookies.clear=clear;
  api.alarms.onAlarm.send({name});
  await tick();
  assert.equal(peers.length,1);
  assert.equal(session.desktopQuit,true);
  assert.equal(session.desktopShield,'offline');
  assert.equal(cookies.level,available);
  assert.deepEqual(local,{});
  assert.equal(alarms.size,0);
});

test('Firefox rolls back partial failure and only allows the extension popup to reconnect',async()=>{
  const {api,cookies,tracking,peers,session} = fixture();
  tracking.level = other;
  startFirefoxBridge(api);
  await tick();
  const [peer] = peers;
  peer.onMessage.send({enabled:true});
  await tick();
  assert.deepEqual(peer.replies,[{state:'blocked'}]);
  assert.equal(tracking.writes.length,0);
  assert.equal(tracking.clears,0);
  assert.equal(cookies.level,available);
  assert.equal(session.desktopShield,'blocked');
  const request = {action:'desktopReconnect'};
  assert.equal(api.runtime.onMessage.send(request,{...sender,url:'https://demo.test/'}),undefined);
  assert.equal(peers.length,1);
  await api.runtime.onMessage.send(request,sender);
  assert.equal(peers.length,2);
  tracking.level = available;
  peers[1].onMessage.send({enabled:true});
  await tick();
  assert.equal(session.desktopShield,'on');
  peers[1].onDisconnect.send();
  await tick();
  assert.equal(cookies.level,available);
});

test('A disconnect during an ongoing Firefox write cannot leave active settings behind',async()=>{
  const {api,cookies,tracking,peers,local,session} = fixture();
  const set = cookies.set.bind(cookies);
  let proceed;
  cookies.set = async data => {
    await new Promise(resolve=>{proceed=resolve;});
    return set(data);
  };
  startFirefoxBridge(api);
  await tick();
  peers[0].onMessage.send({enabled:true});
  await tick();
  peers[0].onDisconnect.send();
  proceed();
  await tick();
  assert.equal(cookies.level,available);
  assert.equal(tracking.level,available);
  assert.deepEqual(local,{});
  assert.equal(session.desktopShield,'offline');
  assert.equal(peers[0].replies.length,0);
});

test('Claude rule uses the local tracker list and never matches first-party requests or navigation',async()=>{
  const {api,rules,manual,updates} = fixture();
  const apply = claudeFilter(api);
  assert.equal(await apply(true),'on');
  assert.equal(await apply(true),'on');
  assert.equal(updates.length,1);
  const {action,condition:c} = rules.get(claudeRuleID);
  assert.equal(action.type,'block');
  assert.deepEqual(c.initiatorDomains,['claude.ai']);
  assert.equal(c.domainType,'thirdParty');
  const sift = 's-cdn.anthropic.com';
  assert.deepEqual(c.requestDomains,[...domains,sift]);
  assert.ok(!c.excludedRequestDomains.some(d=>d===sift || sift.endsWith('.'+d)));
  for (const service of ['anthropic.com','api.anthropic.com','auth.anthropic.com','console.anthropic.com']) {
    assert.ok(!c.requestDomains.some(d=>d===service || service.endsWith('.'+d)));
  }
  assert.deepEqual(c.resourceTypes,['script','image','ping','xmlhttprequest']);
  assert.equal(c.tabIds,undefined);
  for (const host of ['claude.ai','claude.com','claudeusercontent.com',
                     'accounts.google.com','challenges.cloudflare.com','stripe.com']) {
    assert.ok(c.excludedRequestDomains.includes(host));
  }
  // A new background worker must clean up session rules from its predecessor.
  assert.equal(await claudeFilter(api)(false),'off');
  assert.deepEqual([...rules.values()],[manual]);
  assert.deepEqual(updates.at(-1),{removeRuleIds:[claudeRuleID],addRules:[]});
});

test('Independent switches report confirmed states and a disconnect only removes our session rule',async()=>{
  const {api,cookies,peers,session,rules,manual,updates} = fixture();
  startFirefoxBridge(api);
  await tick();
  const [peer] = peers;
  for (const [enabled,claude] of [[false,false],[false,true],[true,true],[true,false],[false,true]]) {
    peer.onMessage.send({enabled,claude});
    await tick();
    const state = enabled ? 'on' : 'off', filter = claude ? 'on' : 'off';
    assert.deepEqual(peer.replies.at(-1),{state, claude:filter});
    assert.deepEqual(await api.runtime.onMessage.send({action:'desktopStatus'},sender),{desktop:state,claude:filter});
    assert.equal(rules.has(claudeRuleID),claude);
    assert.equal(rules.has(shieldRuleID),enabled);
    assert.equal(cookies.level,enabled ? owner : available);
  }
  peer.onDisconnect.send();
  await tick();
  assert.equal(updates.length,6);
  assert.deepEqual([...rules.values()],[manual]);
  assert.deepEqual(session,{desktopShield:'offline',desktopClaude:'off'});
});

test('An unavailable Claude filter and a Firefox settings conflict are reported independently',async()=>{
  const {api,cookies,peers,rules,manual} = fixture();
  cookies.level = other;
  startFirefoxBridge(api);
  await tick();
  const [peer] = peers;
  peer.onMessage.send({enabled:true,claude:true});
  await tick();
  assert.deepEqual(peer.replies.at(-1),{state:'blocked',claude:'on'});
  peer.onMessage.send({enabled:false,claude:false});
  await tick();
  cookies.level = available;
  const dnr = api.declarativeNetRequest;
  const original = dnr.updateSessionRules;
  dnr.updateSessionRules = async change=>{
    if (change.addRules.some(r=>r.id===claudeRuleID)) throw Error('unavailable');
    return original(change);
  };
  peer.onMessage.send({enabled:true,claude:true});
  await tick();
  assert.deepEqual(peer.replies.at(-1),{state:'on',claude:'blocked'});
  dnr.updateSessionRules = original;
  peer.onMessage.send({enabled:true,claude:true});
  await tick();
  assert.deepEqual(peer.replies.at(-1),{state:'on',claude:'on'});
  peer.onMessage.send({enabled:true,claude:'on'});
  await tick();
  assert.equal(peer.closed,true);
  assert.equal(cookies.level,available);
  assert.deepEqual([...rules.values()],[manual]);
});

test('An unexpected ID collision cannot overwrite or remove a manually set rule',async()=>{
  const {api,rules,updates,manual} = fixture();
  rules.set(claudeRuleID,{...manual,id:claudeRuleID});
  const set = claudeFilter(api);
  assert.equal(await set(true),'blocked');
  assert.equal(await set(false),'off');
  assert.equal(updates.length,0);
  assert.equal(rules.size,2);
});

test('Disconnect during a pending rule update rolls it back before reconnecting',async()=>{
  const {api,peers,rules,manual} = fixture();
  const dnr = api.declarativeNetRequest;
  const update = dnr.updateSessionRules;
  let finish;
  dnr.updateSessionRules = async change=>{
    if (change.addRules.length) await new Promise(resolve=>{finish=resolve;});
    await update(change);
  };
  startFirefoxBridge(api);
  await tick();
  peers[0].onMessage.send({enabled:false,claude:true});
  await tick();
  peers[0].onDisconnect.send();
  finish();
  await tick();
  assert.equal(peers[0].replies.length,0);
  assert.deepEqual([...rules.values()],[manual]);
});

test('clock consent transmits one bare name locally and keeps ACK independent',async()=>{
  const {api,peers}=fixture();
  const route=startFirefoxBridge(api);
  await tick();
  const [peer]=peers;
  peer.onMessage.send({enabled:false,claude:false}); await tick();
  assert.equal(await route('https://host.example/path'),null);
  assert.equal(await route('127.0.0.1'),null);
  const check=route('test.example');
  assert.equal(peer.replies.length,2);
  const text=peer.replies[1].clock;
  assert.match(text,/^[0-9a-f]{16}:test\.example$/);
  const reply={clock:text.split(':')[0],status:'match',mask:2,stamp:'af'};
  peer.onMessage.send(reply); assert.deepEqual(await check,reply);
  const lost=route('test.example');
  peer.onDisconnect.send();
  assert.equal(await lost,null);
  await tick();
});

test('Chromium pairs only after consent, acknowledges the shield and releases it on revocation',async()=>{
  const {api,peers,rules,manual}=fixture();
  let allowed=false;
  api.runtime.getManifest=()=>({optional_permissions:['nativeMessaging']});
  api.permissions={onRemoved:event(),contains:async grant=>{
    assert.deepEqual(grant,{permissions:['nativeMessaging']});
    return allowed;
  }};
  startFirefoxBridge(api,undefined,createBrowserShield(api,null));
  const send=action=>new Promise(resolve=>{
    assert.equal(api.runtime.onMessage.send({action},sender,resolve),true);
  });
  assert.equal((await send('desktopStatus')).desktop,'offline');
  assert.equal(peers.length,0);
  allowed=true;
  await send('desktopReconnect');
  const [peer]=peers;
  peer.onMessage.send({enabled:true,claude:true});
  assert.equal((await send('desktopStatus')).desktop,'on');
  assert.deepEqual(peer.replies,[{state:'on',claude:'on'}]);
  assert.ok(rules.has(shieldRuleID)&&rules.has(claudeRuleID));
  allowed=false;
  api.permissions.onRemoved.send({permissions:['nativeMessaging']});
  assert.equal((await send('desktopStatus')).desktop,'offline');
  assert.ok(peer.closed);
  assert.deepEqual([...rules.values()],[manual]);
});

test('Mac reconnects after a browser-first startup and stops retries on explicit removal',async()=>{
  const first=fixture();
  first.api.runtime.getPlatformInfo=async()=>({os:'mac'});
  startFirefoxBridge(first.api);
  await tick();
  first.peers[0].onMessage.send({enabled:true,claude:true});
  await tick();
  assert.equal(first.local.shifrusMacPaired,true);
  first.peers[0].onDisconnect.send();
  await tick();
  const {api,peers,local,alarms,session}=fixture();
  api.runtime.getPlatformInfo=first.api.runtime.getPlatformInfo;
  local.shifrusMacPaired=first.local.shifrusMacPaired;
  startFirefoxBridge(api);
  await tick();
  peers[0].onDisconnect.send();
  await tick();
  assert.equal(alarms.get('shifrus-native-retry').delayInMinutes,1);
  api.alarms.onAlarm.send({name:'shifrus-native-retry'});
  await tick();
  peers[1].onMessage.send({enabled:true,claude:true});
  await tick();
  assert.equal(session.desktopShield,'on');
  peers[1].onMessage.send({enabled:false,claude:false,removed:true});
  await tick();
  assert.equal(local.shifrusMacPaired,false);
  assert.equal(session.desktopShield,'offline');
  assert.deepEqual(peers[1].replies.at(-1),{state:'off',claude:'off'});
  peers[1].onDisconnect.send();
  await tick();
  api.runtime.onStartup.send();
  await tick();
  assert.equal(peers.length,2);
  assert.equal(alarms.size,0);
  await api.runtime.onMessage.send({action:'desktopReconnect'},sender);
  assert.equal(peers.length,3);
  peers[2].onDisconnect.send();
  await tick();
});

test('Standalone Mac Firefox has no repeating native alarm',async()=>{
  const {api,peers,alarms}=fixture();
  api.runtime.getPlatformInfo=async()=>({os:'mac'});
  startFirefoxBridge(api);
  await tick();
  peers[0].onDisconnect.send();
  await tick();
  assert.equal(alarms.size,0);
});

test('Mac panel exit pauses clocks until a new local handshake succeeds',async()=>{
  const {api,peers,alarms,session}=fixture();
  api.runtime.getPlatformInfo=async()=>({os:'mac'});
  let pauses=0,starts=0;
  startFirefoxBridge(api,async()=>{pauses++},undefined,()=>{starts++});
  await tick();
  peers[0].onMessage.send({enabled:true,claude:true});
  await tick();
  peers[0].onMessage.send({enabled:false,claude:false,quit:true});
  await tick();
  peers[0].onDisconnect.send();
  await tick();
  assert.equal(pauses,1);
  assert.equal(session.desktopShield,'offline');
  assert.equal(alarms.size,1);
  api.alarms.onAlarm.send({name:'shifrus-native-retry'});
  await tick();
  peers[1].onDisconnect.send();
  await tick();
  assert.equal(starts,1);
  api.alarms.onAlarm.send({name:'shifrus-native-retry'});
  await tick();
  peers[2].onMessage.send({enabled:true,claude:true});
  await tick();
  assert.equal(starts,2);
  assert.equal(session.desktopShield,'on');
  peers[2].onDisconnect.send();
  await tick();
});
