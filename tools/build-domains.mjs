// Manual build step. The extension never downloads rules at runtime.
import {readFileSync, writeFileSync} from 'node:fs';
import {createHash} from 'node:crypto';
const commit = '40757f166b5d1534e67400b5b93f5c822ae84319';
const link = 'https://raw.githubusercontent.com/AdAway/adaway.github.io/' + commit + '/hosts.txt';
const bytes = process.argv[2] ? readFileSync(process.argv[2]) : Buffer.from(await (await fetch(link)).arrayBuffer());
const blob = createHash('sha1').update('blob ' + bytes.length + '\0').update(bytes).digest('hex');
if (blob !== '0a2ffb5d842ad06ae34112993fdd89bd17fc89cb') throw Error('Not the reviewed AdAway snapshot');

const hosts = new Set();
for (const line of bytes.toString('utf8').split(/\r?\n/)) {
  const [addr, domain] = line.trim().toLowerCase().split(/\s+/);
  if (addr !== '127.0.0.1' || !domain?.includes('.') || domain.length > 253 ||
      !domain.split('.').every(label => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label)) ||
      !/\.[a-z]{2,}$/.test(domain) || domain.endsWith('.local')) continue;
  hosts.add(domain);
}
// DNR requestDomains already includes subdomains of every entry.
const domains = Array.from(hosts).sort().filter(host =>
  !host.split('.').some((_,i,parts) => i>0 && hosts.has(parts.slice(i).join('.'))));
const head = '// Derived from the AdAway default blocklist, CC BY 3.0. See NOTICE-AdAway.txt.\n';
writeFileSync(new URL('../extension/domains.js',import.meta.url),
  head + 'export const domains = ' + JSON.stringify(domains,null,2) + ';\n');
console.log(hosts.size + ' valid hosts, ' + domains.length + ' ruleset domains');
