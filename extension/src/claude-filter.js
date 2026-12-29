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

// Only the Firefox native bridge calls this, serially. DNR runs in the
// browser, including on already open tabs. No need to observe navigations.
export function claudeFilter(api) {
  let applied;
  return async function set(enabled) {
    const dnr = api.declarativeNetRequest;
    if (!dnr && !enabled && !applied) return 'off';
    const desired = enabled ? 'on' : 'off';
    if (applied === enabled) return desired;
    try {
      // Session rules outlive a worker restart. Never remove an unrelated
      // rule, even if a future component accidentally reuses this ID.
      const old = (await dnr.getSessionRules()).find(entry=>entry.id === claudeRuleID);
      if (old) {
        const c = old.condition;
        if (old.action.type !== 'block' || c.tabIds || c.domainType !== 'thirdParty' ||
            c.initiatorDomains?.length !== 1 || c.initiatorDomains[0] !== origin) {
          return enabled ? 'blocked' : 'off';
        }
      }
      if (enabled || old) {
        await dnr.updateSessionRules({
          removeRuleIds:old ? [claudeRuleID] : [], addRules:enabled ? [rule] : []
        });
      }
      // Updates are atomic. Do not copy thousands of entries across the
      // extension boundary for every desktop heartbeat.
      applied = enabled;
      return desired;
    } catch {
      applied = undefined;
      return enabled ? 'blocked' : 'restore';
    }
  };
}
