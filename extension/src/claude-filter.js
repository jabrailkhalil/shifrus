import {domains} from './domains.js';

// DNR IDs are scoped to this extension. Reserve a fixed ID far outside the
// small sequential IDs allocated by the manual per-tab filter.
export const claudeRuleID = 1_000_001;
const origin = 'claude.ai';
const rule = {
  id:claudeRuleID, priority:1, action:{type:'block'},
  condition:{
    initiatorDomains:[origin], domainType:'thirdParty', requestDomains:domains,
    resourceTypes:['script','image','ping','xmlhttprequest'],
    // Keep service, file and login requests out of scope even if a future
    // tracker snapshot includes them. Navigations and frames never match.
    excludedRequestDomains:[origin, 'claude.com', 'anthropic.com', 'claudeusercontent.com',
      'accounts.google.com', 'apis.google.com', 'gstatic.com', 'login.microsoftonline.com',
      'appleid.apple.com', 'challenges.cloudflare.com', 'hcaptcha.com', 'stripe.com']
  }
};

// DNR may reorder lists. Do not retain a second copy of the tracker list or
// accept an incomplete, narrowed or unrelated rule just because its ID fits.
function sameList(actual, expected) {
  if (!Array.isArray(actual) || actual.length !== expected.length) return false;
  if (expected.every((value,i)=>value === actual[i])) return true;
  const values = new Set(actual);
  return values.size === expected.length && expected.every(value=>values.has(value));
}

function matches(entry) {
  const c = entry?.condition;
  if (!c || entry.action?.type !== rule.action.type || (entry.priority ?? 1) !== rule.priority ||
      Object.keys(c).some(key=>!Object.hasOwn(rule.condition,key) && c[key] != null)) return false;
  return Object.entries(rule.condition).every(([key,value])=>
    Array.isArray(value) ? sameList(c[key],value) : c[key] === value);
}

async function currentRule(dnr) {
  // Ask for just the reserved ID. Older bindings may accept no arguments.
  let request;
  try { request = dnr.getSessionRules({ruleIds:[claudeRuleID]}); }
  catch (error) {
    if (!(error instanceof TypeError)) throw error;
    request = dnr.getSessionRules();
  }
  return (await request).find(entry=>entry.id === claudeRuleID);
}

// Only the Firefox native bridge calls this, serially. Each heartbeat must
// check the actual session rule. A previous write is never proof of protection.
export function claudeFilter(api) {
  let verifyOnly = false;
  return async function set(enabled) {
    const dnr = api.declarativeNetRequest;
    if (!dnr && !enabled && !verifyOnly) return 'off';
    try {
      let old = await currentRule(dnr);
      if (enabled) {
        if (!old) {
          // Respect removal in the browser until the switch is cycled.
          if (verifyOnly) return 'blocked';
          await dnr.updateSessionRules({removeRuleIds:[],addRules:[rule]});
          verifyOnly = true;
          old = await currentRule(dnr);
        }
        if (!matches(old)) return 'blocked';
        verifyOnly = true;
        return 'on';
      }
      // Session rules survive worker restarts. Never delete an unrelated
      // replacement, or acknowledge cleanup while our rule is still present.
      if (old && matches(old)) {
        await dnr.updateSessionRules({removeRuleIds:[claudeRuleID],addRules:[]});
        if (await currentRule(dnr)) return 'restore';
      } else if (old && verifyOnly) {
        return 'restore';
      }
      verifyOnly = false;
      return 'off';
    } catch {
      return enabled ? 'blocked' : 'restore';
    }
  };
}
