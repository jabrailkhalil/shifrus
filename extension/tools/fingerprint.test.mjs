import test from 'node:test';
import assert from 'node:assert/strict';
import {scriptFilter,firefoxResistance} from '../src/fingerprint.js';

function session() {
  const rules=new Map([[3000000,{id:3000000}],[1000001,{id:1000001}]]);
  const dnr={
    async getSessionRules(){return structuredClone([...rules.values()]);},
    async updateSessionRules({removeRuleIds,addRules}){
      for (const id of removeRuleIds) rules.delete(id);
      for (const rule of addRules) rules.set(rule.id,structuredClone(rule));
    }
  };
  return {rules,dnr};
}

test('Fingerprint protection is opt-in and independent of tab and paired Firefox rules',async()=>{
  const {dnr,rules}=session();
  assert.deepEqual(await scriptFilter(dnr),{active:false});
  await scriptFilter(dnr,true);
  const {action,condition:c}=rules.get(1000002);
  assert.equal(action.type,'block');
  assert.deepEqual(c,{
    domainType:'thirdParty',
    requestDomains:['openfpcdn.io','fpjscdn.net','cdn.siftscience.com','s-cdn.anthropic.com'],
    resourceTypes:['script','xmlhttprequest','image','ping']
  });
  c.requestDomains.reverse();
  assert.deepEqual(await scriptFilter(dnr),{active:true});
  await scriptFilter(dnr,false);
  assert.deepEqual([...rules.keys()],[3000000,1000001]);
});

test('A replaced rule is never reported as protection or removed',async()=>{
  const {dnr,rules}=session();
  await scriptFilter(dnr,true);
  rules.get(1000002).condition.tabIds=[1];
  for (const value of [undefined,true,false]) await assert.rejects(scriptFilter(dnr,value),/conflict/);
  assert.ok(rules.has(1000002));
});

test('The browser must confirm both activation and cleanup',async()=>{
  const {dnr}=session();
  const ignore={...dnr,async updateSessionRules(){}};
  await assert.rejects(scriptFilter(ignore,true),/unverified/);
  await scriptFilter(dnr,true);
  await assert.rejects(scriptFilter(ignore,false),/unverified/);
});

test('Never change Firefox preferences managed by a user, policy or another add-on',async()=>{
  for (const [value,levelOfControl] of [[true,'controllable_by_this_extension'],
    [false,'not_controllable'],[true,'controlled_by_other_extensions']]) {
    const setting={get:async()=>({value,levelOfControl})};
    assert.deepEqual(await firefoxResistance(setting,!value),{active:value,locked:true});
  }
});

test('Firefox releases its layer and checks for failed writes',async()=>{
  const base={value:false,levelOfControl:'controllable_by_this_extension'};
  let current=base;
  const setting={
    get:async()=>current,
    async set({value}){assert.equal(value,true); current={value,levelOfControl:'controlled_by_this_extension'};},
    async clear(){current=base;}
  };
  await firefoxResistance(setting,true);
  assert.deepEqual(await firefoxResistance(setting),{active:true,locked:false});
  await assert.rejects(firefoxResistance({...setting,async clear(){}},false),/unverified/);
  await firefoxResistance(setting,false);
  assert.equal(current,base);
  await assert.rejects(firefoxResistance({...setting,async set(){}},true),/unverified/);
});
