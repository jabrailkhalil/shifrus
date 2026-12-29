import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import vm from "node:vm";

const script=readFileSync(new URL("./web/session.js",import.meta.url),"utf8");
const origin="http://127.0.0.1:4321", ticket="a".repeat(64), secret="b".repeat(64);
function panel(hash){
  const calls=[], replaced=[];
  const context={
    URL,Headers,AbortSignal,AbortController,location:{origin,hash},
    history:{replaceState:(_s,_t,path)=>replaced.push(path)},
    document:{addEventListener(){}},window:{addEventListener(){}},
    fetch:async(path,options)=>{
      calls.push({path,options});
      return {ok:true,status:200,json:async()=>({token:secret})};
    }
  };
  const request=vm.runInNewContext(script+"\npanelFetch",context);
  return {calls,replaced,request};
}
test("a plain visit issues no requests and grants no control",async()=>{
  for (const hash of ["","#panel","#open=bad"]) {
    const {calls,request}=panel(hash);
    await assert.rejects(request("/api/state"));
    assert.deepEqual(calls,[]);
  }
});
test("exchange once, scrub history, bind requests to this panel and omit cookies",async()=>{
  for(const name of ["open","panel"]){
    const {calls,replaced,request}=panel("#"+name+"="+ticket);
    assert.deepEqual(replaced,[name==="panel"?"/#panel":"/"]);
    await Promise.all([request("/api/state"),request("/api/events",{credentials:"include",redirect:"follow"})]);
    assert.equal(calls.length,3);
    assert.equal(calls[0].options.headers["X-Panel-Invite"],ticket);
    assert.equal(calls[0].path,"/api/panel-session");
    for (const {path,options} of calls){
      assert.ok(!path.includes(secret)&&!path.includes(ticket));
      assert.equal(options.credentials,"omit");
      assert.equal(options.redirect,"error");
      assert.equal(options.cache,"no-store");
      if(path.includes(origin))assert.equal(options.headers.get("X-App-Token"),secret);
    }
    for (const path of ["https://example.test/api/state","//127.0.0.1:4322/api/state","/index.html"])
      await assert.rejects(request(path));
    assert.equal(calls.length,3);
  }
});

test("hide stale results on disconnect and never revive a closed session",()=>{
  let note;
  const main={inert:false}, dataset={};
  const document={documentElement:{dataset},addEventListener(){},
    querySelector:key=>key==="main"?main:note,
    createElement:()=>({setAttribute(){},remove(){note=undefined}}),
    body:{append:node=>{note=node}}};
  const update=vm.runInNewContext(script+"\nsetPanelConnectivity",{
    location:{hash:""},document,window:{addEventListener(){}},navigator:{language:"en"}
  });
  update("offline");
  assert.equal(main.inert,true);
  assert.match(note.textContent,/unknown/);
  update("connected");
  assert.equal(main.inert,false);
  assert.equal(note,undefined);
  update("closed");
  update("connected");
  assert.equal(dataset.session,"closed");
  assert.equal(main.inert,true);
  assert.match(note.textContent,/reopen/);
});
