// Optional providers, contacted only after the user enables the network mode.
const sources = [
  'https://get.geojs.io/v1/ip/geo.json',
  'https://ipwho.is/?fields=success,timezone'
];
export const origins = sources.map(url => new URL(url).origin + '/*');

// Firefox requires a separate data grant for route comparison. Standalone
// time and date controls never request this permission.
export function clockAccess(firefox,verify=false) {
  if (!firefox) return {origins};
  return {origins,data_collection:verify?['locationInfo','browsingActivity']:['locationInfo']};
}

// Serialized by scripting.executeScript. Only inspect the active top document
// on which the user already applied a clock. Never read the URL or page text.
export function readPageZone(expectedOrigin) {
  if (location.origin !== expectedOrigin || window !== window.top) return null;
  return {zone: new Intl.DateTimeFormat().resolvedOptions().timeZone, offset: new Date().getTimezoneOffset()};
}

// MAIN world values can be supplied by a site. Do not copy its strings into the
// UI. Compare both public clocks against an extension-side calculation.
export function matchesPageZone(sample, expected, now = Date.now()) {
  if (!sample || typeof sample.zone !== 'string' || sample.zone.length > 64 ||
      typeof expected !== 'string' || !expected || !Number.isInteger(sample.offset)) return false;
  try {
    const fmt = new Intl.DateTimeFormat('en-US', {timeZone: expected, timeZoneName: 'longOffset'});
    const observed = new Intl.DateTimeFormat('en-US', {timeZone: sample.zone});
    if (observed.resolvedOptions().timeZone !== fmt.resolvedOptions().timeZone) return false;
    const label = fmt.formatToParts(now).find(p => p.type === 'timeZoneName')?.value;
    if (label === 'GMT') return sample.offset === 0;
    const match = /^GMT([+-])(\d\d):(\d\d)$/.exec(label);
    return !!match && sample.offset === (match[1] === '+' ? -1 : 1) * (Number(match[2]) * 60 + Number(match[3]));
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
      if (!response.ok) continue;
      const data = await response.json();
      if (stop?.aborted) break;
      const zone = typeof data.timezone === 'string' ? data.timezone : data.timezone?.id;
      if (data.success === false || !zone || typeof zone !== 'string' || zone.length > 64) continue;
      return new Intl.DateTimeFormat('en', {timeZone: zone}).resolvedOptions().timeZone;
    } catch { /* try the next provider */ }
  }
  throw new Error('offline');
}
