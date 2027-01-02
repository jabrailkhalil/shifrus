import assert from 'node:assert/strict';
import test from 'node:test';
import {createVpnClock} from '../src/vpn-clock.js';

function demo(firefox=false) {
  const local={},session={},alarms=new Map(),calls=[],pages=[];
  const storage=data=>({async get(){return data},async set(values){Object.assign(data,values)},async remove(key){delete data[key]}});
  const event=()=>({addListener(f){this.fire=f}});
  let allowed=true;
  const api={storage:{local:storage(local),session:storage(session)},
    permissions:{onRemoved:event(),async contains(g){
      assert.equal(!!g.data_collection,firefox);
      if(firefox)assert.deepEqual(g.data_collection,['locationInfo']);
      return allowed;
    }},
    runtime:{getBrowserInfo:firefox?()=>{}:null},
    alarms:{onAlarm:event(),async get(key){return alarms.get(key)},async clear(key){alarms.delete(key)},
      async create(key,value){alarms.set(key,value)}},
    tabs:{async query(){return [
      {id:1,url:'https://secret.example/a?b=1'},{id:2,url:'http://local.test'},
      {id:3,url:'about:settings'},{id:4,url:'https://private.example',incognito:true}
    ]}}
  };
  const load=(lookup=async()=> 'Asia/Tokyo')=>createVpnClock(api,async(id,value)=>pages.push([id,value]),
    async(...args)=>{calls.push(args);return lookup(...args)});
  return {local,session,alarms,api,calls,pages,load,deny(){allowed=false}};
}
test('manual profile survives worker restart, network withdrawal and pause without IP checks',async()=>{
  const {load,api,local,alarms,calls,pages,deny}=demo(true);
  const first=load();
  deny();
  await assert.rejects(first.select('not/a/zone'),/invalid/);
  await first.select('Asia/Almaty');
  assert.deepEqual(pages,[[1,'Asia/Almaty'],[2,'Asia/Almaty']]);
  await first.stopChecks();
  await api.permissions.onRemoved.fire({data_collection:['locationInfo']});
  const next=load();
  assert.equal((await next.start()).zone,'Asia/Almaty');
  await next.page(9);
  assert.deepEqual(pages.at(-1),[9,'Asia/Almaty']);
  await next.set(false,true);
  assert.equal(next.zone(),null);
  assert.equal((await next.start()).enabled,false);
  assert.equal((await next.start(true)).manual,true);
  assert.equal(calls.length,0);
  assert.equal(alarms.size,0);
  await next.set(false);
  assert.deepEqual(local,{});
});
test('pinning invalidates an in-flight lookup, automatic mode can be restored',async()=>{
  const {load,alarms,pages}=demo();
  let release;
  const clock=load(()=>new Promise(r=>{release=r}));
  const pending=clock.set(true);
  while(!release)await new Promise(r=>setImmediate(r));
  const pin=clock.select('Asia/Almaty');
  release('Europe/Moscow');
  await Promise.all([pending,pin]);
  assert.equal(clock.zone(),'Asia/Almaty');
  assert.equal(alarms.size,0);
  assert.ok(pages.every(([,z])=>z==='Asia/Almaty'));
  const next=load();
  await next.start();
  assert.equal((await next.set(true)).zone,'Asia/Tokyo');
  assert.equal(alarms.size,1);
});
for(const firefox of [true,false])test((firefox?'Firefox':'Chromium')+' shares one lookup across normal tabs and worker wakeups',async()=>{
  const {load,api,session,local,alarms,calls,pages}=demo(firefox);
  const clock=load();
  await clock.start();
  await clock.page(1);
  assert.equal(calls.length,0);
  await clock.set(true);
  assert.deepEqual(pages,[[1,'Asia/Tokyo'],[2,'Asia/Tokyo']]);
  assert.deepEqual(local,{shifrusVpnClock:true});
  assert.equal(calls[0].length,1);
  assert.ok(calls[0][0] instanceof AbortSignal);
  assert.doesNotMatch(JSON.stringify(session),/secret|local.test/);
  assert.deepEqual([...alarms.values()],[{delayInMinutes:1}]);
  const restarted=load(async()=> 'Europe/Paris');
  await restarted.start();
  await restarted.page(5);
  assert.equal(calls.length,1);
  assert.deepEqual(pages.at(-1),[5,'Asia/Tokyo']);
  await restarted.refresh(true);
  assert.equal(restarted.zone(),'Europe/Paris');
  await api.permissions.onRemoved.fire({data_collection:['locationInfo']});
  assert.equal(alarms.size,0);
  assert.deepEqual(local,{});
  assert.deepEqual(pages.slice(-2),[[1,null],[2,null]]);
});
test('VPN lookup cancellation cannot restore an obsolete zone',async()=>{
  const {load,pages,alarms}=demo();
  let finish,started;
  const running=new Promise(resolve=>{started=resolve});
  const clock=load(signal=>new Promise(resolve=>{finish=resolve;started(signal)}));
  const work=clock.set(true);
  const signal=await running;
  const stop=clock.set(false);
  assert.ok(signal.aborted);
  finish('Europe/Rome');
  await Promise.all([stop,work]);
  assert.ok(!pages.some(([,value])=>value));
  assert.equal(alarms.size,0);
});
test('Quit pauses automatic lookup until a fresh connection. Failure clears stale page time.',async()=>{
  const {load,calls,pages,deny}=demo(true);
  const clock=load();
  await clock.set(true);
  await clock.set(false,true);
  let fail=false;
  const next=load(async()=>{if(fail)throw Error('offline');return 'Asia/Tokyo'});
  await next.start();
  assert.equal(calls.length,1);
  await next.start(true);
  assert.equal(calls.length,2);
  fail=true;
  assert.equal((await next.refresh(true)).zone,null);
  assert.deepEqual(pages.slice(-2),[[1,null],[2,null]]);
  deny();
  await assert.rejects(next.set(true),/permission/);
  await next.refresh(true);
  assert.equal((await next.status()).enabled,false);
  assert.equal(calls.length,3);
});

test('Manual refresh retries a previously missed tab even if the IP zone is unchanged',async()=>{
  const {load,pages}=demo(true);
  const clock=load();
  await clock.set(true);
  pages.length=0;
  await clock.refresh();
  assert.deepEqual(pages,[]);
  await clock.refresh(true);
  assert.deepEqual(pages,[[1,'Asia/Tokyo'],[2,'Asia/Tokyo']]);
});
