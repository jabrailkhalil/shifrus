import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";

const context = {URL};
vm.runInNewContext(readFileSync(new URL("./web/domain-search.js", import.meta.url), "utf8"), context);
const rules = [{host:"m.pixels.test",group:"ads"},{host:"pixels.test",group:"measurement"},{host:"pixel.test",group:"ads"}];
const query = text => Array.from(context.domainMatches(rules,{measurement:"Счётчики сайтов",ads:"Ad networks"},text), row => row.host);
test("exact hostname outranks subdomain, URL keeps only the host", () => {
  assert.deepEqual(query("https://test@PIXELS.test./path?next=pixel.test#name"), ["pixels.test","m.pixels.test"]);
  assert.deepEqual(query(" //m.pixels.test/something "), ["m.pixels.test","pixels.test"]);
  assert.deepEqual(query("https://"), []);
});
test("group plus search terms, no regex or HTML interpretation", () => {
  assert.deepEqual(query("ads pixel"), ["pixel.test","m.pixels.test"]);
  assert.deepEqual(query("Счётч PIX"), ["pixels.test"]);
  assert.deepEqual(query("<img>"), []);
  assert.deepEqual(query(".*"), []);
  assert.equal(query("  ").length, rules.length);
});

test("user paste inserts the host only before the input event", () => {
  let onpaste;
  const events=[];
  context.Event=Event;
  const field={value:"old.test",maxLength:253,
    addEventListener(type,listener){assert.equal(type,"paste");onpaste=listener},
    dispatchEvent(event){events.push([event.type,this.value])}};
  context.installDomainPaste(field);
  for(const [text,host] of [
    ["https://name:password@EXAMPLE.test:443/callback?token=abcd#p","example.test"],
    ["//login.test/path","login.test"],["login.test?session=abc","login.test"],
    ["x@y.test","y.test"],["file:///private.txt",""],["https://",""],
    ["https://example.test\nhttps://second.test",""]
  ]){
    let blocked=false;
    onpaste({clipboardData:{getData:()=>text},preventDefault(){blocked=true}});
    assert.equal(blocked,true);
    assert.deepEqual(events.pop(),["input",host]);
  }
  assert.equal(context.pastedDomain("ads pixel"),null);
  assert.equal(context.pastedDomain("name.test"),null);
});
