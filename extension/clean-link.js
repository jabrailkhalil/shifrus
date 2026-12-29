// Conservative adaptation of Link Wash (MIT), see LICENSE-Link-Wash.txt.
// Only look at keys. Preserve the exact bytes of all other parameters, the
// fragment, order and duplicates. Never unwrap redirects or change a page.
import {exact, prefixes} from './link-rules.js';

const known = new Set(exact);
function key(part) {
  const name = part.split('=',1)[0].replace(/\+/g,' ');
  try {return decodeURIComponent(name).toLowerCase();} catch {return name.toLowerCase();}
}
const sensitive = /^(?:x-amz-|x-goog-|x-ms-|oauth_|saml|(?:auth|authorization|access_token|token|id_token|refresh_token|code|code_verifier|state|session|sessionid|access_key|api_key|apikey|key|password|pass|ticket|jwt|sig|signature|key-pair-id|policy|expires|hmac|download_token)$)/i;
export function cleanLink(href) {
  if (typeof href !== 'string' || href.length > 65536 || !/^https?:\/\//i.test(href) || /[\u0000-\u0020\u007f]/.test(href)) return null;
  let url;
  try {url=new URL(href);} catch {return null;}
  if (url.username || url.password) return null;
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
