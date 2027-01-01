import {clockAccess,networkZone} from './region.js';

const preference='shifrusVpnClock', cache='vpnClockSample', alarm='profile-vpn-clock';
export function supportsProfileClock(api) {
  const manifest=api.runtime.getManifest?.();
  return !!(manifest?.host_permissions||manifest?.permissions)?.includes('<all_urls>');
}

// A profile shares one IP sample. Only a boolean survives browser restart.
// Never send tab URLs to the provider or the native host.
export function createVpnClock(api,apply,lookup=networkZone) {
  let enabled=false, sample=null, controller, queue=Promise.resolve(), epoch=0;
  const access=()=>api.permissions.contains(clockAccess(!!api.runtime.getBrowserInfo));
  const fresh=()=>sample && Date.now()>=sample.at && Date.now()-sample.at<60000;
  const zone=()=>enabled && fresh() ? sample.zone : null;
  const status=()=>({enabled,zone:zone(),at:sample?.at||0});
  function serial(task) {
    const next=queue.then(task);
    queue=next.catch(()=>{});
    return next;
  }
  async function updateAll(value) {
    const tabs=await api.tabs.query({discarded:false});
    await Promise.allSettled(tabs.filter(tab=>!tab.incognito && /^https?:\/\//.test(tab.url))
      .map(tab=>apply(tab.id,value)));
  }
  async function stop(pause=false) {
    const reset=!!sample?.zone;
    enabled=false;
    sample=null;
    if(!pause) await api.storage.local.remove(preference);
    await api.alarms.clear(alarm);
    if(reset) await updateAll(null);
    await api.storage.session.set({[cache]:pause?{paused:true}:null});
    return status();
  }
  async function check(token,force) {
    if(token!==epoch || !enabled)return status();
    if(!await access())return stop();
    if(!force && fresh()){
      if(!await api.alarms.get(alarm))await api.alarms.create(alarm,{delayInMinutes:1});
      return status();
    }
    // Re-arm after each check, so a slow provider or a delayed wake cannot
    // make a periodic alarm skip the following refresh.
    await api.alarms.create(alarm,{delayInMinutes:1});
    if(token!==epoch)return status();
    controller=new AbortController();
    const {signal}=controller;
    const value=await lookup(signal).catch(()=>null);
    if(signal.aborted || token!==epoch)return status();
    if(!await access())return stop();
    if(token!==epoch)return status();
    const previous=sample?.zone;
    sample={zone:value,at:Date.now()};
    if(value!==previous && (value || previous))await updateAll(value);
    await api.alarms.create(alarm,{delayInMinutes:1});
    await api.storage.session.set({[cache]:sample});
    return status();
  }
  function set(on,pause=false) {
    const token=++epoch;
    controller?.abort();
    return serial(async()=>{
      if(!on)return stop(pause);
      if(!await access())throw Error('permission');
      if(token!==epoch)return status();
      await api.storage.local.set({[preference]:true});
      enabled=true;
      return check(token,true);
    });
  }
  const refresh=(force=false)=>{
    const token=epoch;
    return serial(()=>check(token,force));
  };
  function start(resume=false) {
    const token=epoch;
    return serial(async()=>{
      if(token!==epoch || enabled || !(await api.storage.local.get(preference))[preference])return status();
      sample=(await api.storage.session.get(cache))[cache];
      if(sample?.paused && !resume)return status();
      enabled=true;
      return check(token,false);
    });
  }
  api.alarms.onAlarm.addListener(event=>{
    if(event.name===alarm)return refresh().catch(()=>{});
  });
  api.permissions.onRemoved.addListener(change=>{
    if(change.origins?.length || change.data_collection?.includes('locationInfo')){
      if(change.origins?.includes('<all_urls>')||change.data_collection?.includes('locationInfo'))return set(false).catch(()=>{});
      refresh().catch(()=>{});
    }
  });
  return {start,set,refresh,zone,status:()=>serial(status),
    page:async id=>{
      await queue;
      if(!enabled)return;
      if(!fresh())await refresh();
      if(zone())await apply(id,zone());
    }};
}
