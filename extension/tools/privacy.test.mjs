import assert from 'node:assert/strict';
import test from 'node:test';
import {readFileSync} from 'node:fs';
import {gunzipSync} from 'node:zlib';
import {cleanLink} from '../src/clean-link.js';
// Keep this direct lookup test separate from the module loaded with a
// synthetic extension API in the tab filter tests below.
import {lookup} from '../src/site-index.js?lookup-test';
import {exact, prefixes} from '../src/link-rules.js';
import './firefox-bridge.mjs';

const index = gunzipSync(readFileSync(new URL('../src/aliases.dat',import.meta.url))).toString();

test('selected Link Wash keys work without reencoding legitimate parameters or anchors', () => {
  const result = cleanLink('https://demo.test/a?x=A%20B&q=%2f&%75tm_source=ads&X=2&gClId=x&q=1&fbclid=z#tab-a');
  assert.deepEqual(result,{text:'https://demo.test/a?x=A%20B&q=%2f&X=2&q=1#tab-a',removed:3});
  assert.equal(cleanLink('https://demo.test/?utm_x=1&utm_x=2#hash').text,'https://demo.test/#hash');
  for(const name of [...exact,...prefixes.map(p=>p+'campaign')])
    assert.equal(cleanLink('https://demo.test/path?'+name+'=x').text,'https://demo.test/path');
});

test('routing, product choices and nested URLs remain unchanged',()=>{
  for (const query of ['ref=user&source=control&th=1&psc=0&spm=4&pk_id=3',
     'q=hello+there&next=https%3A%2F%2Fexample.test%2F%3Fgclid%3D1',
     'k=%zz&x=&word=1#utm_source=item']) {
    const href='https://demo.test/path?'+query;
    assert.deepEqual(cleanLink(href),{text:href,removed:0});
  }
});

test('one-click sharing declines nested sign-in data and ambiguous encoded credentials',()=>{
  const nested='https://example.test/finish?access_token=example';
  for(const suffix of ['?next='+encodeURIComponent(nested),'?next='+encodeURIComponent(encodeURIComponent(nested)),
    '?return_to=https%3A%2F%2Fuser%3Aexample%40example.test%2F',
    '?ok=42;client-secret=example','?other=%zz%26token%3Dexample',
    '?session_id=example','#route?authToken=example&x=2','?OTP=123#ok',
    '/password/reset/example','/magic-link/example','#/reset-password/example',
    '?token%5B%5D=example','?ok=1&X-Amz-Credential=example','?one=1%0Atwo=2']){
    assert.equal(cleanLink('https://demo.test'+suffix),null);
  }
});

test('unsafe schemes, credentials, sign-in links and signed URLs are not copied',()=>{
  for(const href of ['file:///tmp','javascript:alert(1)','chrome://settings/','https://me:password@demo.test/',
    'https://demo.test/?%73ig=value','https://demo.test/?X-Amz-Signature=x&utm_a=b',
    'https://demo.test/?utm_medium=ads&code=123','https://demo.test/#access_token=x',
    'https://demo.test/#route?id_token=x', 'https://demo.test/?STATE=abc',null,'https://demo.test/\n']) {
    assert.equal(cleanLink(href),null);
  }
});

test('AdGuard snapshot has only sorted, distinct subdomains and bounded groups',()=>{
  const rows = index.trim().split('\n');
  let last='',count=0;
  for (const row of rows) {
    const [domain,raw] = row.split('\t');
    assert.ok(domain>last);
    last=domain;
    const items=raw.split(',');
    assert.ok(items.length>0&&items.length<=512);
    assert.deepEqual(items,[...new Set(items)].sort());
    assert.ok(items.every(item=>/^[a-z0-9.-]+$/.test(item)&&!item.startsWith('.')&&!item.endsWith('.')));
    count+=items.length;
  }
  assert.equal(count,141913);
  assert.equal(rows.length,109476);
});

test('lookup respects label boundaries and excludes the initiating host and its parents',()=>{
  const records = '\nstore.co.uk\tstats,px.metrics\nuser.github.io\tcollect\n';
  assert.deepEqual(lookup(records,'www.store.co.uk'),['stats.store.co.uk','px.metrics.store.co.uk']);
  assert.deepEqual(lookup(records,'a.stats.store.co.uk'),['px.metrics.store.co.uk']);
  assert.deepEqual(lookup(records,'otherstore.co.uk'),[]);
  assert.deepEqual(lookup(records,'other.github.io'),[]);
  assert.deepEqual(lookup(records,'User.GitHub.io.'),['collect.user.github.io']);
  assert.deepEqual(lookup(index,'localhost'),[]);
  assert.deepEqual(lookup(index,'127.0.0.1'),[]);
  assert.deepEqual(lookup(index,'example.test'),[]);
  assert.ok(lookup(index,'www.microsoft.com').includes('smetric.ads.microsoft.com'));
});

test('Shifrus modules before engine integration do not expand required browser or provider access',()=>{
  const mf=JSON.parse(readFileSync(new URL('../src/manifest.json',import.meta.url)));
  assert.equal(mf.version,'1.5.1');
  assert.equal(mf.host_permissions,undefined);
  assert.equal(mf.content_scripts,undefined);
  assert.ok(!mf.permissions.some(p=>['webRequest','clipboardRead','clipboardWrite','tabs','debugger','declarativeNetRequestFeedback'].includes(p)));
});

async function tabFixture(t, firefox, origin = 'https://www.microsoft.com') {
  const id = 7, key = 'filter:7';
  const asset = (firefox?'moz':'chrome')+'-extension://fixture/aliases.dat';
  const session = {}, rules = new Map(), reads = [], writes = [];
  t.mock.method(globalThis,'fetch',async url=>{
    assert.equal(url,asset);
    return new Response(readFileSync(new URL('../src/aliases.dat',import.meta.url)));
  });
  const dnr = {
    async getSessionRules(query) {
      reads.push(query);
      return structuredClone([...rules.values()].filter(r=>!query || query.ruleIds.includes(r.id)));
    },
    async updateSessionRules({removeRuleIds,addRules}) {
      writes.push({removed:removeRuleIds,added:addRules.map(r=>r.id)});
      for (const n of removeRuleIds) rules.delete(n);
      for (const rule of addRules) rules.set(rule.id,structuredClone(rule));
    },
    async getMatchedRules() {
      return {rulesMatchedInfo:[...rules.keys()].map(ruleId=>({rule:{ruleId,rulesetId:'_session'}}))};
    }
  };
  const api = {
    runtime:{getURL:name=>{assert.equal(name,'aliases.dat'); return asset;}},
    storage:{session:{
      async get(k){return {[k]:structuredClone(session[k])};},
      async set(value){Object.assign(session,structuredClone(value));},
      async remove(k){delete session[k];}
    }},
    declarativeNetRequest:dnr
  };
  const name = firefox?'browser':'chrome';
  if (firefox) api.runtime.getBrowserInfo = ()=>({});
  globalThis[name] = api;
  t.after(()=>{delete globalThis[name];});
  const {filterCommand, checkFilter} = await import('../src/privacy.js?fixture='+encodeURIComponent(t.name));
  const send = (action,external = false,aliases = false)=>filterCommand({action,id,origin,external,aliases});
  const both = ()=>send('filter',true,true);
  const close = ()=>checkFilter(id,null);
  return {send,both,close,rules,session,key,reads,writes,dnr,storage:api.storage.session};
}

for (const firefox of [false,true]) {
  for (const host of ['claude.ai','www.claude.ai','notclaude.ai','claude.ai.example']) {
    test((firefox?'Firefox':'Chromium')+' scopes the Sift rule on '+host,async t=>{
      const {send,rules,session,key} = await tabFixture(t,firefox,'https://'+host);
      await send('filter',true);
      const {condition} = rules.get(session[key].ids[0]);
      assert.deepEqual(condition.initiatorDomains,[host]);
      assert.equal(condition.domainType,'thirdParty');
      const sift = 's-cdn.anthropic.com';
      const expected = host === 'claude.ai' || host === 'www.claude.ai';
      assert.equal(condition.requestDomains.includes(sift),expected);
      assert.ok((await send('privacy')).external);
      if (expected) {
        condition.requestDomains = condition.requestDomains.filter(d=>d !== sift);
        assert.ok((await send('privacy')).unverified);
      }
      await send('filter',false);
      assert.equal(rules.size,0);
    });
  }

  test((firefox?'Firefox':'Chromium')+' separates tab counts from the four global ad lists',async t=>{
    const {both,send,dnr,session,key} = await tabFixture(t,firefox);
    await both();
    const [external,aliases] = session[key].ids;
    const records = ['easy','ru','privacy','away','_dynamic'].map(rulesetId=>({rule:{rulesetId,ruleId:external}}));
    dnr.getMatchedRules = async ({tabId})=>({rulesMatchedInfo:records.map(r=>({tabId,...r}))});
    assert.equal((await send('stats')).blocked,0);
    records.push({rule:{rulesetId:'_session',ruleId:aliases}},
      {rule:{rulesetId:'_session',ruleId:external}},
      {tabId:-1,rule:{rulesetId:'_session',ruleId:external}});
    assert.equal((await send('stats')).blocked,2);
    records.push({rule:{ruleId:external}});
    assert.equal((await send('stats')).blocked,null);
    delete session[key].since;
    dnr.getMatchedRules=async()=>{throw Error('Missing start time')};
    assert.equal((await send('stats')).blocked,null);
  });

  test((firefox?'Firefox':'Chromium')+' reports only verified tab rules and requires an explicit repair',async t=>{
    const {send,both,close,rules,session,key,reads,writes} = await tabFixture(t,firefox);
    const on = {paused:false,external:true,aliases:true};
    assert.deepEqual(await send('privacy'),{...on,external:false,aliases:false});
    assert.equal(reads.length,0);
    assert.equal((await both()).blocked,2);
    const saved = structuredClone(session[key]);
    const [external,aliases] = saved.ids;
    assert.deepEqual(reads.at(-1),{ruleIds:[external,aliases]});
    rules.get(external).condition.requestDomains.reverse();
    assert.deepEqual(await send('privacy'),on);
    assert.deepEqual(reads.at(-1),{ruleIds:[external,aliases]});
    rules.delete(external);
    assert.deepEqual(await send('privacy'),{...on,external:false,unverified:true});
    assert.equal((await send('stats')).blocked,1);
    rules.delete(aliases);
    const missing = {...on,external:false,aliases:false,unverified:true};
    assert.deepEqual(await send('privacy'),missing);
    assert.equal((await send('stats')).blocked,null);
    assert.deepEqual(session[key],saved);
    assert.equal(writes.length,1);
    assert.equal((await send('resume')).blocked,2);
    assert.deepEqual(await send('privacy'),on);
    rules.get(session[key].ids[1]).condition.requestDomains.pop();
    assert.deepEqual(await send('privacy'),{...on,aliases:false,unverified:true});
    assert.equal(writes.length,2);
    assert.equal((await both()).blocked,2);
    assert.equal(writes.length,3);
    await both();
    assert.equal(writes.length,3,'no writes or counter reset for a verified selection');
    rules.clear();
    await send('filter');
    assert.equal(session[key],undefined);
    await send('filter',false,true);
    assert.deepEqual(await send('privacy'),{...on,external:false});
    await close();
    assert.equal(session[key],undefined);
    assert.equal(rules.size,0);
  });
}

test('A reused ID in another tab cannot confirm protection or be removed',async t=>{
  const {send,both,session,key,rules} = await tabFixture(t,false);
  await both();
  const [external,aliases] = session[key].ids;
  const other = rules.get(external);
  other.condition.tabIds = [8];
  const shared = rules.get(aliases);
  shared.condition.tabIds = [7,8];
  assert.deepEqual(await send('privacy'),{paused:false,external:false,aliases:false,unverified:true});
  assert.equal((await send('resume')).blocked,2);
  await send('filter');
  assert.deepEqual([...rules.values()],[other,shared]);
});

test('A lost DNR read or partial write cannot report success',async t=>{
  const {send,both,dnr,session,key,rules} = await tabFixture(t,false);
  const read = dnr.getSessionRules, write = dnr.updateSessionRules;
  dnr.updateSessionRules = async change=>write({...change,addRules:change.addRules.slice(0,1)});
  await assert.rejects(both(),/filter/);
  assert.equal(session[key],undefined);
  assert.equal(rules.size,0);
  dnr.updateSessionRules = write;
  await both();
  dnr.getSessionRules = async()=>{ throw Error('unavailable'); };
  assert.deepEqual(await send('privacy'),{paused:false,external:false,aliases:false,unverified:true,readError:true});
  await assert.rejects(send('filter'));
  dnr.getSessionRules = read;
  dnr.updateSessionRules = async()=>{};
  await assert.rejects(send('filter'),/filter/);
  assert.ok(session[key]);
  dnr.updateSessionRules = write;
  await send('filter');
  assert.equal(rules.size,0);
  assert.equal(session[key],undefined);
});

test('Explicit disable can be retried after losing the stored IDs or a cleanup failure',async t=>{
  const {send,both,rules,session,key,storage} = await tabFixture(t,false);
  await both();
  const remove = storage.remove;
  storage.remove = async()=>{ throw Error('storage'); };
  await assert.rejects(send('filter'),/storage/);
  assert.equal(rules.size,0,'a failed storage cleanup must not re-enable filtering');
  assert.deepEqual(await send('privacy'),{external:false,aliases:false,unverified:true,paused:false});
  storage.remove = remove;
  await send('filter');
  assert.equal(session[key],undefined);

  await both();
  const unrelated = structuredClone(rules.get(session[key].ids[0]));
  unrelated.id = 99;
  unrelated.condition.requestDomains = ['unrelated.test'];
  rules.set(unrelated.id,unrelated);
  delete session[key];
  await send('filter');
  assert.deepEqual([...rules.values()],[unrelated]);
});
