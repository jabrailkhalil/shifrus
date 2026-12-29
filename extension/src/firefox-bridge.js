// Firefox only. No tab, address, cookie or browsing event is sent to the host.
const host = 'dev.clickn.shifrus';
const retry = 'shifrus-native-retry';
const statusKey = 'desktopShield';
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
  async function release() {
    const marked = (await api.storage.local.get(layersKey))[layersKey] || {};
    const remaining = {};
    for (const key of keys) {
      const setting = websites?.[key];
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
  return {enable, release};
}

export function startFirefoxBridge(api) {
  const settings = firefoxSettings(api);
  let port, timeout, state = 'connecting', requested;
  let queue = Promise.resolve();
  function serial(task) {
    queue = queue.then(task).catch(() => publish('blocked'));
    return queue;
  }
  async function publish(next) {
    state = next;
    await api.storage.session.set({[statusKey]: next}).catch(()=>{});
  }
  async function release() {
    try { return await settings.release(); } catch { return false; }
  }
  function lost(peer) {
    if (port !== peer) return;
    port = null;
    clearTimeout(timeout);
    requested = undefined;
    try { peer?.disconnect(); } catch {}
    serial(async () => {
      await publish(await release() ? 'offline' : 'restore');
      await api.alarms.create(retry, {delayInMinutes: 5});
    });
  }
  function watch(peer, delay) {
    clearTimeout(timeout);
    timeout = setTimeout(()=>lost(peer), delay);
  }
  function message(peer, data) {
    if (port !== peer) return;
    if (typeof data?.enabled !== 'boolean' || Object.keys(data).length !== 1) {
      lost(peer);
      return;
    }
    watch(peer,55000);
    serial(async () => {
      if (port !== peer) return;
      const verifyOnly = requested === true;
      requested = data.enabled;
      let next;
      if (data.enabled) {
        let ok = false;
        try { ok = await settings.enable(verifyOnly); } catch {}
        next = ok ? 'on' : (await release() ? 'blocked' : 'restore');
      } else {
        next = await release() ? 'off' : 'restore';
      }
      if (peer !== port) return;
      if (state !== next) await publish(next);
      try { peer.postMessage({state:next === 'restore' ? 'blocked' : next}); }
      catch { lost(peer); }
    });
  }
  async function connect(force) {
    if (port) return;
    if (!force && await api.alarms.get(retry)) {
      if (!await release()) await publish('restore');
      else await publish('offline');
      return;
    }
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
    if (event.name === retry) serial(()=>connect(true));
  });
  api.runtime.onStartup.addListener(()=>serial(()=>connect(false)));
  api.runtime.onInstalled.addListener(()=>serial(()=>connect(false)));
  api.runtime.onMessage.addListener((request,sender) => {
    if (sender.id !== api.runtime.id || sender.url !== api.runtime.getURL('popup.html') ||
        !['desktopStatus','desktopReconnect'].includes(request?.action)) return;
    return serial(async () => {
      if (request.action !== 'desktopReconnect') return;
      if (port) {
        // Retry using a fresh message from the host, never a popup-provided
        // or cached value that may have changed in the meantime.
        if (state !== 'blocked' && state !== 'restore') return;
        const old = port;
        port = null;
        clearTimeout(timeout);
        try { old.disconnect(); } catch {}
      }
      await connect(true);
    }).then(()=>({desktop:state}));
  });
  serial(()=>connect(false));
}
