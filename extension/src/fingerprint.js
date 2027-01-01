import {matchesRule, readSessionRules} from './claude-filter.js';

// Reserved Shifrus session range. uBOL's strict-block cache ignores this range.
export const fingerprintHosts = ['openfpcdn.io','fpjscdn.net','cdn.siftscience.com','s-cdn.anthropic.com'];
const rule = {
  id:1_000_002, priority:4, action:{type:'block'},
  condition:{
    domainType:'thirdParty',
    requestDomains:fingerprintHosts,
    resourceTypes:['script','xmlhttprequest','image','ping']
  }
};

// The browser's live state is the only record. Never claim or remove an
// unrelated rule, even if another component reused the reserved ID.
export async function scriptFilter(dnr, desired) {
  async function read() {
    const [entry] = await readSessionRules(dnr,[rule.id]);
    if (entry && !matchesRule(entry,rule)) throw Error('conflict');
    return Boolean(entry);
  }
  const active = await read();
  if (desired === undefined || active === desired) return {active};
  await dnr.updateSessionRules(desired ?
    {removeRuleIds:[],addRules:[rule]} : {removeRuleIds:[rule.id],addRules:[]});
  if (await read() !== desired) throw Error('unverified');
  return {active:desired};
}

// Firefox stores the user's preference underneath the extension's layer.
// A pre-existing or managed preference is read-only in this panel.
export async function firefoxResistance(setting, desired) {
  const read = async () => {
    const {value,levelOfControl} = await setting.get({});
    if (typeof value !== 'boolean') throw Error('unavailable');
    const owned = levelOfControl === 'controlled_by_this_extension';
    return {active:value, locked:!owned && (value || levelOfControl !== 'controllable_by_this_extension')};
  };
  const before = await read();
  if (desired === undefined || before.active === desired || before.locked) return before;
  if (desired) await setting.set({value:true});
  else await setting.clear({});
  const after = await read();
  if (after.active !== desired && !after.locked) throw Error('unverified');
  return after;
}
