import test from "node:test";
import assert from "node:assert/strict";
import {readFileSync} from "node:fs";
import vm from "node:vm";

function fixture(onMac=true){
  const nodes=new Map(),copies=[],calls=[];
  function element(label="",cls=""){
    return {
      textContent:label,className:cls,dataset:{},children:[],
      classList:{toggle(){},remove(){}},setAttribute(){},append(){},after(){},
      querySelector(key){return key===".setupAddress"?this.children[1]:{};},
      replaceChildren(...items){this.children=items;}
    };
  }
  const el=id=>{
    if(!nodes.has(id))nodes.set(id,element());
    return nodes.get(id);
  };
  const prepare=element();
  const context=vm.createContext({
    el,word:en=>en,osWord:en=>en,pcBtn:element,pcText:element,onMac,prepare,pathField:{value:""},
    document:{createElement:element},window:{addEventListener(){}},location:{hash:""},
    navigator:{clipboard:{async writeText(value){copies.push(value);}}},
    clearTimeout(){},setTimeout(){},familyOf:b=>b.family,browserName:b=>b.family,
    macOptions:{},state:{hasBasic:true,view:"setup",data:{browsers:[]}},
    async panelFetch(path,options){calls.push([options.method,path]);return {ok:true};}
  });
  const read=name=>readFileSync(new URL("./web/"+name+".js",import.meta.url),"utf8");
  for(const name of ["current","basic"])vm.runInContext(read(name),context);
  const app=read("app");
  vm.runInContext(app.slice(app.indexOf("function setupFor("),app.indexOf("pathField.setAttribute(")),context);
  const reveal=vm.runInContext("revealPackage",context);
  function setup(family,dir=""){
    prepare.dataset.format=family.startsWith("firefox")?"firefox":"chromium";
    context.pathField.value=dir;
    context.setupFor({family});
    return el("step2").querySelector(".setupAddress");
  }
  return {context,calls,copies,setup,reveal,el};
}

test("Only fixed extension-manager addresses can be copied, with no background launch",async()=>{
  const {setup,copies,calls,el}=fixture();
  for(const [family,url] of Object.entries({
    edge:"edge://extensions",chrome:"chrome://extensions",chromium:"chrome://extensions",
    brave:"brave://extensions",vivaldi:"vivaldi://extensions",opera:"opera://extensions",operagx:"opera://extensions"
  })){
    const link=setup(family);
    assert.equal(link.textContent,url);
    await link.onclick();
    assert.equal(copies.at(-1),url);
    assert.equal(link,setup(family));
    assert.match(el("step3").textContent,/Block ads/);
    assert.match(el("zipHint").textContent,/preview/);
  }
  for(const family of ["arc","yandex","https://invalid.test"])assert.equal(setup(family),undefined);
  assert.deepEqual(calls,[]);
});

test("Finder and Explorer can only reveal verified items, with no paths in requests",async()=>{
  for(const onMac of [true,false]){
    const {setup,context,calls,reveal,el}=fixture(onMac);
    setup("edge");
    await reveal.onclick();
    assert.deepEqual(calls,[]);
    setup("edge","sensitive folder");
    assert.match(reveal.textContent,onMac?/Finder/:/Explorer/);
    await reveal.onclick();
    setup("firefox","another folder");
    assert.match(reveal.textContent,/ZIP/);
    assert.match(el("zipHint").textContent,/restarts/);
    await reveal.onclick();
    context.state.hasBasic=false;
    assert.equal(setup("firefox-esr","third folder").textContent,"about:debugging#/runtime/this-firefox");
    await reveal.onclick();
    context.state.view="home";
    await reveal.onclick();
    assert.deepEqual(calls,["chromium-folder","extension-folder","firefox-folder"].map(key=>["POST","/api/setup?"+key]));
  }
});
