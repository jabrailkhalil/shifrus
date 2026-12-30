// Conservative adaptation of Link Wash (MIT), see LICENSE-Link-Wash.txt.
// Remove by key only. Preserve the exact bytes of all other parameters, the
// fragment, order and duplicates. Never unwrap redirects or change a page.
import {exact, prefixes} from './link-rules.js';

const known = new Set(exact);
function key(part) {
  const name = part.split('=',1)[0].replace(/\+/g,' ');
  try {return decodeURIComponent(name).toLowerCase();} catch {return name.toLowerCase();}
}
const sensitive = /^(?:x-amz-|x-goog-|x-ms-|oauth_|saml|(?:auth|authorization|access_token|token|id_token|refresh_token|code|code_verifier|state|session|sessionid|access_key|api_key|apikey|key|password|pass|ticket|jwt|sig|signature|key-pair-id|policy|expires|hmac|download_token)$)/i;
// Inspect a bounded, local copy only. Redirect parameters and hash routes
// can themselves contain a sign-in URL. Never follow or rewrite that URL.
// Decode ASCII escapes independently so a malformed neighbour cannot mask
// a sensitive delimiter. No user secret or candidate URL is stored.
function privateLink(href) {
  let probe=href;
  for(let pass=0;pass<=3;pass++){
    if(/(?:^|[/?#&;])(?:reset[-_]?password|password[-_]?reset|magic[-_]?link|password\/reset|auth\/callback)(?:[/?#&;]|$)/i.test(probe) ||
       /https?:\/\/[^/?#@\s]+@/i.test(probe) || /[\u0000-\u001f\u007f]/.test(probe))return true;
    for (const piece of probe.split(/[?&#;]/)) {
      const equals=piece.indexOf('=');
      if(equals<0)continue;
      const field=piece.slice(0,equals).trim();
      const key=field.replace(/([a-z0-9])([A-Z])/g,'$1_$2').toLowerCase().replace(/[-.]/g,'_').replace(/\[\]$/,'');
      if(sensitive.test(key)||sensitive.test(field)||
        /^(?:client_secret|session_id|auth_token|authentication_token|validation_token|access_key_id|csrf|csrf_token|xsrf|xsrf_token|reset_token|invitation_token|private_key|passwd|secret|otp|passcode|assertion|oauth|sso|session_state)$/.test(key)||
        /(?:^|_)(?:token|password|signature|secret|apikey|sessionid)$/.test(key))return true;
    }
    const next=probe.replace(/%([0-7][a-f0-9])/gi,(_,code)=>String.fromCharCode(parseInt(code,16)));
    if (probe===next) return false;
    probe=next;
  }
  // Deeply nested escaped content is unsuitable for one-click sharing.
  return true;
}
export function cleanLink(href) {
  if (typeof href !== 'string' || href.length > 65536 || !/^https?:\/\//i.test(href) || /[\u0000-\u0020\u007f]/.test(href)) return null;
  let url;
  try {url=new URL(href);} catch {return null;}
  if (url.username || url.password || privateLink(href)) return null;
  const hash = href.indexOf('#');
  const fragment = hash < 0 ? '' : href.slice(hash);
  const base = hash < 0 ? href : href.slice(0,hash);
  if (fragment.slice(1).split(/[?&]/).some(s=>sensitive.test(key(s)))) return null;
  const at = base.indexOf('?');
  if (at < 0) return {text:href,removed:0};
  const items = base.slice(at+1).split('&');
  const keep = [];
  for (const item of items) {
    const k = key(item);
    if (sensitive.test(k)) return null;
    if (!known.has(k) && !prefixes.some(prefix=>k.startsWith(prefix))) keep.push(item);
  }
  const removed = items.length - keep.length;
  const query = keep.length ? '?' + keep.join('&') : '';
  return {text:base.slice(0,at)+query+fragment,removed};
}
