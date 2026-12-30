// Maintenance only. Read reviewed sources locally or use --github via gh CLI.
// The generator and source URLs are never loaded by the extension.
import {execFileSync} from 'node:child_process';
import {readFileSync,writeFileSync} from 'node:fs';
import {join} from 'node:path';
import {domainToASCII} from 'node:url';
import {createHash} from 'node:crypto';

const root=process.argv[2];
if (!root) throw Error('Specify an offline data directory or --github');
const easy=['easylist/easylist','6e72c014258108854b489587a11cc54b990d42c3'];
const ru=['easylist/ruadlist','fa9118f6f3f43159b23fb022698b4ab231e2f32c'];
const inputs={
  'easy.txt':[...easy,'easylist/easylist_adservers.txt'],
  'easy-third.txt':[...easy,'easylist/easylist_thirdparty.txt'],
  'easy-exceptions.txt':[...easy,'easylist/easylist_allowlist.txt'],
  'ru.txt':[...ru,'advblock/adservers.txt'],
  'ru-exceptions.txt':[...ru,'advblock/whitelist.txt'],
  'psl.dat':['publicsuffix/list','fb7b2f6c14cfb03225337305b59adbc9a0fadc1e','public_suffix_list.dat'],
};
const blobs={
  'easy.txt':'84818f908b3427b258b38c2780f5a663607f9a81',
  'easy-third.txt':'2e479df4b10e6cb8a7fa6b0d72db239c8ae386cc',
  'easy-exceptions.txt':'05ec5da5b67746ecda327e9d52ca19b391c886fc',
  'ru.txt':'4758a95d907556a44662f27d4ef1fb93670999be',
  'ru-exceptions.txt':'e3c808a273af4d8d2d8e58868c63f0f542071781',
  'psl.dat':'d50b4e50ad21ad14f07a3ee2b89569ec8b507c4b',
};
function lines(file) {
  const [repo,ref,path]=inputs[file];
  const b=root==='--github'
    ? execFileSync('gh',['api','repos/'+repo+'/contents/'+path+'?ref='+ref,
      '-H','Accept: application/vnd.github.raw+json'],{maxBuffer:4*1024*1024})
    : readFileSync(join(root,file));
  const hash=createHash('sha1').update('blob '+b.length+'\0').update(b).digest('hex');
  if (hash!==blobs[file]) throw Error('Unreviewed source '+file);
  return b.toString('utf8').split(/\r?\n/);
}
const exact=new Set(),wild=new Set();
for (const s of lines('psl.dat')) {
  if (!s || s.startsWith('//') || s.startsWith('!')) continue;
  const star=s.startsWith('*.');
  (star?wild:exact).add(domainToASCII(star?s.slice(2):s));
}
const protectedHosts=['accounts.google.com','appleid.apple.com','login.microsoftonline.com',
  'gstatic.com','recaptcha.net','hcaptcha.com','challenges.cloudflare.com','paypal.com','stripe.com',
  'stripe.network','adyen.com','checkout.com','yookassa.ru','sberbank.ru','gosuslugi.ru','mirconnect.ru'];
const shared=['amazonaws.com','azureedge.net','cloudfront.net','googleapis.com','google.com','yandex.ru',
  'vk.com','youtube.com','microsoft.com','apple.com','githubusercontent.com','jsdelivr.net','cloudflare.com'];
const within=(host,parent)=>host===parent || host.endsWith('.'+parent);
function valid(host) {
  const parts=host.split('.');
  return host.length<=253 && parts.length>1 && exact.has(parts.at(-1)) && !exact.has(host) &&
    !wild.has(parts.slice(1).join('.')) && !shared.includes(host) &&
    !protectedHosts.some(p=>within(p,host)||within(host,p)) &&
    parts.every(p=>/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(p));
}
const target=file=>new URL('../src/'+file,import.meta.url);
const counts={},output=new Map();
for (const name of ['easy','ru']) {
  const candidates=new Set();
  const source=lines(name+'.txt');
  if (name==='easy') source.push(...lines('easy-third.txt'));
  for (const line of source) {
    // Never strip a site restriction, resource type, negation, or path.
    const host=/^\|\|([a-z0-9.-]+)\^(?:\$third-party)?$/.exec(line)?.[1];
    if (host && valid(host)) candidates.add(host);
  }
  const hosts=[...candidates].sort().filter(host=>{
    for (let p=host.indexOf('.'); p!==-1; p=host.indexOf('.',p+1)) {
      if (candidates.has(host.slice(p+1))) return false;
    }
    return true;
  });
  // Only weaken a block when translating exceptions. If no bounded positive
  // site scope can be found, omit the matching server altogether.
  const exceptions=new Map(),paths=[];
  for (const line of lines(name+'-exceptions.txt')) {
    const dest=/^@@\|\|([a-z0-9.-]+)(?=[/^$]|$)/i.exec(line)?.[1].toLowerCase();
    if (!dest) continue;
    // Keep literal streaming and widget endpoints usable without exempting
    // the entire ad network. No arbitrary patterns are added to the package.
    if (line==='@@||pubads.g.doubleclick.net/ssai/' ||
        line==='@@||amazon-adsystem.com/widgets/q?$image,third-party') {
      paths.push([dest,line.slice(2).split('$')[0]]);
      continue;
    }
    const sites=/(?:\$|,)domain=([^,]+)/.exec(line)?.[1].split('|');
    const list=exceptions.get(dest) ?? new Set();
    if (!sites?.length || !sites.every(s=>/^[a-z0-9-]+(?:\.[a-z0-9-]+)+$/i.test(s))) list.add('*');
    else for (const site of sites) list.add(site);
    exceptions.set(dest,list);
  }
  const byHost=new Map();
  for (const [dest,sites] of exceptions) {
    // Inherit exceptions for subdomains of a blocked network and vice versa.
    for (let parent=dest;parent.includes('.');parent=parent.slice(parent.indexOf('.')+1)) {
      if (!candidates.has(parent)) continue;
      const merged=byHost.get(parent) ?? new Set();
      for (const site of sites) merged.add(site);
      byHost.set(parent,merged);
    }
  }
  const groups=new Map();
  for (const host of hosts) {
    const sites=byHost.get(host) ?? new Set();
    for (let p=host.indexOf('.');p!==-1;p=host.indexOf('.',p+1)) {
      for (const site of exceptions.get(host.slice(p+1))||[]) sites.add(site);
    }
    if (sites.has('*')) continue;
    const group=[...sites].sort().join('|');
    if (!groups.has(group)) groups.set(group,[]);
    groups.get(group).push(host);
  }
  const rules=[];
  for (const [sites,domains] of groups) {
    for (let i=0;i<domains.length;i+=1000) {
      const condition={domainType:'thirdParty',resourceTypes:['script','image','ping','xmlhttprequest','sub_frame'],
        requestDomains:domains.slice(i,i+1000),excludedRequestDomains:protectedHosts};
      if (sites) condition.excludedInitiatorDomains=sites.split('|');
      rules.push({id:rules.length+1,priority:1,action:{type:'block'},condition});
    }
  }
  const count=rules.reduce((n,r)=>n+r.condition.requestDomains.length,0);
  if (count<(name==='easy'?40000:5000) || rules.length>800) throw Error('Review count for '+name);
  counts[name]=count;
  console.log(name,count,'domains,',rules.length,'block rules');
  for (const [domain,urlFilter] of paths) {
    rules.push({id:rules.length+1,priority:2,action:{type:'allow'},condition:{
      domainType:'thirdParty',requestDomains:[domain],urlFilter,
      resourceTypes:domain==='amazon-adsystem.com'?['image']:['script','image','ping','xmlhttprequest','sub_frame']
    }});
  }
  output.set('ads-'+name+'.json','[\n'+rules.map(r=>JSON.stringify(r)).join(',\n')+'\n]\n');
}
// No file changes until all six reviewed inputs have passed validation.
for (const [file,data] of output) writeFileSync(target(file),data);
writeFileSync(target('ad-counts.js'),'// Generated by build-ads.mjs\nexport const counts = '+JSON.stringify(counts)+';\n');
