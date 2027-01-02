import assert from 'node:assert/strict';
import test from 'node:test';
import {filterPacks} from '../src/filter-packs.js';

for(const firefox of [true,false]){
  test((firefox?'Firefox':'Chromium')+' pack changes keep custom lists and previous selections',async()=>{
    const active=['user-filters','https://example.org/user-list','easylist'];
    let selected=[...active],writes=0;
    const {packs,read,change}=filterPacks({runtime:{
      getBrowserInfo:firefox?()=>{}:undefined,
      async sendMessage(request){
        if(firefox)assert.equal(request.channel,'dashboard');
        const msg=firefox?request.msg:request;
        if(msg.what==='getEnabledRulesets')return [...selected];
        if(msg.what==='getLists'){
          const keys=new Set([...selected,...packs.map(([id])=>id)]);
          const available=Object.fromEntries([...keys].map(id=>[id,{off:!selected.includes(id)}]));
          return {available,current:available};
        }
        if(msg.what==='reloadAllFilters')return;
        assert.equal(msg.what,firefox?'applyFilterListSelection':'applyRulesets');
        writes++;
        selected=msg.toSelect??msg.enabledRulesets;
      }
    }},en=>en);
    await assert.rejects(change('easylist',false),/list/);
    assert.equal(writes,0);
    for(const [id] of packs){
      const state=await change(id,true);
      assert.deepEqual(state.selected,new Set([...active,id]));
      // Selecting a remote list does not certify that its entries have loaded.
      assert.equal(state.loaded.has(id),!firefox);
      await change(id,false);
      assert.deepEqual((await read()).selected,new Set(active));
    }
    assert.equal(writes,8);
  });
}

test('Never report a new pack when the engine rejects a change',async()=>{
  const {change}=filterPacks({runtime:{sendMessage:async()=>['easylist']}},en=>en);
  await assert.rejects(change('rus-1',true),/unconfirmed/);
});
