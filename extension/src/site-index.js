const api = globalThis.browser?.runtime?.getBrowserInfo ? globalThis.browser : globalThis.chrome;
// Load the local AdGuard snapshot only when the user asks for protection.
// Grouped by registrable domain at build time (including private suffixes).
let data;
function index() {
  data ??= fetch(api.runtime.getURL('aliases.dat')).then(response => {
    if (!response.ok) throw Error('index');
    return new Response(response.body.pipeThrough(new DecompressionStream('gzip'))).text();
  }).catch(error => { data = null; throw error; });
  return data;
}

export function lookup(indexText, hostname) {
  const host = hostname.toLowerCase().replace(/\.$/,'');
  if (host.length > 253 || !/^[a-z0-9.-]+$/.test(host)) return [];
  let site = host;
  while (site.includes('.')) {
    const row = '\n' + site + '\t';
    const offset = indexText.indexOf(row);
    if (offset >= 0) {
      const start = offset + row.length;
      const end = indexText.indexOf('\n',start);
      if (end < 0) throw Error('index');
      return indexText.slice(start,end).split(',').map(p => p+'.'+site)
        .filter(name => name !== host && !host.endsWith('.'+name));
    }
    site = site.substring(site.indexOf('.')+1);
  }
  return [];
}

export async function targets(host) {
  if (!host.includes('.') || /^[\d.]+$/.test(host) || host.includes(':')) return [];
  return lookup(await index(), host);
}
