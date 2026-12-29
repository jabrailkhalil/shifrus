// Optional providers, contacted only after the user enables the network mode.
const sources = [
  'https://get.geojs.io/v1/ip/geo.json',
  'https://ipwho.is/?fields=success,timezone'
];
export const origins = sources.map(url => new URL(url).origin + '/*');

export async function networkZone() {
  for (const url of sources) {
    try {
      const response = await fetch(url, {
        credentials: 'omit', cache: 'no-store', redirect: 'error',
        referrerPolicy: 'no-referrer', signal: AbortSignal.timeout(4500)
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
