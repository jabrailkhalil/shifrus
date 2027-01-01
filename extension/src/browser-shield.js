import {domains} from './domains.js';
import {matchesRule,readSessionRules} from './claude-filter.js';
import {fingerprintHosts,firefoxResistance,scriptFilter} from './fingerprint.js';

const preference='shifrusBrowserShield';
// Separate from manual filters and uBlock. A single rule makes enabling or
// removing the two network lists atomic. No page data is needed.
export const shieldRuleID=1_000_003;
const rule={
  id:shieldRuleID,priority:4,action:{type:'block'},
  condition:{
    domainType:'thirdParty',
    requestDomains:[...new Set([...domains,...fingerprintHosts])],
    resourceTypes:['script','xmlhttprequest','image','ping'],
    excludedRequestDomains:['accounts.google.com','apis.google.com','gstatic.com',
      'login.microsoftonline.com','appleid.apple.com','challenges.cloudflare.com',
      'hcaptcha.com','stripe.com','claude.ai','claude.com','claudeusercontent.com',
      'api.anthropic.com','auth.anthropic.com','console.anthropic.com']
  }
};

// Browser and desktop can request the same protection independently. Only the
// user's browser switch persists. A dropped native connection releases its vote.
export function createBrowserShield(api,settings) {
  const dnr=api.declarativeNetRequest;
  let desktop=false, queue=Promise.resolve();
  function serial(task) {
    const next=queue.then(task);
    queue=next.catch(()=>{});
    return next;
  }
  const saved=async()=> (await api.storage.local.get(preference))[preference]===true;
  async function installed() {
    const [entry]=await readSessionRules(dnr,[shieldRuleID]);
    if (entry && !matchesRule(entry,rule)) throw Error('shield-conflict');
    return !!entry;
  }
  async function network(on,verifyOnly) {
    if (await installed()===on) return true;
    if (verifyOnly) return false;
    await dnr.updateSessionRules(on ? {removeRuleIds:[],addRules:[rule]} :
      {removeRuleIds:[shieldRuleID],addRules:[]});
    return await installed()===on;
  }
  async function release() {
    const [net,restored]=await Promise.all([
      network(false,false).catch(()=>false),
      settings ? settings.release().catch(()=>false) : true
    ]);
    return net && restored;
  }
  const clickFix=api.runtime.getManifest?.().content_scripts?.some(s=>s.js?.some(path=>path==='clickfix.js'||path.endsWith('/clickfix.js')));
  async function clickFixState(on){
    if(!clickFix)return;
    if(!!(await api.storage.local.get('shifrusClickFix')).shifrusClickFix===on)return;
    if(on)await api.storage.local.set({shifrusClickFix:true});
    else await api.storage.local.remove('shifrusClickFix');
  }
  async function apply(on,verifyOnly=false) {
    const result=await applyShield(on,verifyOnly);
    await clickFixState(on && (result==='on'||verifyOnly));
    return result;
  }
  async function applyShield(on,verifyOnly=false) {
    if (!on) return await release() ? 'off' : 'restore';
    try {
      if (await network(true,verifyOnly) && (!settings || await settings.enable(verifyOnly))) return 'on';
    } catch {}
    // Keep verified parts on a failed heartbeat. A fresh activation instead
    // rolls back its partial changes, including the Firefox preference layer.
    return verifyOnly || await release() ? 'blocked' : 'restore';
  }
  async function status() {
    const local=await saved();
    const active=await installed();
    const wanted=local||desktop;
    const ok=active===wanted && (!settings || (wanted ? await settings.enable(true) : await settings.released()));
    return {local,desktop,active,ok};
  }
  return {
    status:()=>serial(status),
    fingerprint:(control,desired)=>serial(async()=>{
      if (desired!==undefined && typeof desired!=='boolean') throw Error('invalid');
      const covered=desktop||await saved();
      if (control==='scripts') {
        if (covered && await installed()) return {active:true,locked:true,covered:true};
        return scriptFilter(dnr,desired);
      }
      if (control!=='native') throw Error('invalid');
      const state=await firefoxResistance(api.privacy.websites.resistFingerprinting,covered ? undefined : desired);
      return covered ? {...state,locked:true,covered:true} : state;
    }),
    restore:()=>serial(async()=>{
      if (await saved()) return apply(true);
      if (!desktop && (await installed() || settings && !await settings.released())) return apply(false);
      if(!desktop)await clickFixState(false);
    }),
    desktop:(enabled,verifyOnly=false)=>serial(async()=>{
      desktop=enabled;
      const local=await saved();
      if (!enabled && local) return 'off';
      return apply(enabled,verifyOnly);
    }),
    set:enabled=>serial(async()=>{
      if (typeof enabled!=='boolean') throw Error('invalid');
      if (enabled) await api.storage.local.set({[preference]:true});
      else await api.storage.local.remove(preference);
      if (!desktop) await apply(enabled);
      else if (enabled) await apply(true,true);
      return status();
    })
  };
}
