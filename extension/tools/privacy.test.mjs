import assert from 'node:assert/strict';
import test from 'node:test';
import {readFileSync} from 'node:fs';
import {gunzipSync} from 'node:zlib';
import {cleanLink} from '../src/clean-link.js';
import {lookup} from '../src/site-index.js';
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

test('privacy modules do not expand required browser or provider access',()=>{
  const mf=JSON.parse(readFileSync(new URL('../src/manifest.json',import.meta.url)));
  assert.equal(mf.version,'1.4.3');
  assert.equal(mf.host_permissions,undefined);
  assert.equal(mf.content_scripts,undefined);
  assert.ok(!mf.permissions.some(p=>['webRequest','clipboardRead','clipboardWrite','tabs','debugger','declarativeNetRequestFeedback'].includes(p)));
});
