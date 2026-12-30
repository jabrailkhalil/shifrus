import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import {setImmediate as tick} from "node:timers/promises";
import test from "node:test";
import vm from "node:vm";

// Exercise the real Tools and Shield handlers. No server, Safari or system settings.
function panel(onMac,ru=false,handler){
  const nodes=new Map(), calls=[];
  function element(){
    return {
      children:[],parentElement:{},classList:{toggle(){}},
      set id(key){nodes.set(key,this);},
      setAttribute(){},toggleAttribute(){},focus(){},after(){},
      append(...items){this.children.push(...items);},
      replaceChildren(){this.children=[];},
      addEventListener(name,fn){this["on"+name]=fn;},
      querySelector(){return {};},
      get text(){return [this.textContent,...this.children.map(c=>c.text)].join(" ");}
    };
  }
  const file=name=>readFileSync(new URL("./web/"+name,import.meta.url),"utf8");
  for(const [,id] of file("index.html").matchAll(/\bid="([^"]+)"/g))element().id=id;
  const el=id=>nodes.get(id);
  const word=(en,russian)=>ru?russian:en;
  const context=vm.createContext({
    el,word,onMac,osWord:word,state:{hasBasic:true,view:"privacy",data:{}},
    window:{webkit:{messageHandlers:{safariBlockers:handler}},addEventListener(name,fn){this["on"+name]=fn;}},
    clearIsolationScreens(){},installDomainPaste(){},
    document:{body:element(),createElement:element,createElementNS:element,
      activeElement:{matches:()=>false},addEventListener(){}},
    async panelFetch(path,options){
      calls.push({path,options:structuredClone(options)});
      return {ok:true};
    },
    async readJSONSafe(){return {rules:[],active:[],selected:[]};}
  });
  for(const script of ["pc.js","shield.js"])vm.runInContext(file(script),context);
  context.showPrivacy("hub");
  return {el,calls,window:context.window,show:context.showPrivacy};
}

test("Safari is absent from Windows tools",()=>{
  const {el,calls}=panel(false);
  assert.equal(el("navSafari"),undefined);
  assert.equal(el("privacySafari"),undefined);
  assert.deepEqual(calls,[]);
});

test("Safari reports four independent states, refreshes on return and opens settings only on click",async()=>{
  const messages=[];
  let answer={easy:"on",ru:"off",privacy:"on",away:"off"};
  const {el,calls,window}=panel(true,true,{async postMessage(method){
    messages.push(method);
    return method==="settings"?true:answer;
  }});
  window.onfocus();
  assert.deepEqual(messages,[]);
  el("navSafari").onclick();
  await tick();
  assert.equal(el("safari-easy").textContent,"Включён");
  assert.equal(el("safari-ru").textContent,"Выключен");
  assert.equal(el("safari-privacy").textContent,"Включён");
  assert.equal(el("safari-away").textContent,"Выключен");
  await el("safariOpen").onclick();
  answer={ru:"on"};
  window.onfocus();
  await tick();
  assert.equal(el("safari-easy").textContent,"Нет данных");
  assert.equal(el("safari-ru").textContent,"Включён");
  assert.equal(el("safari-privacy").textContent,"Нет данных");
  assert.equal(el("safari-away").textContent,"Нет данных");
  assert.deepEqual(messages,["status","settings","status"]);
  assert.deepEqual(calls,[]);
});

test("Safari discards stale state, rejects malformed flags and never treats an error as enabled",async()=>{
  let old;
  const queue=[new Promise(resolve=>{old=resolve}),{easy:true,ru:"off"},null];
  const {el,calls,show}=panel(true,false,{async postMessage(){
    const reply=queue.shift();
    if(!reply)throw Error();
    return reply;
  }});
  show("Safari");
  show("hub");
  show("Safari");
  await tick();
  old({easy:"on",ru:"on"});
  await tick();
  assert.equal(el("safari-easy").textContent,"Unknown");
  assert.equal(el("safari-ru").textContent,"Off");
  await el("safariCheck").onclick();
  assert.equal(el("safari-ru").textContent,"Unknown");
  assert.equal(el("safariCheck").disabled,false);
  assert.deepEqual(calls,[]);
});

test("Safari guidance is local, opening is explicit and the filter link only reads status",async()=>{
  for(const ru of [true,false]){
    const {el,calls}=panel(true,ru);
    el("navSafari").onclick();
    assert.equal(el("privacySafari").hidden,false);
    assert.equal(el("pcTitle").textContent,"Safari");
    assert.match(el("privacySafari").text,ru?/перекрёстного отслеживания/:/Prevent cross-site tracking/);
    assert.match(el("privacySafari").text,/hosts/);
    assert.match(el("privacySafari").text,ru?/не все запросы/:/doesn’t cover every request/);
    assert.deepEqual(calls,[]);
    await el("safariOpen").onclick();
    assert.deepEqual(calls,[{path:"/api/privacy/safari",options:{method:"POST"}}]);
    el("safariFilter").onclick();
    await tick();
    assert.equal(el("privacySafari").hidden,true);
    assert.equal(el("privacyShield").hidden,false);
    assert.match(el("shieldNote").text,/hosts/);
    assert.equal(calls[1].path,"/api/privacy/shield");
    assert.deepEqual(JSON.parse(calls[1].options.body),{action:"status"});
    await el("safariOpen").onclick();
    assert.equal(calls.length,2);
  }
});
