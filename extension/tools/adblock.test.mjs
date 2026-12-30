import {readFileSync} from 'node:fs';
import test from 'node:test';
import assert from 'node:assert/strict';
import {createAdBlock} from '../src/adblock.js';
import {counts} from '../src/ad-counts.js';
import {sharedSuffix} from '../src/site-scope.js';
import {claudeFilter,claudeRuleID} from '../src/claude-filter.js';

const load=path=>JSON.parse(readFileSync(new URL('../'+path,import.meta.url),'utf8'));
const both=['easy','ru'];
const all=[...both,'privacy','away'];
const sets=Object.fromEntries(all.map(s=>[s,load('src/ads-'+s+'.json')]));

test('both browsers ship four offline lists, disabled without new privileges',()=>{
  for (const dir of ['src','firefox']) {
    const m=load(dir+'/manifest.json');
    assert.deepEqual(m.declarative_net_request.rule_resources,
      all.map(id=>({id,enabled:false,path:'ads-'+id+'.json'})));
    assert.ok(!m.permissions.includes('declarativeNetRequestFeedback'));
    assert.ok(!m.host_permissions && !m.content_scripts);
    assert.equal(m.permissions.includes('webRequest'),false);
  }
});

test('all bundled rules are narrow third-party filters with reviewed compatibility exceptions',()=>{
  for (const [source,rules] of Object.entries(sets)) {
    const domains=new Set();
    assert.equal(new Set(rules.map(r=>r.id)).size,rules.length);
    for (const {action,condition:c,priority} of rules) {
      assert.equal(c.domainType,'thirdParty');
      assert.ok(c.resourceTypes.length>0 && c.resourceTypes.every(t=>
        ['ping','image','script','xmlhttprequest','sub_frame'].includes(t)));
      assert.ok(c.requestDomains.length>0 && c.requestDomains.length<=1000);
      if (action.type==='allow') {
        assert.equal(priority,2);
        const exceptions={easy:['||amazon-adsystem.com/widgets/q?','||pubads.g.doubleclick.net/ssai/'],
          privacy:['||mc.yandex.ru/metrika/informer.js','||mc.yandex.ru/search/site/']};
        assert.ok(exceptions[source]?.includes(c.urlFilter));
        assert.equal(c.urlFilter.split('/')[0].slice(2),c.requestDomains[0]);
        continue;
      }
      assert.equal(action.type,'block');
      assert.equal(priority,1);
      assert.ok(!c.regexFilter && !c.urlFilter);
      for (const required of ['stripe.com','paypal.com','accounts.google.com','hcaptcha.com','yookassa.ru']) {
        assert.ok(c.excludedRequestDomains.includes(required));
      }
      for (const host of c.requestDomains) {
        assert.match(host,/^[a-z0-9-]+(?:\.[a-z0-9-]+)+$/);
        assert.ok(!domains.has(host));
        assert.equal(sharedSuffix(host),false,'Shared domain in '+source+': '+host);
        domains.add(host);
      }
    }
    assert.equal(domains.size,counts[source]);
    for (const publicHost of ['co.uk','github.io','appspot.com','cloudfront.net','yandex.ru','google.com','com.au']) {
      assert.equal(domains.has(publicHost),false);
    }
  }
  assert.ok(sets.ru.some(r=>r.condition.requestDomains.includes('adfox.ru')&&r.condition.excludedInitiatorDomains.includes('mos.ru')));
  assert.ok(sets.easy.some(r=>r.condition.requestDomains.includes('pagead2.googlesyndication.com')));
  assert.ok(sets.privacy.some(r=>r.condition.requestDomains.includes('mc.yandex.ru')&&
    r.condition.excludedInitiatorDomains.includes('gosuslugi.ru')));
  assert.ok(sets.away.some(r=>r.condition.requestDomains.includes('google-analytics.com')));
  for(const name of all) {
    for (const {action,condition:c} of sets[name]) {
      if(action.type!=='block')continue;
      if(c.requestDomains.some(d=>d==='adfox.ru'||d==='ads.adfox.ru'))assert.ok(c.excludedInitiatorDomains.includes('mos.ru'));
      for (const domain of c.requestDomains) {
        assert.ok(!c.excludedRequestDomains.some(p=>domain===p||p.endsWith('.'+domain)||domain.endsWith('.'+p)));
      }
    }
  }
});

function fixture() {
  const active=new Set(['other']),rules=new Map(),storage={};
  const local={
    async get(){return structuredClone(storage);},
    async remove(k){delete storage[k];},
    async set(obj){Object.assign(storage,structuredClone(obj));}
  };
  const dnr={
    async getEnabledRulesets(){return [...active];},
    async updateEnabledRulesets({enableRulesetIds,disableRulesetIds}){
      for (const s of disableRulesetIds) active.delete(s);
      for (const s of enableRulesetIds) active.add(s);
    },
    async getSessionRules(){return structuredClone([...rules.values()]);},
    async updateSessionRules({removeRuleIds,addRules}){
      for (const id of removeRuleIds) rules.delete(id);
      for (const r of addRules) rules.set(r.id,structuredClone(r));
    }
  };
  const api={declarativeNetRequest:dnr,storage:{local}};
  const dispatch=createAdBlock(api);
  const command=(action,args={},host='news.example')=>dispatch({action,...args},async()=>host);
  const configure=(enabled,sources=both)=>command('adsSet',{enabled,sources});
  return {api,active,storage,local,rules,dnr,command,configure};
}

test('optional sources require a choice and all nonempty combinations survive updates and removal',async()=>{
  const {active,api,command,configure,storage}=fixture();
  assert.deepEqual((await command('adsRead')).sources,both);
  for(let mask=1;mask<16;mask++){
    const sources=all.filter((_,n)=>mask&(1<<n));
    assert.deepEqual((await configure(true,sources)).sources,sources);
    for(const s of sources)active.delete(s);
    await createAdBlock(api)({action:'adsRestore'});
    assert.deepEqual([...active],['other',...sources]);
    await configure(false,sources);
    assert.deepEqual(storage,{adLists:{enabled:false,sources}});
    assert.deepEqual([...active],['other']);
  }
});

test('an opt-out survives a failed browser read, clears old pauses and is retried on restore',async()=>{
  const {active,api,configure,command,dnr,rules,storage}=fixture();
  await configure(true,all);
  await command('adsSite',{pause:true});
  const read=dnr.getEnabledRulesets;
  dnr.getEnabledRulesets=async()=>{throw Error('offline')};
  await assert.rejects(configure(false,all));
  assert.equal(storage.adLists.enabled,false);
  assert.equal(rules.size,0);
  dnr.getEnabledRulesets=read;
  assert.equal((await command('adsRead')).mismatch,true);
  await createAdBlock(api)({action:'adsRestore'});
  assert.deepEqual([...active],['other']);
});

test('switches persist across updates and partial browser activation is never confirmed',async()=>{
  const {active,storage,command,configure,api}=fixture();
  assert.equal((await command('adsRead')).enabled,false);
  assert.deepEqual(storage,{});
  await configure(true,['easy']);
  assert.deepEqual([...active],['other','easy']);
  active.delete('easy');
  assert.equal((await command('adsRead')).mismatch,true);
  await createAdBlock(api)({action:'adsRestore'});
  assert.deepEqual([...active],['other','easy']);
  await configure(false,['ru']);
  await createAdBlock(api)({action:'adsRestore'});
  assert.deepEqual([...active],['other']);
  for (const bad of [[],['ru','ru'],['other'],['easy','http://example.test']]) {
    await assert.rejects(configure(true,bad));
  }
  assert.deepEqual([...active],['other']);
});

test('public and private suffixes cannot pause unrelated tenants, including after an update',async()=>{
  const {command,configure,rules}=fixture();
  await configure(true);
  for (const suffix of ['co.uk','github.io','blogspot.com','appspot.com','tenant.ck','kawasaki.jp','a.kawasaki.jp','0emm.com','elastx.net']) {
    const status=await command('adsRead',{},suffix);
    assert.equal(status.site,false,suffix);
    assert.equal(status.shared,true,suffix);
    await assert.rejects(command('adsSite',{pause:true},suffix));
  }
  assert.equal(rules.size,0);
  for(const domain of ['tenant.github.io','customer.co.uk','www.ck','city.kawasaki.jp']) {
    assert.equal((await command('adsSite',{pause:true},domain)).paused,domain);
  }
  const rule=[...rules.values()][0];
  rule.condition.initiatorDomains.push('github.io');
  await command('adsRestore');
  const sibling=await command('adsRead',{},'second.github.io');
  assert.equal(sibling.paused,'');
  assert.equal(sibling.pauses,4);
  assert.equal((await command('adsRead',{},'cdn.tenant.github.io')).paused,'tenant.github.io');
});

test('a session pause stays local, respects domain boundaries and keeps tracker rules independent',async()=>{
  const {api,rules,storage,command,configure}=fixture();
  const claude=claudeFilter(api);
  assert.equal(await claude(true),'on');
  await configure(true);
  await Promise.all(['news.example','shop.example'].map(host=>command('adsSite',{pause:true},host)));
  assert.deepEqual(storage,{adLists:{enabled:true,sources:both}});
  const rule=[...rules.values()].find(r=>r.action.type==='allow');
  assert.ok(rule.priority<rules.get(claudeRuleID).priority);
  assert.deepEqual(rule.condition.initiatorDomains,['news.example','shop.example']);
  assert.equal((await command('adsRead',{},'mynews.example')).paused,'');
  assert.equal((await command('adsRead',{},'cdn.news.example')).paused,'news.example');
  await assert.rejects(command('adsSite',{pause:false,parent:'shop.example'}));
  await assert.rejects(command('adsSite',{pause:true},null));
  await command('adsSite',{pause:false,parent:'news.example'});
  assert.equal((await command('adsRead')).pauses,1);
  await command('adsClear');
  assert.deepEqual([...rules.keys()],[claudeRuleID]);
  await command('adsSite',{pause:true});
  await configure(false);
  assert.deepEqual([...rules.keys()],[claudeRuleID]);
  assert.equal(await claude(false),'off');
});

test('storage failure rolls back enable, and a failed disable never re-enables live rules',async()=>{
  const {active,configure,local,api}=fixture();
  const save=local.set;
  local.set=async()=>{throw Error('storage')};
  await assert.rejects(configure(true));
  assert.deepEqual([...active],['other']);
  local.set=save;
  await configure(true);
  local.set=async()=>{throw Error('storage')};
  await assert.rejects(configure(false));
  assert.deepEqual([...active],['other']);
  await createAdBlock(api)({action:'adsRestore'});
  assert.deepEqual([...active],['other']);
  assert.deepEqual(await local.get(),{});
});

test('foreign pause rules and ignored updates are never trusted',async()=>{
  const {rules,command,configure,dnr}=fixture();
  dnr.updateEnabledRulesets=async()=>{};
  await assert.rejects(configure(true),/activation/);
  rules.set(2_000_001,{id:2_000_001,action:{type:'block'},condition:{}});
  await assert.rejects(command('adsClear'),/unrecognized/);
  assert.equal(rules.size,1);
});
