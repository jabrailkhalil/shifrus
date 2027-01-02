const api = globalThis.browser?.runtime?.getBrowserInfo ? globalThis.browser : globalThis.chrome;
import {setFilter, checkFilter, filterOrigin, filterCommand} from './privacy.js';
import {setPageClock} from './clock.js';
import {origins, networkZone, checkedZone, clockAccess, clockGrants, hasClockGrants, readPageZone, matchesPageZone} from './region.js';
import {startFirefoxBridge,firefoxSettings} from './firefox-bridge.js';
import {createBrowserShield} from './browser-shield.js';
import {createVpnClock,supportsProfileClock} from './vpn-clock.js';
import {createAdBlock} from './adblock.js';

const adBlock=createAdBlock(api);
api.runtime.onInstalled.addListener(event=>{
  if (event?.reason==='update') return adBlock({action:'adsRestore'}).catch(()=>{});
});
// A browser may have stopped between persisting an opt-out and applying it.
api.runtime.onStartup.addListener(()=>adBlock({action:'adsRestore'}).catch(()=>{}));

const key = id => 'clock:' + id;
const get = async id => (await api.storage.session.get(key(id)))[key(id)];
const pending = new Map();
const alarm = 'network-clock';
// A first lookup has no clock: record yet. Track it separately so a close
// or revocation can interrupt the request without waiting for the tab queue.
const lookups = new Map();
// A browser grant can arrive after a newer clock choice. Keep only the
// current request for each tab until it either starts a lookup or expires.
const clockRequests = new Map();
let closing = false;
let withdrawing;
const profileShield=createBrowserShield(api,api.runtime.getBrowserInfo ? firefoxSettings(api) : null);
const restoreShield=()=>profileShield.restore().catch(()=>{});
api.runtime.onStartup.addListener(restoreShield);
api.runtime.onInstalled.addListener(restoreShield);
restoreShield();
const vpnClock=supportsProfileClock(api)?createVpnClock(api,(id,zone)=>enqueue(id,async()=>{
  const tab=await api.tabs.get(id);
  if(tab.incognito || !/^https?:\/\//.test(tab.url))return;
  const origin=new URL(tab.url).origin;
  // Explicit per-site choices always take precedence, including offline ones.
  if(await get(id))return;
  await write(id,{origin},zone?{zone,offset:0}:null);
})):null;
vpnClock?.start().catch(()=>{});
const hasBridge=api.runtime.getBrowserInfo || api.runtime.getManifest?.().optional_permissions?.includes('nativeMessaging');
const checkRoute = hasBridge ? startFirefoxBridge(api, closeTabSessions,profileShield,
  ()=>vpnClock?.start(true).catch(()=>{})) : null;

// Pause profile checks and end tab sessions on a deliberate desktop exit.
async function closeTabSessions() {
  closing = true;
  const pause=vpnClock?.set(false,true);
  clockRequests.clear();
  for (const {controller} of lookups.values()) controller.abort();
  try {
    await pause;
    await api.alarms.clear(alarm);
    const ids = new Set(pending.keys());
    for (const name of Object.keys(await api.storage.session.get(null))) {
      const match = /^(?:clock|filter):(\d+)$/.exec(name);
      if (match) ids.add(Number(match[1]));
    }
    await Promise.allSettled([...ids].map(id => enqueue(id, async () => {
      const state = await get(id);
      await checkFilter(id,null).catch(()=>{});
      if (!state) return;
      if (await currentOrigin(id).catch(()=>null) === state.origin) {
        await write(id,state,null).catch(()=>{});
      }
      await save(id,null);
    })));
    await api.alarms.clear(alarm);
  } finally {
    closing = false;
  }
}

// Keep writes in order even if the popup is closed while checking a provider.
function enqueue(id, task) {
  const operation = (pending.get(id) || Promise.resolve()).catch(() => {}).then(task);
  pending.set(id, operation);
  const finish = () => { if (pending.get(id) === operation) pending.delete(id); };
  operation.then(finish, finish);
  return operation;
}

async function currentOrigin(id, active = false) {
  const tab = await api.tabs.get(id);
  if (!tab.url || (active && !tab.active)) throw new Error('page');
  const url = new URL(tab.url);
  if (!['http:', 'https:'].includes(url.protocol)) throw new Error('page');
  return url.origin;
}

async function write(id, operation, settings) {
  const script = (func,...args) => api.scripting.executeScript({
    target: {tabId: id}, world:'MAIN', func, args:[operation.origin,...args],
    ...(api.runtime.getBrowserInfo ? {} : {injectImmediately:true})
  });
  // A positive return from MAIN is insufficient. Verify the calendar in the
  // extension process before showing a successful badge. Never store samples.
  try {
    const [applied] = await script(setPageClock, settings);
    if (applied?.result !== true) throw Error('page');
    if (!settings?.zone) return;
    const [read] = await script(readPageZone);
    if ((applied.documentId && read?.documentId !== applied.documentId) ||
        !matchesPageZone(read?.result,settings.zone)) throw Error('page');
  } catch {
    if (settings) await script(setPageClock,null).catch(()=>{});
    await save(id,null);
    throw Error(settings?.zone ? 'calendar' : 'page');
  }
}

async function save(id, state) {
  if (state) await api.storage.session.set({[key(id)]: state});
  else await api.storage.session.remove(key(id));
  const text = !state ? '' : state.offline ? '!' : state.mode === 'manual' ? '±' : 'TZ';
  await api.action.setBadgeText({tabId:id, text}).catch(() => {});
  if (state) await api.action.setBadgeBackgroundColor({tabId:id,
    color: state.offline ? '#B13E37' : '#2766B0'}).catch(() => {});
  await schedule();
}

function networkStates(store) {
  return Object.entries(store).filter(([k, v]) => k.startsWith('clock:') && v.mode === 'vpn');
}

async function schedule() {
  const active = networkStates(await api.storage.session.get(null));
  if (closing || withdrawing || !active.length) {
    await api.alarms.clear(alarm);
  } else if (!await api.alarms.get(alarm)) {
    await api.alarms.create(alarm, {periodInMinutes: 1});
  }
}

async function sync(id, origin, previous, lookup = networkZone, fromPopup = false, verify = previous?.verify === true, once = false) {
  if (withdrawing) throw Error('permission');
  const controller = new AbortController(), {signal} = controller;
  lookups.set(id,{controller,origin,verify});
  const requireAccess = async () => {
    const ok = await api.permissions.contains(clockAccess(!!api.runtime.getBrowserInfo,verify,once));
    if (ok && !closing && !signal.aborted) return;
    if (previous?.mode === 'vpn') {
      await write(id,previous,null).catch(()=>{});
      await save(id,null);
    }
    throw Error(ok?'offline':'permission');
  };
  try {
    await requireAccess();
    let zone = null, reason = 'offline', route = 'service';
    try {
      if (verify) {
        if (!checkRoute) throw Error('desktop');
        ({zone,route} = await checkedZone(signal,new URL(origin).hostname,checkRoute,lookup));
      } else zone = await lookup(signal);
    } catch (e) {
      if (['desktop','different','uncertain','changed'].includes(e.message)) reason=e.message;
    }
    if (await currentOrigin(id, fromPopup) !== origin) throw Error('page');
    await requireAccess();
    if (zone === null && (once || previous?.mode !== 'vpn')) throw Error(reason);
    // A one-time lookup becomes an ordinary local zone. No provider, route,
    // lookup timestamp or subscription is retained for reload or wake.
    const state = once ? {mode:'zone',origin,zone,offset:0}
      : {mode:'vpn', origin, zone, offset:0, offline:!zone, verify,
      route:zone ? route : '', reason:zone ? '' : reason};
    await write(id, state, zone ? {zone,offset:0} : null);
    if (signal.aborted) {
      await write(id,state,null).catch(()=>{});
      throw Error('offline');
    }
    // Only the session's last successful lookup time is retained. A sleeping
    // browser can delay alarms and resume on a different VPN exit.
    if (zone && !once) state.checkedAt = Date.now();
    await save(id, state);
    return state;
  } finally {
    lookups.delete(id);
  }
}

async function command(message) {
  if (closing) throw new Error('page');
  const {id, action, origin} = message;
  if (action === 'vpn' && clockRequests.get(id) !== message) throw Error('permission');
  if (await currentOrigin(id, true) !== origin) throw new Error('page');
  if (['privacy','filter','stats','pause','resume'].includes(action)) return filterCommand(message);
  const stored = await get(id);
  const previous = stored?.origin === origin ? stored : null;
  if (stored && !previous) await save(id, null);
  if (action === 'read') return previous;
  if (action === 'reset') {
    const zone=vpnClock?.zone();
    await write(id, {origin}, zone && !(await api.tabs.get(id)).incognito ? {zone,offset:0}:null);
    await save(id, null);
    return null;
  }
  if (action === 'manual') {
    if (!Number.isSafeInteger(message.when) || Math.abs(message.when) > 8640000000000000) throw new Error('invalid');
    const offset = message.when - Date.now();
    const state = {mode:'manual',origin,offset};
    await write(id,state,{offset});
    await save(id,state);
    return state;
  }
  if(action==='zone'){
    const zone=message.zone;
    if(typeof zone!=='string'||zone.length>64||!(zone==='UTC'||zone.includes('/')))throw new Error('invalid');
    try {new Intl.DateTimeFormat('en',{timeZone:zone});}catch{throw new Error('invalid')}
    const state={mode:'zone',origin,zone,offset:0};
    await write(id,state,{zone,offset:0});
    await save(id,state);
    return state;
  }
  if (action === 'vpn') {
    if (clockRequests.get(id) !== message) throw Error('permission');
    clockRequests.delete(id);
    if (message.repeat === true) return sync(id, origin, previous, networkZone, true, message.verify === true);
    // Switching from recurring to once must not leave the old alarm enabled
    // when the new lookup fails, and must never try a second provider.
    if (previous?.mode==='vpn') {
      await write(id,previous,null);
      await save(id,null);
    }
    const oneProvider=(signal,mask=3)=>networkZone(signal,mask&1 ? 1 : mask&2);
    return sync(id,origin,null,oneProvider,true,message.verify===true,true);
  }
  throw new Error('invalid');
}

api.runtime.onMessage.addListener((message, sender, respond) => {
  if (sender.id !== api.runtime.id || sender.url !== api.runtime.getURL('popup.html')) return;
  if (vpnClock && ['vpnStatus','vpnSet','vpnRefresh','vpnManual'].includes(message?.action)) {
    if(closing || withdrawing || (message.action==='vpnSet' && typeof message.enabled!=='boolean')){
      respond({error:'permission'});
      return true;
    }
    const result=message.action==='vpnStatus'?vpnClock.status():
      message.action==='vpnManual'?vpnClock.select(message.zone):
      message.action==='vpnRefresh'?vpnClock.refresh(true):vpnClock.set(message.enabled);
    result.then(state=>respond({state}),()=>respond({error:'permission'}));
    return true;
  }
  if (message?.action==='fingerprint') {
    profileShield.fingerprint(message.control,message.enabled)
      .then(state=>respond({state}),()=>respond({error:'shield'}));
    return true;
  }
  if (message?.action==='shieldStatus' || message?.action==='shieldSet') {
    const result=message.action==='shieldStatus' ? profileShield.status() : profileShield.set(message.enabled);
    result.then(state=>respond({state}),()=>respond({error:'shield'}));
    return true;
  }
  if (message?.action==='stopNetworkClock') {
    withdrawing ??= stopNetworkClock().finally(()=>{withdrawing=undefined;});
    withdrawing.then(()=>respond({stopped:true}),()=>respond({error:'permission'}));
    return true;
  }
  if (['adsRead','adsSet','adsSite','adsClear'].includes(message?.action)) {
    adBlock(message,async()=>{
      if (!Number.isInteger(message.id) || !message.origin) return null;
      const actual=await currentOrigin(message.id,true).catch(()=>null);
      return actual && actual===message.origin ? new URL(actual).hostname : null;
    }).then(state=>respond({state}),()=>respond({error:'ads'}));
    return true;
  }
  if (!Number.isInteger(message?.id)) return;
  if (message.action==='vpn' && withdrawing) {
    respond({error:'permission'});
    return true;
  }
  if (['reset','manual','zone','vpn'].includes(message.action)) {
    clockRequests.delete(message.id);
    lookups.get(message.id)?.controller.abort();
  }
  if (message.action === 'vpn') clockRequests.set(message.id,message);
  // Chromium closes the popup when it presents a host permission dialog.
  // Request directly in the click's message handler, before any async work.
  // The worker can finish after approval, even with no popup. command()
  // rechecks the active tab and its origin before contacting a provider.
  const allowed = message.action === 'vpn' && !api.runtime.getBrowserInfo
    ? api.permissions.request(clockAccess(false,false,message.repeat!==true)).catch(() => false)
    : Promise.resolve(true);
  allowed.then(ok => {
    if (!ok) throw new Error('permission');
    return enqueue(message.id, () => command(message));
  }).finally(() => {
    if (clockRequests.get(message.id) === message) clockRequests.delete(message.id);
  }).then(
    state => respond({state}),
    err => respond({error:['permission','offline','invalid','filter','desktop','uncertain','changed','different','calendar'].includes(err.message) ? err.message : 'page'})
  );
  return true;
});

// activeTab ends on cross-site navigation. Never follow a tab to another site.
api.tabs.onUpdated.addListener((id, change) => {
  const lookup = lookups.get(id);
  const request = clockRequests.get(id);
  if ((lookup || request) && change.url) {
    let origin;
    try { origin = new URL(change.url).origin; } catch {}
    if (request && origin !== request.origin) clockRequests.delete(id);
    if (lookup && origin !== lookup.origin) lookup.controller.abort();
  }
  if(change.status==='loading')vpnClock?.page(id).catch(()=>{});
  if (change.status !== 'complete') return;
  enqueue(id, async () => {
    const [state, filter] = await Promise.all([get(id), filterOrigin(id)]);
    if (!state && !filter) return;
    const origin = await currentOrigin(id).catch(() => null);
    if (filter && filter !== origin) await setFilter(id, filter, false);
    if (!state) return;
    if (origin !== state.origin) return save(id,null);
    if (state.mode==='vpn' && (state.verify || !state.offline)) {
      const age = Date.now() - state.checkedAt;
      if (state.verify || !(age >= 0 && age < 60000)) return sync(id,origin,state);
      // The removal event may still be queued after a permission change.
      if (!await api.permissions.contains(clockAccess(!!api.runtime.getBrowserInfo,state.verify))) {
        await write(id,state,null);
        return save(id,null);
      }
    }
    if (!state.offline) await write(id, state, {zone:state.zone || null, offset:state.offset});
  }).catch(() => save(id,null)).then(()=>vpnClock?.page(id)).catch(()=>{});
});
api.tabs.onRemoved.addListener(id => {
  clockRequests.delete(id);
  lookups.get(id)?.controller.abort();
  enqueue(id, async () => {
    await checkFilter(id,null);
    if (await get(id)) await save(id, null);
  }).catch(() => {});
});

// Cancel in-flight and queued work before awaiting the permissions API.
// Locally configured clocks, filters and the desktop connection are independent.
async function stopNetworkClock() {
  clockRequests.clear();
  for (const {controller} of lookups.values()) controller.abort();
  const reset = Promise.all([vpnClock?.stopChecks(),clearNetworkClocks({origins})]);
  const revoke = async()=>{
    const granted=await clockGrants(api);
    // Failure in one category must not prevent removing the other category.
    await Promise.allSettled(Object.entries(granted).filter(([,values])=>values.length)
      .map(async ([name,values])=>api.permissions.remove({[name]:values})));
    if (hasClockGrants(await clockGrants(api)) ||
        await api.permissions.contains({origins})) throw Error('permission');
  };
  const results=await Promise.allSettled([reset,revoke(),api.alarms.clear(alarm)]);
  if(results.some(result=>result.status==='rejected') ||
      networkStates(await api.storage.session.get(null)).length) throw Error('permission');
}

// The browser may also revoke access through its own settings.
async function clearNetworkClocks(removed) {
  if (!removed.origins?.length && !removed.data_collection?.length) return;
  const revoked = verify => removed.origins?.some(o=>origins.includes(o) || o==='<all_urls>') ||
    removed.data_collection?.some(p=>p==='locationInfo' || (p==='browsingActivity' && verify));
  const ids = new Set(pending.keys());
  for (const [id,request] of clockRequests) {
    if (revoked(request.verify)) clockRequests.delete(id);
  }
  for (const [id,job] of lookups) {
    if (revoked(job.verify)) {
      job.controller.abort();
      ids.add(id);
    }
  }
  for (const [name] of networkStates(await api.storage.session.get(null))) {
    ids.add(Number(name.split(':')[1]));
  }
  const cleaned=await Promise.allSettled([...ids].map(id => enqueue(id, async () => {
    const current = await get(id);
    if (current?.mode !== 'vpn' || (!revoked(current.verify) &&
        await api.permissions.contains(clockAccess(!!api.runtime.getBrowserInfo,current.verify)))) return;
    try {
      if (await currentOrigin(id).catch(()=>null)===current.origin) await write(id,current,null);
    } finally { await save(id,null); }
  })));
  if(cleaned.some(result=>result.status==='rejected'))throw Error('cleanup');
}
api.permissions.onRemoved.addListener(removed=>clearNetworkClocks(removed).catch(()=>{}));

api.alarms.onAlarm.addListener(async event => {
  if (closing || withdrawing || event.name !== alarm) return;
  const tabs = networkStates(await api.storage.session.get(null));
  if (!tabs.length) return schedule();
  // Only share an in-flight lookup for the same route and allowed sources.
  const batch = new Map();
  const lookup = (signal,mask=3,stamp='service') => {
    if (signal.aborted) throw Error('offline');
    const key = stamp + ':' + mask;
    let group = batch.get(key);
    if (!group || group.controller.signal.aborted) {
      const controller = new AbortController();
      group = {controller, users:new Set(), result:networkZone(controller.signal,mask)};
      batch.set(key,group);
    }
    // Closing one tab must not discard a refresh that another tab still needs.
    group.users.add(signal);
    signal.addEventListener('abort',()=>{
      group.users.delete(signal);
      if (!group.users.size) group.controller.abort();
    },{once:true});
    return group.result;
  };
  await Promise.all(tabs.map(([name]) => {
    const id = Number(name.split(':')[1]);
    return enqueue(id, async () => {
      const existing = await get(id);
      if (existing?.mode !== 'vpn') return;
      if (await currentOrigin(id) !== existing.origin) return save(id,null);
      if (!await api.permissions.contains(clockAccess(!!api.runtime.getBrowserInfo,existing.verify))) {
        await write(id,existing,null);
        return save(id,null);
      }
      await sync(id,existing.origin,existing,lookup);
    }).catch(() => save(id,null));
  }));
});
