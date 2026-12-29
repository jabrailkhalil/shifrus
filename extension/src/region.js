// Optional providers, contacted only after the user enables the network mode.
const sources = [
  'https://get.geojs.io/v1/ip/geo.json',
  'https://ipwho.is/?fields=success,timezone'
];
export const origins = sources.map(url => new URL(url).origin + '/*');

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

export async function networkZone(stop) {
  for (const url of sources) {
    if (stop?.aborted) break;
    try {
      const timeout = AbortSignal.timeout(4500);
      const response = await fetch(url, {
        credentials: 'omit', cache: 'no-store', redirect: 'error',
        referrerPolicy: 'no-referrer', signal: stop ? AbortSignal.any([stop, timeout]) : timeout
      });
      if (!response.ok) continue;
      const data = await response.json();
      const zone = typeof data.timezone === 'string' ? data.timezone : data.timezone?.id;
      if (data.success === false || !zone || typeof zone !== 'string' || zone.length > 64) continue;
      return new Intl.DateTimeFormat('en', {timeZone: zone}).resolvedOptions().timeZone;
    } catch { /* try the next provider */ }
  }
  throw new Error('offline');
}
