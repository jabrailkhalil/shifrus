import assert from 'node:assert/strict';
import test from 'node:test';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';
import {compareRoutes,dnsSummary,dnsTargets} from '../src/connection-check.js';

test('Connection check limits provider-directed traffic to one test namespace',()=>{
  const batch={testId:'abcd1234',hostnames:['abcd1234-a01.t.dnsleak.dev','abcd1234-q01.t.dnsleak.dev']};
  assert.deepEqual(dnsTargets(batch),batch.hostnames.map(host=>'https://'+host+'/'));
  for(const host of ['127.0.0.1','abcd1234-a01.t.dnsleak.dev.example','other-q01.t.dnsleak.dev','abcd1234-q01.t.dnsleak.dev/#','abcd1234-a01.t.dnsleak.dev@localhost']){
    assert.throws(()=>dnsTargets({...batch,hostnames:[host]}));
  }
  assert.throws(()=>dnsTargets({...batch,testId:'../admin'}));
  assert.throws(()=>dnsTargets({...batch,hostnames:Array(30).fill(batch.hostnames[0])}));
});
test('A partial DNS result or unknown verdict cannot indicate success',()=>{
  const report={client:{ip:'192.0.2.1'},groups:[{label:'Test'}],lookups:1,verdict:{status:'no_leak'}};
  assert.equal(dnsSummary(report,2).status,'incomplete');
  assert.equal(dnsSummary(report,1).status,'observed');
  report.verdict.status='split';
  assert.equal(dnsSummary(report,1).status,'split');
  report.verdict.status='something_else';
  assert.equal(dnsSummary(report,1).status,'unknown');
});
test('No WebRTC results, mixed address families and disagreement have different states',()=>{
  assert.equal(compareRoutes('192.0.2.1',[]),'unknown');
  assert.equal(compareRoutes('192.0.2.1',['2001:db8::2']),'incomplete');
  assert.equal(compareRoutes('2001:db8::2',['2001:0db8::2']),'match');
  assert.equal(compareRoutes('192.0.2.1',['192.0.2.1','192.0.2.2']),'different');
  assert.equal(compareRoutes('999.0.0.1',['999.0.0.1']),'unknown');
});
test('ClickFix warning requires combined signals in one block',()=>{
  const source=readFileSync(new URL('../src/clickfix.js',import.meta.url),'utf8');
  const match=vm.runInNewContext('('+source.slice(source.indexOf('function suspicious'),source.indexOf('let active')).trim()+')');
  assert.ok(match('Подтвердите, что вы не робот. Нажмите Win + R, Ctrl + V и Enter'));
  assert.ok(match('Verify you are human. Windows key + R. Paste the code. Enter.'));
  assert.ok(!match('Verify you are human. Click to continue.'));
  assert.ok(!match('Instructions for copying text with Win + R and Ctrl + V. Enter'));
  assert.ok(!match('CAPTCHA '+' '.padEnd(650,'x')+' Win + R Ctrl + V Enter'));
  assert.doesNotMatch(source,/navigator\.clipboard|fetch\(|sendMessage\(/);
});
