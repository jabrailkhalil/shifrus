import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import vm from "node:vm";

const script=readFileSync(new URL("./web/routes.js",import.meta.url),"utf8");

test("choosing IP mode requires a local report and never opts into the split-route override",async()=>{
  for(const [report,expected] of [
    [{status:"service"},"service"],
    [{status:"service",target:"proxy"},"proxy"],
    [{status:"service",target:"direct"},"direct"],
    [{status:"service",split:true},null],
    [{status:"possible"},null], [{status:"unknown"},null], [null,null]
  ]){
    const inputs=new Map(), calls=[];
    const el=name=>{
      if(!inputs.has(name))inputs.set(name,{
        setAttribute(){},removeAttribute(){},addEventListener(){},replaceChildren(){}
      });
      return inputs.get(name);
    };
    const state={data:{},view:"modes",selectedBrowserId:"firefox"};
    vm.runInNewContext(script,{
      state,el,word:en=>en,render(){},setInterval(){},installDomainPaste(){},AbortSignal,
      window:{addEventListener(){}},document:{addEventListener(){}},
      changeView(view){state.view=view},
      panelFetch:async(path,options)=>{
        calls.push([path,JSON.parse(options.body)]);
        return {ok:!!report};
      },
      readJSONSafe:async()=>report
    });
    await el("syncIP").onclick();
    assert.deepEqual(calls,[["/api/routes",{browserId:"firefox"}]]);
    assert.equal(state.view,"home");
    assert.equal(state.syncIP,!!expected);
    assert.equal(state.privateMode,!expected);
    assert.equal(state.policy.expected,expected??undefined);
    assert.equal(state.policy.serviceOnly,undefined);
  }
});
