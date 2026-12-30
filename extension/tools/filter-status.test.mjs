import assert from 'node:assert/strict';
import test from 'node:test';
import {setImmediate as tick} from 'node:timers/promises';
import {claudeFilter, claudeRuleID} from '../src/claude-filter.js';
import {startFirefoxBridge} from '../src/firefox-bridge.js';

function fixture() {
  const rules = new Map(), writes = [], reads = [];
  const dnr = {
    async getSessionRules(filter) {
      reads.push(filter);
      return structuredClone([...rules.values()].filter(r=>!filter || filter.ruleIds.includes(r.id)));
    },
    async updateSessionRules({removeRuleIds,addRules}) {
      writes.push({removed:removeRuleIds,added:addRules.map(r=>r.id)});
      for (const id of removeRuleIds) rules.delete(id);
      for (const r of addRules) rules.set(r.id,structuredClone(r));
    }
  };
  const api = {declarativeNetRequest:dnr};
  return {api,dnr,rules,writes,reads,set:claudeFilter(api)};
}

test('Each Firefox ACK checks only the Claude rule and respects browser-side removal',async()=>{
  const {set,rules,writes,reads} = fixture();
  assert.equal(await set(true),'on');
  const saved = rules.get(claudeRuleID);
  for (const value of Object.values(saved.condition)) if (Array.isArray(value)) value.reverse();
  assert.equal(await set(true),'on');
  rules.delete(claudeRuleID);
  assert.equal(await set(true),'blocked');
  assert.equal(await set(true),'blocked');
  assert.equal(writes.length,1);
  assert.ok(reads.length >= 5);
  for (const query of reads) assert.deepEqual(query,{ruleIds:[claudeRuleID]});
  assert.equal(await set(false),'off');
  assert.equal(await set(true),'on');
  assert.equal(writes.length,2);
});

test('An unexpected replacement is neither confirmed nor modified',async()=>{
  for (const change of [
    r=>{r.action.type='allow';},
    r=>{r.condition.requestDomains.pop();},
    r=>{r.condition.requestDomains[1]=r.condition.requestDomains[0];},
    r=>{r.condition.resourceTypes.pop();},
    r=>{r.condition.excludedRequestDomains.pop();},
    r=>{r.condition.tabIds=[1];},
    r=>{r.condition.urlFilter='example.test';}
  ]) {
    const {set,rules,writes} = fixture();
    assert.equal(await set(true),'on');
    change(rules.get(claudeRuleID));
    assert.equal(await set(true),'blocked');
    assert.equal(await set(false),'restore');
    assert.equal(writes.length,1);
    assert.ok(rules.has(claudeRuleID));
  }
});

test('A resolved write alone is not confirmation of installation or cleanup',async()=>{
  const first = fixture();
  first.dnr.updateSessionRules = async()=>{};
  assert.equal(await first.set(true),'blocked');
  const second = fixture();
  assert.equal(await second.set(true),'on');
  second.dnr.updateSessionRules = async()=>{};
  assert.equal(await second.set(false),'restore');
});

test('Read failures never reuse a positive status or cause automatic repair',async()=>{
  const {set,dnr,rules,writes} = fixture();
  assert.equal(await set(true),'on');
  const get = dnr.getSessionRules;
  dnr.getSessionRules = async()=>{ throw Error('unavailable'); };
  assert.equal(await set(true),'blocked');
  dnr.getSessionRules = get;
  rules.delete(claudeRuleID);
  assert.equal(await set(true),'blocked');
  assert.equal(writes.length,1);
});

test('A legacy no-argument rule reader still checks the exact ID',async()=>{
  const {set,dnr,rules,writes} = fixture();
  const get = dnr.getSessionRules;
  dnr.getSessionRules = function(...args) {
    if (args.length) throw new TypeError('no arguments expected');
    return get();
  };
  rules.set(1,{id:1,action:{type:'block'},condition:{tabIds:[19]}});
  assert.equal(await set(true),'on');
  assert.equal(rules.get(claudeRuleID).priority,4);
  delete rules.get(claudeRuleID).priority;
  assert.equal(await set(true),'blocked');
  rules.get(claudeRuleID).priority=4;
  assert.equal(await set(true),'on');
  assert.equal(await set(false),'off');
  assert.deepEqual([...rules.keys()],[1]);
  assert.equal(writes.length,2);
});

test('The native peer and Firefox popup both lose the previous positive status',async t=>{
  const {api,rules,writes} = fixture();
  const event = ()=>({addListener(fn){ this.send = fn; }});
  const replies = [], session = {};
  const peer = {onMessage:event(),onDisconnect:event(),postMessage:msg=>replies.push(msg),disconnect(){}};
  api.alarms = {onAlarm:event(),async get(){},async clear(){},async create(){}};
  api.runtime = {connectNative:()=>peer,onStartup:event(),onInstalled:event(),onMessage:event()};
  api.storage = {local:{async get(){ return {}; }},session:{
    async get(){ return session; },async set(data){ Object.assign(session,data); },async remove(){}
  }};
  startFirefoxBridge(api);
  await tick();
  t.after(async()=>{ peer.onDisconnect.send(); await tick(); });
  const pulse = async expected=>{
    const count = replies.length;
    peer.onMessage.send({enabled:false,claude:true});
    await tick();
    assert.equal(replies.length,count+1);
    assert.deepEqual(replies.at(-1),{state:'off',claude:expected});
    assert.deepEqual(session,{desktopShield:'off',desktopClaude:expected});
  };
  await pulse('on');
  rules.delete(claudeRuleID);
  await pulse('blocked');
  await pulse('blocked');
  assert.equal(writes.length,1);
});
