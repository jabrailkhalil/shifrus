import test from "node:test";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import vm from "node:vm";

// Run both real dashboard scripts without a browser, network or native host.
function panel(){
  const elements=new Map();
  const element=()=>({setAttribute(){},append(){},after(){},querySelector(){return {};},
    classList:{toggle(name,value){this[name]=value;},remove(){}}});
  const el=id=>{
    if(!elements.has(id))elements.set(id,element());
    return elements.get(id);
  };
  const context=vm.createContext({
    el,word:en=>en,osWord:en=>en,pcBtn:element,pcText:element,onMac:false,
    document:{createElement:element},window:{addEventListener(){}},location:{hash:""},errors:{network:"Offline"},
    prepare:{...element(),dataset:{format:"firefox"}},pathField:{value:""},
    familyOf:b=>b.id,state:{hasBasic:true,view:"setup",data:{browsers:[{id:"firefox"}]}}
  });
  for(const name of ["current","basic"]){
    vm.runInContext(readFileSync(new URL("./web/"+name+".js",import.meta.url),"utf8"),context);
  }
  return (link={},settings={})=>{
    context.link={registered:true,connected:true,state:"on",claude:"on",...link};
    context.settings={enabled:true,items:[],excluded:[],...settings};
    vm.runInContext("linkState=link; basicData=settings; renderLinkSetup()",context);
    return {
      title:context.basicStatus(context.settings)[0],
      cookie:vm.runInContext("bridgeOn()",context),
      linked:el("bridgeNote").classList.linked
    };
  };
}

test("Firefox requires current, consistent confirmation before showing protection",()=>{
  const status=panel();
  assert.deepEqual(status(),{title:"Protection on",cookie:true,linked:true});
  for(const link of [{mixed:true},{connected:false},{registered:false},{stale:true},
    {state:"off"},{state:"blocked"},{state:""},{error:"network"}]){
    const result=status(link);
    assert.notEqual(result.title,"Protection on");
    assert.equal(result.cookie,false);
    assert.equal(result.linked,false);
  }
  assert.deepEqual(status({},{enabled:false}),{title:"Protection off",cookie:false,linked:false});
});

test("A legacy cookie ACK never confirms the optional Firefox filter",()=>{
  const status=panel();
  assert.deepEqual(status({claude:""}),{title:"Firefox not confirmed",cookie:true,linked:false});
  assert.deepEqual(status({claude:""},{excluded:["claude"]}),{title:"Protection on",cookie:true,linked:true});
  assert.equal(status({},{excluded:["browser"]}).cookie,false);
  assert.equal(status({},{excluded:["browser","claude"]}).linked,false);
});
