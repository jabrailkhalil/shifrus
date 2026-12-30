// Optional providers, contacted only after the user enables the network mode.
const sources = [
  'https://get.geojs.io/v1/ip/geo.json',
  'https://ipwho.is/?fields=success,timezone'
];
export const origins = sources.map(url => new URL(url).origin + '/*');

// Firefox requires a separate data grant for route comparison. Standalone
// time and date controls never request this permission.
export function clockAccess(firefox,verify=false,once=false) {
  const requested=once && !verify ? origins.slice(0,1) : origins;
  if (!firefox) return {origins:requested};
  return {origins:requested,data_collection:verify?['locationInfo','browsingActivity']:['locationInfo']};
}

// Inspect just the optional grants used by time lookup. A partial grant must
// still be removable even when the browser can no longer run a full lookup.
export async function clockGrants(api) {
  const {origins:given=[],data_collection:data=[]}=await api.permissions.getAll();
  const result={origins:origins.filter(site=>given.includes(site))};
  if(api.runtime.getBrowserInfo) {
    result.data_collection=clockAccess(true,true).data_collection.filter(type=>data.includes(type));
  }
  return result;
}
export const hasClockGrants=grants=>!!(grants.origins.length || grants.data_collection?.length);

// Serialized by scripting.executeScript. Only inspect the active top document
// on which the user already applied a clock. Never read the URL or page text.
export function readPageZone(expectedOrigin) {
  if (location.origin !== expectedOrigin || window !== window.top) return null;
  // Sample once. Separate calls to "now" can straddle midnight or a DST change.
  const date = new Date();
  const instant = date.getTime();
  const formatter = new Intl.DateTimeFormat('en-GB-u-ca-gregory-nu-latn', {
    year:'numeric', month:'2-digit', day:'2-digit', hour:'2-digit', minute:'2-digit',
    second:'2-digit', hourCycle:'h23'
  });
  const zone = formatter.resolvedOptions().timeZone;
  if (typeof zone !== 'string' || zone.length > 64) return null;
  const parts = formatter.formatToParts(instant);
  const formatted = ['year','month','day','hour','minute','second'].map(
    key => Number(parts.find(p => p.type === key)?.value)
  );
  const local = [date.getFullYear(),date.getMonth()+1,date.getDate(),date.getHours(),
    date.getMinutes(),date.getSeconds(),date.getDay()];
  if (globalThis.Temporal?.Now) {
    const timeZone = Temporal.Now.timeZoneId();
    if (new Intl.DateTimeFormat('en',{timeZone}).resolvedOptions().timeZone !== zone) return null;
    const civil = Temporal.Instant.fromEpochMilliseconds(instant).toZonedDateTimeISO(timeZone);
    if (![civil.year,civil.month,civil.day,civil.hour,civil.minute,civil.second]
        .every((value,i) => value === local[i])) return null;
  }
  return {zone, instant, offset:date.getTimezoneOffset(), local, formatted};
}

// MAIN world values can be supplied by a site. Do not copy its strings into the
// UI. Compare both public clocks against an extension-side calculation.
export function matchesPageZone(sample, expected, now = Date.now()) {
  if (!sample || typeof sample.zone !== 'string' || sample.zone.length > 64 ||
      typeof expected !== 'string' || !expected || !Number.isInteger(sample.offset) ||
      !Number.isSafeInteger(sample.instant) || Math.abs(sample.instant-now) > 5000 ||
      !Array.isArray(sample.local) || sample.local.length !== 7 ||
      !Array.isArray(sample.formatted) || sample.formatted.length !== 6) return false;
  try {
    const fmt = new Intl.DateTimeFormat('en-GB-u-ca-gregory-nu-latn', {
      timeZone:expected, year:'numeric', month:'2-digit', day:'2-digit', hour:'2-digit',
      minute:'2-digit', second:'2-digit', hourCycle:'h23'
    });
    const observed = new Intl.DateTimeFormat('en-US', {timeZone: sample.zone});
    if (observed.resolvedOptions().timeZone !== fmt.resolvedOptions().timeZone) return false;
    const parts = fmt.formatToParts(sample.instant);
    const fields = ['year','month','day','hour','minute','second'].map(
      key => Number(parts.find(p => p.type === key)?.value)
    );
    if (!fields.every((v,i) => v === sample.formatted[i] && v === sample.local[i])) return false;
    const [y,m,d,h,min,s] = fields;
    const civil = Date.UTC(y,m-1,d,h,min,s);
    return new Date(civil).getUTCDay() === sample.local[6] &&
      sample.offset === (Math.floor(sample.instant/1000)*1000 - civil)/60000;
  } catch { return false; }
}

// Verify the same browser route on both sides of the lookup. The hostname
// is only passed to the local checker. No site name reaches either provider.
export async function checkedZone(signal, hostname, check, lookup = networkZone) {
  if (signal.aborted) throw Error('offline');
  const before = await check(hostname);
  if (!before) throw Error('desktop');
  if (before.status === 'different' || before.status === 'blocked') throw Error('different');
  if (!['match','service'].includes(before.status) || !before.mask) throw Error('uncertain');
  if (signal.aborted) throw Error('offline');
  const zone = await lookup(signal,before.mask,before.stamp);
  if (signal.aborted) throw Error('offline');
  const after = await check(hostname);
  if (signal.aborted || !after || after.stamp !== before.stamp ||
      after.status !== before.status || after.mask !== before.mask) throw Error('changed');
  return {zone, route:before.status};
}

// A provider is untrusted. Bound decoded bytes as well as advertised size.
async function providerData(response) {
  const limit = 32768;
  const reader = response.body.getReader();
  try {
    if (Number(response.headers.get('content-length')) > limit) throw Error('size');
    const bytes = new Uint8Array(limit);
    let used = 0;
    for (;;) {
      const {done,value} = await reader.read();
      if (done) return JSON.parse(new TextDecoder('utf-8',{fatal:true}).decode(bytes.subarray(0,used)));
      if (value.byteLength > limit - used) throw Error('size');
      bytes.set(value,used);
      used += value.byteLength;
    }
  } finally { await reader.cancel().catch(()=>{}); }
}

export async function networkZone(stop, mask = 3) {
  for (const [index,url] of sources.entries()) {
    if (!(mask & (1 << index))) continue;
    if (stop?.aborted) break;
    try {
      const timeout = AbortSignal.timeout(4500);
      const response = await fetch(url, {
        credentials: 'omit', cache: 'no-store', redirect: 'error',
        referrerPolicy: 'no-referrer', signal: stop ? AbortSignal.any([stop, timeout]) : timeout
      });
      if (stop?.aborted) break;
      if (!response.ok) { await response.body?.cancel().catch(()=>{}); continue; }
      const data = await providerData(response);
      if (stop?.aborted) break;
      const zone = typeof data.timezone === 'string' ? data.timezone : data.timezone?.id;
      if (data.success === false || typeof zone !== 'string' || zone.length > 64 ||
          !/^(?:UTC|[A-Za-z0-9_+-]+(?:\/[A-Za-z0-9_+-]+)+)$/.test(zone)) continue;
      return new Intl.DateTimeFormat('en', {timeZone: zone}).resolvedOptions().timeZone;
    } catch { /* try the next provider */ }
  }
  throw new Error('offline');
}
