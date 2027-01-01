const api = globalThis.browser?.runtime?.getBrowserInfo ? globalThis.browser : globalThis.chrome;
import {targets} from './site-index.js';
import {claudeRuleID, externalDomains, matchesRule, readSessionRules} from './claude-filter.js';

const dnr = api.declarativeNetRequest;
const key = id => 'filter:' + id;
const get = async id => (await api.storage.session.get(key(id)))[key(id)];
export const filterOrigin = async id => (await get(id))?.origin;
const types = ['script','image','ping','xmlhttprequest'];

function tabRule(tab, host, id, domainType, requestDomains) {
  return {id, priority:4, action:{type:'block'}, condition:{
    tabIds:[tab], initiatorDomains:[host], domainType, requestDomains, resourceTypes:types
  }};
}

// Stored switches describe the user's selection. Only a matching live rule
// confirms protection. The IDs are saved in external, then alias order.
async function verified(id, state, aliasesFor = targets) {
  if (!state) return null;
  if (state.paused) return {origin:state.origin,paused:state.paused};
  const result = {...state,external:false,aliases:false,ids:[],unverified:true};
  const ids = state.ids;
  const count = Number(state.external) + Number(state.aliases);
  if (typeof state.external !== 'boolean' || typeof state.aliases !== 'boolean' ||
      !count || !Array.isArray(ids) || ids.length !== count || new Set(ids).size !== count ||
      ids.some(n=>!Number.isInteger(n) || n < 1 || n === claudeRuleID)) return result;
  try {
    const host = new URL(state.origin).hostname;
    const actual = await readSessionRules(dnr,ids);
    let index = 0;
    for (const layer of ['external','aliases']) {
      if (!state[layer]) continue;
      const ruleID = ids[index++];
      const live = actual.find(r=>r.id === ruleID);
      if (!live) continue;
      const external = layer === 'external';
      const list = external ? externalDomains(host) : await aliasesFor(host);
      if (list.length && matchesRule(live,tabRule(id,host,ruleID,external?'thirdParty':'firstParty',list))) {
        result[layer] = true;
        result.ids.push(ruleID);
      }
    }
    if (result.ids.length === count) return state;
  } catch {
    // Missing evidence is different from a mismatched rule. Never change
    // a user's rules in response to a read or a failed local list lookup.
    result.readError = true;
  }
  return result;
}

// An obsolete ID can be reused by a different tab after a rule disappears.
// Only touch this extension's block rules scoped to this one tab and site.
function belongsToTab(rule, id, host) {
  const c = rule.condition;
  return rule.id !== claudeRuleID && rule.action?.type === 'block' &&
    c?.tabIds?.length === 1 && c.tabIds[0] === id &&
    c.initiatorDomains?.length === 1 && c.initiatorDomains[0] === host &&
    (c.domainType === 'thirdParty' || c.domainType === 'firstParty');
}

// The rule IDs are global to this extension, while tabs can be updated in
// parallel. Allocate and replace a tab's rules in one serialized transaction.
let updating = Promise.resolve();
async function replace(id, origin, external, aliases, paused) {
  const host = new URL(origin).hostname;
  if (id < 1 || ((external || aliases) && host.includes(':'))) throw Error('filter');
  const extra = aliases ? await targets(host) : [];
  if (aliases && !extra.length) throw Error('filter');
  const saved = await get(id);
  const tracked = saved?.origin === origin && Array.isArray(saved.ids) ? saved.ids : [];
  // Allocation needs the global ID set. A normal removal reads just the
  // stored IDs. After lost session metadata, recover only exact owned rules.
  const lost = !tracked.length && !saved?.paused;
  const existing = external || aliases || lost ? await dnr.getSessionRules() : await readSessionRules(dnr,tracked);
  const old = [];
  let aliasesForCleanup = aliases ? extra : null;
  for (const entry of existing) {
    if (!belongsToTab(entry,id,host)) continue;
    if (tracked.includes(entry.id)) old.push(entry);
    else if (lost) {
      const kind = entry.condition.domainType;
      const list = kind === 'thirdParty' ? externalDomains(host) : (aliasesForCleanup ??= await targets(host));
      if (list.length && matchesRule(entry,tabRule(id,host,entry.id,kind,list))) old.push(entry);
    }
  }
  const used = new Set(existing.map(r => r.id));
  const rules = [];
  let next = 1;
  function block(domainType, requestDomains) {
    while (next === claudeRuleID || used.has(next)) next++;
    rules.push(tabRule(id,host,next++,domainType,requestDomains));
  }
  if (external) block('thirdParty', externalDomains(host));
  if (aliases) block('firstParty', extra);
  // Pausing ends the counting interval. Keep only the site and switches
  // needed to resume, and start a fresh interval when rules are reinstalled.
  const ids = rules.map(r=>r.id);
  const state = paused ? {origin,paused} : {origin,external,aliases,paused,ids,since:Date.now()};
  const removed = old.map(r=>r.id);
  if (removed.length || rules.length) {
    await dnr.updateSessionRules({removeRuleIds:removed,addRules:rules});
    let live;
    try {
      live = await readSessionRules(dnr,[...ids,...removed]);
      if (live.length !== rules.length ||
          rules.some(rule=>!matchesRule(live.find(r=>r.id===rule.id),rule))) throw Error('filter');
    } catch (error) {
      // Avoid leaving a partial installation behind. Do not silently restore
      // a filter the user just tried to switch off.
      const added = live ? live.filter(r=>ids.includes(r.id) && belongsToTab(r,id,host)).map(r=>r.id) : ids;
      if (added.length) await dnr.updateSessionRules({removeRuleIds:added,addRules:[]});
      throw error;
    }
  }
  try {
    if (rules.length || paused) await api.storage.session.set({[key(id)]:state});
    else await api.storage.session.remove(key(id));
  } catch (error) {
    // Roll back a failed configuration or pause. An explicit disable must
    // never turn removed rules back on, even if clearing metadata failed.
    if (rules.length || paused) await dnr.updateSessionRules({removeRuleIds:ids,addRules:old});
    throw error;
  }
  return rules.length || paused ? state : null;
}

export function setFilter(id, origin, external, aliases = false, paused = null) {
  const result = updating.then(()=>replace(id,origin,external,aliases,paused));
  updating = result.catch(()=>{});
  return result;
}

async function selection(id, origin) {
  const previous = await get(id);
  if (!previous) return null;
  if (previous.origin !== origin) return setFilter(id,previous.origin,false);
  return previous;
}

export async function checkFilter(id, origin) {
  return verified(id,await selection(id,origin));
}

async function matches(id, state) {
  if (!state || state.paused || !state.ids.length || !Number.isSafeInteger(state.since) || state.since < 0) return null;
  try {
    const {rulesMatchedInfo} = await dnr.getMatchedRules({tabId:id,minTimeStamp:state.since});
    // IDs start at 1 independently in each static list and in the session.
    // The global ad blocker must not inflate a tab filter's counter.
    if (rulesMatchedInfo.some(entry => typeof entry.rule?.rulesetId !== 'string')) return null;
    return rulesMatchedInfo.filter(({rule,tabId}) => rule.rulesetId === '_session' &&
      (tabId === undefined || tabId === id) && state.ids.includes(rule.ruleId)).length;
  } catch {
    // No extra permission for browsing history. Some browser versions
    // or a rate limit may prevent the activeTab query.
    return null;
  }
}

export async function filterCommand({id, origin, action, external, aliases}) {
  const saved = await selection(id,origin);
  let state, local;
  const aliasesFor = host => local ??= targets(host);
  if (action === 'pause' && saved && !saved.paused) {
    state = await setFilter(id,origin,false,false,{external:saved.external,aliases:saved.aliases});
  } else if (action === 'resume' && saved) {
    const wanted = saved.paused || saved;
    state = await setFilter(id,origin,wanted.external,wanted.aliases);
  } else if (action === 'filter' && (!saved?.paused || (!external && !aliases))) {
    if (typeof external !== 'boolean' || typeof aliases !== 'boolean') throw Error('invalid');
    if (saved && external === saved.external && aliases === saved.aliases) {
      state = await verified(id,saved,aliasesFor);
    }
    if (!state || state.unverified) state = await setFilter(id,origin,external,aliases);
  } else state = await verified(id,saved,aliasesFor);
  const enabled = {paused:Boolean(state?.paused),external:Boolean(state?.external), aliases:Boolean(state?.aliases)};
  if (state?.unverified) enabled.unverified = true;
  if (state?.readError) enabled.readError = true;
  if (action === 'privacy') return enabled;
  const host = new URL(origin).hostname;
  const list = await aliasesFor(host).catch(()=>null);
  return {...enabled, known:list?.length ?? null, blocked:await matches(id,state)};
}
