const api = globalThis.browser?.runtime?.getBrowserInfo ? globalThis.browser : globalThis.chrome;
import {domains} from './domains.js';
import {targets} from './site-index.js';
import {claudeRuleID} from './claude-filter.js';

const dnr = api.declarativeNetRequest;
const key = id => 'filter:' + id;
const get = async id => (await api.storage.session.get(key(id)))[key(id)];
export const filterOrigin = async id => (await get(id))?.origin;
const types = ['script','image','ping','xmlhttprequest'];

// The rule IDs are global to this extension, while tabs can be updated in
// parallel. Allocate and replace a tab's rules in one serialized transaction.
let updating = Promise.resolve();
async function replace(id, origin, external, aliases, paused) {
  const host = new URL(origin).hostname;
  if (id < 1 || ((external || aliases) && host.includes(':'))) throw Error('filter');
  const extra = aliases ? await targets(host) : [];
  if (aliases && !extra.length) throw Error('filter');
  const existing = await dnr.getSessionRules();
  const old = existing.filter(r => r.id !== claudeRuleID && r.condition.tabIds?.includes(id));
  const used = new Set(existing.map(r => r.id));
  const rules = [];
  let next = 1;
  function block(domainType, requestDomains) {
    while (next === claudeRuleID || used.has(next)) next++;
    rules.push({id:next++, priority:1, action:{type:'block'}, condition:{
      tabIds:[id], initiatorDomains:[host], domainType, requestDomains, resourceTypes:types
    }});
  }
  if (external) block('thirdParty', domains);
  if (aliases) block('firstParty', extra);
  // Pausing ends the counting interval. Keep only the site and switches
  // needed to resume, and start a fresh interval when rules are reinstalled.
  const ids = rules.map(r=>r.id);
  const state = paused ? {origin,paused} : {origin,external,aliases,paused,ids,since:Date.now()};
  await dnr.updateSessionRules({removeRuleIds:old.map(r=>r.id),addRules:rules});
  try {
    if (rules.length || paused) await api.storage.session.set({[key(id)]:state});
    else await api.storage.session.remove(key(id));
  } catch (error) {
    // The switches must never show a change that could not be saved.
    await dnr.updateSessionRules({removeRuleIds:ids,addRules:old});
    throw error;
  }
  return rules.length || paused ? state : null;
}

export function setFilter(id, origin, external, aliases = false, paused = null) {
  const result = updating.then(()=>replace(id,origin,external,aliases,paused));
  updating = result.catch(()=>{});
  return result;
}

export async function checkFilter(id, origin) {
  const previous = await get(id);
  if (!previous) return null;
  if (previous.origin !== origin) return setFilter(id,previous.origin,false);
  return previous;
}

async function matches(id, state) {
  if (!state || state.paused) return null;
  try {
    const {rulesMatchedInfo} = await dnr.getMatchedRules({tabId:id,minTimeStamp:state.since});
    return rulesMatchedInfo.filter(entry => state.ids.includes(entry.rule.ruleId)).length;
  } catch {
    // No extra permission for browsing history. Some browser versions
    // or a rate limit may prevent the activeTab query.
    return null;
  }
}

export async function filterCommand({id, origin, action, external, aliases}) {
  let state = await checkFilter(id, origin);
  if (action === 'pause' && state && !state.paused) {
    state = await setFilter(id,origin,false,false,{external:state.external,aliases:state.aliases});
  } else if (action === 'resume' && state?.paused) {
    state = await setFilter(id,origin,state.paused.external,state.paused.aliases);
  } else if (action === 'filter' && !state?.paused) {
    if (typeof external !== 'boolean' || typeof aliases !== 'boolean') throw Error('invalid');
    if (external !== Boolean(state?.external) || aliases !== Boolean(state?.aliases)) {
      state = await setFilter(id,origin,external,aliases);
    }
  }
  const enabled = {paused:Boolean(state?.paused),external:Boolean(state?.external), aliases:Boolean(state?.aliases)};
  if (action === 'privacy') return enabled;
  const host = new URL(origin).hostname;
  const list = await targets(host).catch(()=>null);
  return {...enabled, known:list?.length ?? null, blocked:await matches(id,state)};
}
