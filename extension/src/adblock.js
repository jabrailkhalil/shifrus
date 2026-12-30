// The browser runs the bundled lists natively. Never fetch subscriptions,
// forward a hostname or record visited URLs. Pauses expire with this session.
import {matchesRule,readSessionRules} from './claude-filter.js';
import {sharedSuffix} from './site-scope.js';

// A new optional list must never enroll an existing profile, even on update.
const defaults=['easy','ru'];
const sources=[...defaults,'privacy','away'];
const key='adLists';
const pauseId=2_000_001;
const types=['script','image','ping','xmlhttprequest','sub_frame'];
const same=(a,b)=>a.length===b.length && a.every(s=>b.includes(s));
const selected=ids=>sources.filter(s=>ids.includes(s));
const isHost=s=>typeof s==='string' && s.length<=253 &&
  /^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]+$/.test(s);
const within=(host,parent)=>host===parent || host.endsWith('.'+parent);

function pauseRule(sites) {
  // Independent per-tab and desktop trackers have higher priority (4).
  return {id:pauseId,priority:3,action:{type:'allow'},condition:{
    domainType:'thirdParty',initiatorDomains:sites,resourceTypes:types
  }};
}

export function createAdBlock(api) {
  const dnr=api.declarativeNetRequest;
  const live=async()=>selected(await dnr.getEnabledRulesets());
  async function preferences() {
    const saved=(await api.storage.local.get(key))[key];
    if (typeof saved?.enabled==='boolean' && Array.isArray(saved.sources) &&
        saved.sources.length && same(selected(saved.sources),saved.sources)) return saved;
    return {enabled:false,sources:[...defaults]};
  }
  async function pauses() {
    const [rule]=await readSessionRules(dnr,[pauseId]);
    if (!rule) return [];
    const sites=rule.condition?.initiatorDomains;
    if (!Array.isArray(sites) || !sites.length || !sites.every(isHost) ||
        !matchesRule(rule,pauseRule(sites))) throw Error('unrecognized rule');
    return sites;
  }
  async function setPauses(sites) {
    await dnr.updateSessionRules({removeRuleIds:[pauseId],addRules:sites.length?[pauseRule(sites)]:[]});
    if (!same(await pauses(),sites)) throw Error('pause');
  }
  async function activate(wanted) {
    const current=await live();
    if (same(current,wanted)) return;
    await dnr.updateEnabledRulesets({
      enableRulesetIds:wanted.filter(s=>!current.includes(s)),
      disableRulesetIds:current.filter(s=>!wanted.includes(s))
    });
    if (!same(await live(),wanted)) throw Error('activation');
  }
  async function configure(enabled,list) {
    if (typeof enabled!=='boolean'|| !Array.isArray(list) || !list.length ||
        !same(selected(list),list)) throw Error('selection');
    const next={enabled,sources:selected(list)};
    // Persist an explicit opt-out first. If that write fails, remove the
    // previous opt-in so an extension update won't re-enable stale settings.
    if (!enabled) {
      try {
        await api.storage.local.set({[key]:next});
      } catch (error) {
        await api.storage.local.remove(key);
        throw error;
      } finally {
        await deactivate();
      }
      return;
    }
    const before=await live();
    if (!before.length && (await pauses()).length) await setPauses([]);
    try {
      await activate(next.sources);
      await api.storage.local.set({[key]:next});
    } catch (error) {
      await activate(before).catch(()=>{});
      throw error;
    }
  }
  async function deactivate() {
    try { await activate([]); }
    finally { if ((await pauses()).length) await setPauses([]); }
  }
  async function execute(msg,host) {
    const shared=isHost(host) && sharedSuffix(host);
    const valid=isHost(host) && !shared;
    if (msg.action==='adsRestore') {
      // Static sets default to disabled again after an extension update.
      const saved=await preferences();
      if (!saved.enabled) return deactivate();
      await activate(saved.sources);
      const current=await pauses();
      const safe=current.filter(s=>!sharedSuffix(s));
      if (safe.length!==current.length) await setPauses(safe);
      return;
    }
    if (msg.action==='adsSet') await configure(msg.enabled,msg.sources);
    const active=await live();
    const saved=await preferences();
    const expected=saved.enabled?saved.sources:[];
    let sites=await pauses();
    if (msg.action==='adsSite') {
      if (!valid || !active.length || typeof msg.pause!=='boolean') throw Error('site');
      if (msg.pause) {
        if (!sites.some(s=>within(host,s))) {
          if (sites.length>=256) throw Error('capacity');
          sites=[...sites.filter(s=>!within(s,host)),host].sort();
          await setPauses(sites);
        }
      } else {
        // A parent pause can cover several subdomains. Only lift the exact
        // exception displayed at the time of this user action.
        if (!sites.includes(msg.parent) || !within(host,msg.parent)) throw Error('stale site');
        sites=sites.filter(s=>s!==msg.parent);
        await setPauses(sites);
      }
    } else if (msg.action==='adsClear' && sites.length) {
      sites=[];
      await setPauses(sites);
    }
    return {enabled:active.length>0, sources:active.length?active:saved.sources,
      mismatch:!same(active,expected)||(!active.length&&!!sites.length), site:valid, shared,
      paused:valid ? sites.find(s=>within(host,s)) || '' : '', pauses:sites.length};
  }
  // Settings are global to this installation. Two popups can overlap.
  let pending=Promise.resolve();
  return (msg,checkHost=async()=>null)=>{
    const op=pending.then(async()=>execute(msg,await checkHost()));
    pending=op.catch(()=>{});
    return op;
  };
}
