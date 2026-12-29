// Maintenance only. Node 24, no network requests in the shipped rule loader.
// See docs/THIRD_PARTY.md for the two upstream snapshots and the build-only parser.
import {readFileSync, writeFileSync} from 'node:fs';
import {createHash} from 'node:crypto';
import {gzipSync} from 'node:zlib';
import {createRequire} from 'node:module';
import {resolve} from 'node:path';

const [parser, cnamePath, linkPath] = process.argv.slice(2);
if (!parser) throw Error('Pass the tldts 7.6.10 dist/index.cjs.min.js file as the first argument.');
const hash = (bytes, alg='sha256') => createHash(alg).update(bytes).digest('hex');
if (hash(readFileSync(parser)) !== '1efea9de050ceed477df76bcdf2c4ce7b574e985b923f0664e1650e107e76aaa') {
  throw Error('Unexpected parser build');
}
const {parse} = createRequire(import.meta.url)(resolve(parser));
const out = name => new URL('../src/' + name, import.meta.url);

async function source(file, path, oid) {
  const bytes = file ? readFileSync(file) : Buffer.from(await (await fetch(
    'https://raw.githubusercontent.com/' + path, {redirect:'error'})).arrayBuffer());
  const blob = Buffer.concat([Buffer.from('blob ' + bytes.length + '\0'), bytes]);
  if (hash(blob, 'sha1') !== oid) throw Error('Unexpected Git object for ' + path);
  return bytes.toString('utf8');
}
const ad = 'AdguardTeam/cname-trackers/7e363934743a97565fca97ada121478d48ff5501/';
const wash = 'Its-sultan/Link_Wash/cdf6c2cd2a65c5b9ffb2a5a83bc4f3845868d8fb/';
const raw = await source(cnamePath, ad + 'data/combined_disguised_trackers_justdomains.txt',
  '0131264ac394770e5500a82e7c0f7d138f97b126');
const config = await source(linkPath, wash + 'src/lib/rules.js','eb24f5b9311793039402641dc20b7ea8c695d827');

// Only known, valid subdomains of registrable sites. Never include a site
// root, IP, public suffix or shared tenant parent as a block target.
const groups = new Map();
for (const name of raw.split(/\r?\n/)) {
  if (!name || name.startsWith('#') || name.length>253) continue;
  const labels = name.split('.');
  if (labels.length<3 || labels.some(s=>!/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(s))) continue;
  const {domain, subdomain, isIcann, isPrivate} = parse(name,{allowPrivateDomains:true});
  if (!domain || !subdomain || (!isIcann && !isPrivate) || subdomain+'.'+domain!==name) continue;
  if (!groups.has(domain)) groups.set(domain,new Set());
  groups.get(domain).add(subdomain);
}
const rows = [''];
let total=0;
for (const site of Array.from(groups.keys()).sort()) {
  const labels=groups.get(site);
  // Do not install enormous clusters of unreviewed hostnames in one tab.
  if (labels.size>512) { console.log('Skipped large cluster',site,labels.size); continue; }
  rows.push(site+'\t'+Array.from(labels).sort().join(','));
  total+=labels.size;
}
writeFileSync(out('aliases.dat'),gzipSync(rows.join('\n')+'\n',{level:9}));

// Extract only reviewed lookup data. No provider scripts are evaluated.
function names(array) {
  const body=config.split('export const '+array+' = [')[1]?.split('];')[0];
  if (!body) throw Error('Unexpected Link Wash schema');
  return Array.from(body.matchAll(/^\s*\['([A-Za-z0-9_]+)',/gm), m=>m[1].toLowerCase());
}
const ambiguous = new Set(['spm','scm','psc','th','_encoding','__s','guce_referrer','guce_referrer_sig','guccounter']);
const exact=names('TRACKING_PARAMS').filter(s=>!ambiguous.has(s)).sort();
const prefixes=names('TRACKING_PREFIXES').filter(s=>s!=='pk_').sort();
if (!exact.includes('fbclid') || !prefixes.includes('utm_')) throw Error('Incomplete rules');
writeFileSync(out('link-rules.js'),
  '// Adapted from Link Wash. See LICENSE-Link-Wash.txt and extension/tools/build-privacy.mjs.\n' +
  'export const exact = '+JSON.stringify(exact,null,2)+';\n'+
  'export const prefixes = '+JSON.stringify(prefixes)+';\n');
console.log({sites:rows.length-1,aliases:total,linkKeys:exact.length,prefixes});
