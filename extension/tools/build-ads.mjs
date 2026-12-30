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
const privacyFiles={
  'trackingservers':'db0e0f07e684dd67a0f2ccd2e98d0ad85f52db75',
  'trackingservers_general':'7de9fd2865a757c9e41f101979e04ee02f793899',
  'trackingservers_thirdparty':'4d80773fcf8a449492c4409db92bfad894f0c116',
  'trackingservers_international':'33e4513cd9acdebf27b3c1bf862b53ff0f5b9195',
  'trackingservers_mining':'50b9f715042f00ce6904e071ef581557423685a5',
  'thirdparty':'36664d3106ff4c9e6885988c548675af0489b029',
  'thirdparty_international':'d3f3d612562c1be48ab5b291a1a526d627181046',
  'allowlist':'d90318767b40311044b36136c7c27847b86ed2b9',
  'allowlist_international':'9378e9ba9bbf8363fcceb53c7d105cb2f400d253',
};
const inputs={
  'easy.txt':[...easy,'easylist/easylist_adservers.txt'],
  'easy-third.txt':[...easy,'easylist/easylist_thirdparty.txt'],
  'easy-exceptions.txt':[...easy,'easylist/easylist_allowlist.txt'],
  'ru.txt':[...ru,'advblock/adservers.txt'],
  'ru-exceptions.txt':[...ru,'advblock/whitelist.txt'],
  'away.txt':['AdAway/adaway.github.io','40757f166b5d1534e67400b5b93f5c822ae84319','hosts.txt'],
  'psl.dat':['publicsuffix/list','fb7b2f6c14cfb03225337305b59adbc9a0fadc1e','public_suffix_list.dat'],
};
const blobs={
  'easy.txt':'84818f908b3427b258b38c2780f5a663607f9a81',
  'easy-third.txt':'2e479df4b10e6cb8a7fa6b0d72db239c8ae386cc',
  'easy-exceptions.txt':'05ec5da5b67746ecda327e9d52ca19b391c886fc',
  'ru.txt':'4758a95d907556a44662f27d4ef1fb93670999be',
  'ru-exceptions.txt':'e3c808a273af4d8d2d8e58868c63f0f542071781',
  'away.txt':'0a2ffb5d842ad06ae34112993fdd89bd17fc89cb',
  'psl.dat':'d50b4e50ad21ad14f07a3ee2b89569ec8b507c4b',
};
for(const [part,hash] of Object.entries(privacyFiles)){
  const file='easyprivacy_'+part+'.txt';
  inputs[file]=[...easy,'easyprivacy/'+file];
  blobs[file]=hash;
}
if (root==='--sources') { console.log(JSON.stringify(inputs)); process.exit(0); }
const reviewed=new Map();
function lines(file) {
  if(reviewed.has(file))return reviewed.get(file);
  const [repo,ref,path]=inputs[file];
  const b=root==='--github'
    ? execFileSync('gh',['api','repos/'+repo+'/contents/'+path+'?ref='+ref,
      '-H','Accept: application/vnd.github.raw+json'],{maxBuffer:4*1024*1024})
    : readFileSync(join(root,file));
  const hash=createHash('sha1').update('blob '+b.length+'\0').update(b).digest('hex');
  if (hash!==blobs[file]) throw Error('Unreviewed source '+file);
  const result=b.toString('utf8').split(/\r?\n/);
  reviewed.set(file,result);
  return result;
}
const exact=new Set(),wild=new Set(),exceptionsPSL=new Set();
for (const s of lines('psl.dat')) {
  if (!s || s.startsWith('//')) continue;
  if (s.startsWith('!')) {exceptionsPSL.add(domainToASCII(s.slice(1))); continue;}
  const star=s.startsWith('*.');
  (star?wild:exact).add(domainToASCII(star?s.slice(2):s));
}
// Both requestDomains and initiatorDomains match all descendants. A hosting
// provider may delegate a deeper suffix even when its own domain is private.
const delegated=new Set();
for(const suffix of [...exact,...wild]) {
  const labels=suffix.split('.');
  for(let i=0;i<labels.length-1;i++) delegated.add(labels.slice(i).join('.'));
}
const protectedHosts=['accounts.google.com','appleid.apple.com','login.microsoftonline.com',
  'gstatic.com','recaptcha.net','hcaptcha.com','challenges.cloudflare.com','paypal.com','stripe.com',
  'stripe.network','adyen.com','checkout.com','yookassa.ru','sberbank.ru','gosuslugi.ru','mirconnect.ru',
  'login.live.com','github.com','auth0.com','okta.com','id.vk.com','passport.yandex.ru','id.yandex.ru',
  'yoomoney.ru','sbp.nspk.ru','tinkoff.ru','tbank.ru','cloudpayments.ru','smartcaptcha.yandexcloud.net',
  'icloud.com','appleid.cdn-apple.com','gstatic.cn','oauth2.googleapis.com','duosecurity.com','1password.com',
  'bitwarden.com','ipwho.is','get.geojs.io'];
const shared=['amazonaws.com','azureedge.net','cloudfront.net','googleapis.com','google.com','yandex.ru',
  'vk.com','youtube.com','microsoft.com','apple.com','githubusercontent.com','jsdelivr.net','cloudflare.com'];
const within=(host,parent)=>host===parent || host.endsWith('.'+parent);
function valid(host) {
  const parts=host.split('.');
  return host.length<=253 && parts.length>1 && exact.has(parts.at(-1)) && !delegated.has(host) &&
    !wild.has(parts.slice(1).join('.')) && !shared.includes(host) &&
    !protectedHosts.some(p=>within(p,host)||within(host,p)) &&
    parts.every(p=>/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(p));
}
const target=file=>new URL('../src/'+file,import.meta.url);
const counts={},output=new Map();
// DNR exceptions include subdomains. A pause must never cover unrelated
// tenants of a public suffix. Ship only local data and no update code.
const suffixes=[...delegated].sort();
const packed=set=>JSON.stringify([...set].sort().join(' '));
output.set('site-scope.js',[
  ...lines('psl.dat').slice(0,3),
  '// Generated by extension/tools/build-ads.mjs from Public Suffix List',
  '// https://github.com/publicsuffix/list/blob/'+inputs['psl.dat'][1]+'/public_suffix_list.dat',
  '// ASCII multi-label suffixes, their ancestors, wildcard roots and exceptions.',
  'const roots=new Set('+packed(suffixes)+".split(' '));",
  'const wild=new Set('+packed(wild)+".split(' '));",
  'const except=new Set('+packed(exceptionsPSL)+".split(' '));",
  'export function sharedSuffix(host) {',
  '  return roots.has(host) || (wild.has(host.slice(host.indexOf(".")+1)) && !except.has(host));',
  '}', ''
].join('\n'));
const limits={easy:[40000,70000],ru:[5000,12000],privacy:[2000,11000],away:[4000,16000]};
const privacyParts=Object.keys(privacyFiles);
const privacyData=exception=>privacyParts.filter(key=>key.startsWith('allowlist')===exception)
  .flatMap(key=>lines('easyprivacy_'+key+'.txt'));
const allow={
  easy:lines('easy-exceptions.txt'),ru:lines('ru-exceptions.txt'),privacy:privacyData(true)
};
// Strictly optional sources must not undo existing compatibility exclusions.
// Combine bounded exceptions across these two lists. If a global path cannot
// be represented safely (especially in separate Safari extensions), skip it.
const additionalAllow=[...allow.easy,...allow.ru,...allow.privacy];
for (const name of Object.keys(limits)) {
  const candidates=new Set();
  const source=name==='privacy'?privacyData(false)
    :name==='easy'?[...lines('easy.txt'),...lines('easy-third.txt')]:lines(name+'.txt');
  for (const line of source) {
    // Never strip a site restriction, resource type, negation, or path.
    const host=name==='away'?/^127\.0\.0\.1\s+([a-z0-9.-]+)\s*(?:#.*)?$/i.exec(line)?.[1].toLowerCase()
      :/^\|\|([a-z0-9.-]+)\^(?:\$third-party)?$/.exec(line)?.[1];
    if (host && valid(host)) {
      if(name==='privacy' && within(host,'yandex.ru') && host!=='mc.yandex.ru') continue;
      candidates.add(host);
    }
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
  for (const line of (name==='easy'||name==='ru'?allow[name]:additionalAllow)) {
    const dest=/^@@\|\|([a-z0-9.-]+)(?=[/^$]|$)/i.exec(line)?.[1].toLowerCase();
    if (!dest) continue;
    // Cosmetic exceptions and first-party-only exemptions cannot intersect
    // any of our third-party subrequests. Keep unknown combinations conservative.
    if (['privacy','away'].includes(name) &&
        /\$(?:generichide|elemhide|specifichide|~third-party)$/.test(line)) continue;
    // Apply just two reviewed exemptions from RU AdList when EasyPrivacy
    // covers Yandex tracking. Widen the search exemption to a literal prefix.
    // Keep requests on other Yandex services outside of this exception.
    if(name==='privacy' && (line==='@@||yandex.ru/metrika/informer.js' ||
         line==='@@||yandex.ru/search/site/?*search$third-party,script')){
      paths.push(['mc.yandex.ru',line.startsWith('@@||yandex.ru/search/')?
        '||mc.yandex.ru/search/site/':'||mc.yandex.ru/metrika/informer.js']);
      continue;
    }
    // Keep literal streaming and widget endpoints usable without exempting
    // the entire ad network. No arbitrary patterns are added to the package.
    if (name==='easy' && (line==='@@||pubads.g.doubleclick.net/ssai/' ||
        line==='@@||amazon-adsystem.com/widgets/q?$image,third-party')) {
      paths.push([dest,line.slice(2).split('$')[0]]);
      continue;
    }
    const sites=/(?:\$|,)domain=([^,]+)/.exec(line)?.[1].split('|');
    const list=exceptions.get(dest) ?? new Set();
    if (!sites?.length || !sites.every(s=>/^[a-z0-9-]+(?:\.[a-z0-9-]+)+$/i.test(s))) list.add('*');
    else for (const site of sites) list.add(site.toLowerCase());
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
  if (count<limits[name][0] || count>limits[name][1] || rules.length>800) {
    throw Error('Review count for '+name+': '+count+' domains, '+rules.length+' rules');
  }
  counts[name]=count;
  console.log(name,count,'domains,',rules.length,'block rules');
  for (const [domain,urlFilter] of paths) {
    if (!rules.some(r=>r.action.type==='block' && r.condition.requestDomains.some(site=>within(domain,site)))) {
      throw Error('Exception without a blocking rule in '+name);
    }
    rules.push({id:rules.length+1,priority:2,action:{type:'allow'},condition:{
      domainType:'thirdParty',requestDomains:[domain],urlFilter,
      resourceTypes:domain==='amazon-adsystem.com'?['image']:['script','image','ping','xmlhttprequest','sub_frame']
    }});
  }
  output.set('ads-'+name+'.json','[\n'+rules.map(r=>JSON.stringify(r)).join(',\n')+'\n]\n');
}
// No file changes until every reviewed input has passed validation.
for (const [file,data] of output) writeFileSync(target(file),data);
writeFileSync(target('ad-counts.js'),'// Generated by build-ads.mjs\nexport const counts = '+JSON.stringify(counts)+';\n');
