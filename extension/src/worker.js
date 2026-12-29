const api = globalThis.browser?.runtime?.getBrowserInfo ? globalThis.browser : globalThis.chrome;
import {setFilter, checkFilter, filterOrigin, filterCommand} from './privacy.js';
import {setPageClock} from './clock.js';
import {origins, networkZone, checkedZone, clockAccess} from './region.js';
import {startFirefoxBridge} from './firefox-bridge.js';

const key = id => 'clock:' + id;
const get = async id => (await api.storage.session.get(key(id)))[key(id)];
const pending = new Map();
const alarm = 'network-clock';
let clockSession = new AbortController();
let closing = false;
const checkRoute = api.runtime.getBrowserInfo ? startFirefoxBridge(api, closeTabSessions) : null;

// Only touch this extension's own tab sessions in a paired Firefox. No tab
// enumeration and no navigation. Do not retry an IP lookup after desktop exit.
async function closeTabSessions() {
  closing = true;
  clockSession.abort();
  try {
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
    clockSession = new AbortController();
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
  const result = await api.scripting.executeScript({
    target: {tabId: id}, world: 'MAIN', func: setPageClock,
    args: [operation.origin, settings], ...(api.runtime.getBrowserInfo ? {} : {injectImmediately: true})
  });
  if (result[0]?.result !== true) throw new Error('page');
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
  if (closing || !active.length) {
    await api.alarms.clear(alarm);
  } else if (!await api.alarms.get(alarm)) {
    await api.alarms.create(alarm, {periodInMinutes: 1});
  }
}

async function sync(id, origin, previous, lookup = networkZone, fromPopup = false, verify = previous?.verify === true) {
  if (!await api.permissions.contains(clockAccess(!!checkRoute,verify))) throw new Error('permission');
  let zone = null, reason = 'offline', route = 'service';
  if (closing) throw new Error('offline');
  try {
    if (verify) {
      if (!checkRoute) throw Error('desktop');
      ({zone,route} = await checkedZone(clockSession.signal,new URL(origin).hostname,checkRoute,lookup));
    } else zone = await lookup(clockSession.signal);
  } catch (e) {
    if (['desktop','different','uncertain','changed'].includes(e.message)) reason=e.message;
  }
  if (closing) throw new Error('offline');
  if (await currentOrigin(id, fromPopup) !== origin) throw new Error('page');
  if (zone === null && previous?.mode !== 'vpn') throw new Error(reason);
  const state = {mode:'vpn', origin, zone, offset:0, offline:!zone, verify,
    route:zone ? route : '', reason:zone ? '' : reason};
  await write(id, state, zone ? {zone,offset:0} : null);
  await save(id, state);
  return state;
}

async function command(message) {
  if (closing) throw new Error('page');
  const {id, action, origin} = message;
  if (await currentOrigin(id, true) !== origin) throw new Error('page');
  if (['privacy','filter','stats','pause','resume'].includes(action)) return filterCommand(message);
  const stored = await get(id);
  const previous = stored?.origin === origin ? stored : null;
  if (stored && !previous) await save(id, null);
  if (action === 'read') return previous;
  if (action === 'reset') {
    await write(id, {origin}, null);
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
  if (action === 'vpn') return sync(id, origin, previous, networkZone, true, message.verify === true);
  throw new Error('invalid');
}

api.runtime.onMessage.addListener((message, sender, respond) => {
  if (sender.id !== api.runtime.id || sender.url !== api.runtime.getURL('popup.html') ||
      !Number.isInteger(message?.id)) return;
  // Chromium closes the popup when it presents a host permission dialog.
  // Request directly in the click's message handler, before any async work.
  // The worker can finish after approval, even with no popup. command()
  // rechecks the active tab and its origin before contacting a provider.
  const allowed = message.action === 'vpn' && !api.runtime.getBrowserInfo
    ? api.permissions.request({origins}).catch(() => false)
    : Promise.resolve(true);
  allowed.then(ok => {
    if (!ok) throw new Error('permission');
    return enqueue(message.id, () => command(message));
  }).then(
    state => respond({state}),
    err => respond({error:['permission','offline','invalid','filter','desktop','uncertain','changed','different'].includes(err.message) ? err.message : 'page'})
  );
  return true;
});

// activeTab ends on cross-site navigation. Never follow a tab to another site.
api.tabs.onUpdated.addListener((id, change) => {
  if (change.status !== 'complete') return;
  enqueue(id, async () => {
    const [state, filter] = await Promise.all([get(id), filterOrigin(id)]);
    if (!state && !filter) return;
    const origin = await currentOrigin(id).catch(() => null);
    if (filter && filter !== origin) await setFilter(id, filter, false);
    if (!state) return;
    if (origin !== state.origin) return save(id,null);
    if (state.verify && state.mode==='vpn') return sync(id,origin,state);
    if (!state.offline) await write(id, state, {zone:state.zone || null, offset:state.offset});
  }).catch(() => save(id,null));
});
api.tabs.onRemoved.addListener(id => {
  enqueue(id, async () => {
    await checkFilter(id,null);
    if (await get(id)) await save(id, null);
  }).catch(() => {});
});

// Revoking access to a provider also stops network time immediately.
api.permissions.onRemoved.addListener(async removed => {
  if (!removed.origins?.length && !removed.data_collection?.length) return;
  for (const [name] of networkStates(await api.storage.session.get(null))) {
    const id = Number(name.split(':')[1]);
    enqueue(id, async () => {
      const current = await get(id);
      if (current?.mode !== 'vpn' || await api.permissions.contains(clockAccess(!!checkRoute,current.verify))) return;
      await write(id, current, null).catch(() => {});
      await save(id, null);
    }).catch(() => {});
  }
});

api.alarms.onAlarm.addListener(async event => {
  if (closing || event.name !== alarm) return;
  const tabs = networkStates(await api.storage.session.get(null));
  if (!tabs.length) return schedule();
  // Only share an in-flight lookup for the same route and allowed sources.
  const batch = new Map();
  const lookup = (signal,mask=3,stamp='service') => {
    const key = stamp + ':' + mask;
    if (!batch.has(key)) batch.set(key,networkZone(signal,mask));
    return batch.get(key);
  };
  await Promise.all(tabs.map(([name]) => {
    const id = Number(name.split(':')[1]);
    return enqueue(id, async () => {
      const existing = await get(id);
      if (existing?.mode !== 'vpn') return;
      if (await currentOrigin(id) !== existing.origin) return save(id,null);
      if (!await api.permissions.contains(clockAccess(!!checkRoute,existing.verify))) {
        await write(id,existing,null);
        return save(id,null);
      }
      await sync(id,existing.origin,existing,lookup);
    }).catch(() => save(id,null));
  }));
});
