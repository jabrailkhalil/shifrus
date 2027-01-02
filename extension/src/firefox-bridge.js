// Native Messaging. Shield messages never describe browsing. A separate clock
// check is limited to the bare domain of a tab explicitly selected for it.
import {claudeFilter} from './claude-filter.js';
import {createBrowserShield} from './browser-shield.js';

const host = 'dev.clickn.shifrus';
const retry = 'shifrus-native-retry';
const statusKey = 'desktopShield';
const quitKey = 'desktopQuit';
const layersKey = 'desktopShieldLayers';
const target = 'reject_trackers_and_partition_foreign';
const cookieOK = value => [target, 'reject_third_party', 'reject_all'].includes(value?.behavior);
const trackingOK = value => value === 'always';
const mine = 'controlled_by_this_extension';

// Firefox remembers the original preference behind each extension's layer.
// clear() removes our layer, including when a newer add-on now has precedence.
// Only the setting names are recorded, never a copy of the user's preferences.
export function firefoxSettings(api) {
  const websites = api.privacy?.websites;
  const keys = ['cookieConfig', 'trackingProtectionMode'];
  const legacy = 'resistFingerprinting';
  async function release() {
    const marked = (await api.storage.local.get(layersKey))[layersKey] || {};
    const remaining = {};
    for (const key of [...keys,legacy]) {
      const setting = websites?.[key];
      // The standalone fingerprint control also belongs to this add-on.
      // Only clear resistance if this shield actually changed it.
      if (key===legacy && !marked[key]) continue;
      if (!setting && !marked[key]) continue;
      try {
        const {levelOfControl} = await setting.get({});
        if (!marked[key] && levelOfControl !== mine) continue;
        await setting.clear({});
        if ((await setting.get({})).levelOfControl === mine) remaining[key] = true;
      } catch { remaining[key] = true; }
    }
    if (Object.keys(remaining).length) {
      await api.storage.local.set({[layersKey]: remaining});
      return false;
    }
    if (Object.keys(marked).length) await api.storage.local.remove(layersKey);
    return true;
  }
  async function enable(verifyOnly) {
    const marked = (await api.storage.local.get(layersKey))[layersKey] || {};
    // Retire only the automatic resistance layer recorded by older shields.
    // The separate, user-selected strict mode has no such marker.
    if (marked[legacy]) {
      const setting = websites?.[legacy];
      if (!setting) return false;
      await setting.clear({});
      if ((await setting.get({})).levelOfControl === mine) return false;
      delete marked[legacy];
      await api.storage.local.set({[layersKey]:marked});
    }
    for (const key of keys) {
      const setting = websites?.[key];
      const cookies = key === 'cookieConfig';
      if (!setting && !cookies) continue;
      if (!setting) return false;
      const satisfied = cookies ? cookieOK : trackingOK;
      const {levelOfControl, value} = await setting.get({});
      if (satisfied(value)) continue;
      // Do not repeatedly override later user edits. Treat unknown or
      // incomparable modes (e.g. allow_visited) as a conflict, not a downgrade.
      if (verifyOnly || levelOfControl !== 'controllable_by_this_extension') return false;
      if (cookies ? !['allow_all','reject_trackers'].includes(value?.behavior)
                  : !['never','private_browsing','private_browsing_only'].includes(value)) return false;
      if (cookies && websites.firstPartyIsolate && (await websites.firstPartyIsolate.get({})).value) return false;
      const desired = cookies ? {behavior:target} : 'always';
      if (cookies && value.nonPersistentCookies === true) desired.nonPersistentCookies = true;
      marked[key] = true;
      await api.storage.local.set({[layersKey]: marked});
      if (!await setting.set({value:desired})) return false;
      const after = await setting.get({});
      if (!satisfied(after.value) || (cookies && Boolean(value.nonPersistentCookies) !==
          Boolean(after.value?.nonPersistentCookies))) return false;
    }
    return true;
  }
  const released=async()=>!Object.keys((await api.storage.local.get(layersKey))[layersKey]||{}).length;
  return {enable, release, released};
}

export function startFirefoxBridge(api, onQuit = async () => {}, shield=createBrowserShield(api,firefoxSettings(api)),onConnect=()=>{}) {
  const setClaude = claudeFilter(api);
  const optional=api.runtime.getManifest?.().optional_permissions?.includes('nativeMessaging');
  let port, timeout, state = 'connecting', claude = 'off', requested, quitting = false;
  let paired = false, queue = Promise.resolve(), mac=false;
  const macPairKey='shifrusMacPaired';
  const checks = new Map();
  function cancelChecks() {
    for (const finish of checks.values()) finish(null);
  }
  function checkRoute(hostname) {
    if (!port || quitting || requested === undefined || checks.size >= 32 ||
        typeof hostname !== 'string' || hostname.length > 253 ||
        !/^[a-z0-9-]+(?:\.[a-z0-9-]+)+$/.test(hostname) || /^\d+(?:\.\d+)+$/.test(hostname)) return Promise.resolve(null);
    const id = crypto.randomUUID().replaceAll('-','').slice(0,16);
    return new Promise(resolve => {
      const finish = result => {
        checks.delete(id);
        clearTimeout(timer);
        resolve(result);
      };
      const timer = setTimeout(()=>finish(null),4000);
      checks.set(id,finish);
      try { port.postMessage({clock:id+':'+hostname}); } catch { finish(null); }
    });
  }
  function serial(task) {
    queue = queue.then(task).catch(() => publish('blocked'));
    return queue;
  }
  async function publish(next, nextClaude = 'off') {
    state = next;
    claude = nextClaude;
    await api.storage.session.set({[statusKey]: next, desktopClaude: claude}).catch(()=>{});
  }
  async function offline() {
    const [reset, rule] = await Promise.all([shield.desktop(false).catch(()=>'restore'), setClaude(false)]);
    await publish(reset==='off' ? 'offline' : 'restore', rule);
  }
  async function recover() {
    await offline();
    // A standalone add-on does not need a five-minute polling loop.
    const restoring = state === 'restore' || claude === 'restore';
    if (((quitting && !mac) || !paired) && !restoring) return api.alarms.clear(retry);
    await api.alarms.create(retry, {delayInMinutes: restoring || mac ? 1 : 5});
  }
  function lost(peer) {
    if (port !== peer) return;
    port = null;
    cancelChecks();
    clearTimeout(timeout);
    requested = undefined;
    try { peer?.disconnect(); } catch {}
    serial(recover);
  }
  function watch(peer, delay) {
    clearTimeout(timeout);
    timeout = setTimeout(()=>lost(peer), delay);
  }
  function message(peer, data) {
    if (port !== peer || quitting) return;
    if (typeof data?.clock === 'string') {
      // Replies do not renew the protection watchdog.
      const valid = Object.keys(data).length === 4 && Number.isInteger(data.mask) &&
        data.mask >= 0 && data.mask <= 3 && typeof data.stamp === 'string' &&
        /^[a-f0-9]{1,16}$/.test(data.stamp) &&
        ['match','service','unknown','different','blocked'].includes(data.status);
      checks.get(data.clock)?.(valid ? data : null);
      return;
    }
    // Older desktop hosts only understand the Firefox-wide switch and ACK.
    const hasClaude = data && Object.hasOwn(data,'claude');
    const quit = data && Object.hasOwn(data,'quit') && data.quit === true &&
      data.enabled === false && data.claude === false && hasClaude;
    const removed=mac && data?.removed===true && Object.hasOwn(data,'removed') &&
      data.enabled===false && data.claude===false && hasClaude && !quit;
    if (typeof data?.enabled !== 'boolean' || !Object.hasOwn(data,'enabled') ||
        (hasClaude && typeof data.claude !== 'boolean') || Object.keys(data).length !== (quit || removed ? 3 : hasClaude ? 2 : 1)) {
      lost(peer);
      return;
    }
    const remember=mac && (!paired || removed);
    paired = !removed;
    quitting = quit;
    if (quit) cancelChecks();
    watch(peer,55000);
    serial(async () => {
      if(remember)await api.storage.local.set({[macPairKey]:!removed}).catch(()=>{});
      if (quit) {
        // A deliberate exit also ends the add-on's tab sessions. A dropped
        // connection or an ordinary shield-off must not clear those choices.
        await api.storage.session.set({[quitKey]:true}).catch(()=>{});
        await onQuit().catch(()=>{});
      }
      if (port !== peer) return;
      if(!quit && !removed && requested===undefined)onConnect();
      const verifyOnly = requested === true;
      requested = data.enabled;
      const rule = setClaude(hasClaude && data.claude);
      const next=await shield.desktop(data.enabled,verifyOnly).catch(()=>data.enabled?'blocked':'restore');
      const nextClaude = await rule;
      if (peer !== port) return;
      // The final ACK still says "off". Show Connect even if the native
      // process takes time to close its port after that ACK.
      const visible = (quit || removed) && next === 'off' ? 'offline' : next;
      if (state !== visible || claude !== nextClaude) await publish(visible,nextClaude);
      const ack = {state:next === 'restore' ? 'blocked' : next};
      if (hasClaude) ack.claude = nextClaude === 'restore' ? 'blocked' : nextClaude;
      try { peer.postMessage(ack); }
      catch { lost(peer); }
    });
  }
  async function connect(trigger = 'startup') {
    if (port) return;
    if (optional && !await api.permissions.contains({permissions:['nativeMessaging']})) {
      paired=false;
      return recover();
    }
    // Chromium grants this capability only when the user clicks Connect.
    // A previously paired Mac profile can start before the desktop app.
    // Never keep waking a standalone Firefox host or one the user removed.
    mac=(await api.runtime.getPlatformInfo?.().catch(()=>null))?.os==='mac';
    if(mac){
      const saved=(await api.storage.local.get(macPairKey))[macPairKey];
      if(saved===false && trigger!=='manual'){
        paired=false;
        return recover();
      }
      paired=saved===true;
    }else if(optional)paired=true;
    // On macOS a closed window ends the process. A paired profile may retry
    // only the local channel. VPN lookups resume on a fresh mode frame.
    if (!(mac && paired) && trigger !== 'manual' && (quitting || (await api.storage.session.get(quitKey))[quitKey])) {
      // A failed rollback still needs its alarm after Quit. Retry the local
      // settings only, including after a background worker restart.
      quitting = true;
      return recover();
    }
    if (trigger === 'startup' && await api.alarms.get(retry)) {
      await offline();
      return;
    }
    quitting = false;
    await api.storage.session.remove(quitKey);
    await api.alarms.clear(retry);
    await publish('connecting');
    try {
      const peer = api.runtime.connectNative(host);
      port = peer;
      requested = undefined;
      peer.onDisconnect.addListener(()=>lost(peer));
      peer.onMessage.addListener(data=>message(peer,data));
      watch(peer,10000);
    } catch { lost(port); }
  }
  api.alarms.onAlarm.addListener(event => {
    if (event.name === retry) serial(()=>connect('retry'));
  });
  api.runtime.onStartup.addListener(()=>serial(()=>connect()));
  api.runtime.onInstalled.addListener(()=>serial(()=>connect()));
  // The permission prompt may close the popup before its promise resolves.
  if(optional) api.permissions.onAdded?.addListener(change=>{
    if(change.permissions?.includes('nativeMessaging'))serial(()=>connect('manual'));
  });
  if(optional) api.permissions.onRemoved.addListener(change=>{
    if(!change.permissions?.includes('nativeMessaging'))return;
    paired=false;
    lost(port);
  });
  api.runtime.onMessage.addListener((request,sender,respond) => {
    if (sender.id !== api.runtime.id || sender.url !== api.runtime.getURL('popup.html') ||
        !['desktopStatus','desktopReconnect'].includes(request?.action)) return;
    const result=serial(async () => {
      // Reading the popup must not wake a stopped host or skip retry delays.
      if (request.action !== 'desktopReconnect') return;
      if (port) {
        // Retry using a fresh message from the host, never a popup-provided
        // or cached value that may have changed in the meantime.
        if (!quitting && ![state,claude].some(value=>value === 'blocked' || value === 'restore')) return;
        const old = port;
        port = null;
        cancelChecks();
        clearTimeout(timeout);
        try { old.disconnect(); } catch {}
      }
      await connect('manual');
    }).then(()=>({desktop:state, claude}));
    if(!optional)return result;
    result.then(respond,()=>respond({desktop:'offline'}));
    return true;
  });
  serial(()=>connect());
  return checkRoute;
}
