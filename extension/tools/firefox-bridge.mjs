import assert from 'node:assert/strict';
import test from 'node:test';
import {readFileSync} from 'node:fs';
import {setImmediate as tick} from 'node:timers/promises';
import {firefoxSettings, startFirefoxBridge} from '../src/firefox-bridge.js';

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
  const cookies = setting({behavior,nonPersistentCookies:true},control);
  const tracking = setting('private_browsing');
  const storage = data => ({
    async get() { return structuredClone(data); },
    async set(values) { Object.assign(data, structuredClone(values)); },
    async remove(key) { delete data[key]; }
  });
  const api = {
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
  return {api,cookies,tracking,peers,local,session,alarms};
}

test('Firefox adds only the desktop and privacy permissions, never cookies or host access',()=>{
  const read = path => JSON.parse(readFileSync(new URL('../'+path+'/manifest.json',import.meta.url)));
  const firefox = read('firefox'), chromium = read('src');
  assert.equal(firefox.version,'1.4.3');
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
