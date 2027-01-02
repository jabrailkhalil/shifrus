import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import test from 'node:test';
import {setImmediate as tick} from 'node:timers/promises';

// Use the real IDs, radio default and initial visibility from the shipped HTML.
// Only implement the DOM operations used by this popup, without a WebView.
const html = readFileSync(new URL('../src/popup.html',import.meta.url),'utf8');
function popupDOM() {
  const elements = new Map();
  for (const [tag,id] of html.matchAll(/<\w+\b[^>]*\bid="([^"]+)"[^>]*>/g)) {
    assert.ok(!elements.has(id),'duplicate popup ID '+id);
    const listeners = new Map(), attrs = new Map(), classes = new Set();
    elements.set(id,{
      id, dataset:{}, textContent:'', value:'',
      checked:/\schecked\b/.test(tag), hidden:/\shidden\b/.test(tag), disabled:/\sdisabled\b/.test(tag),
      classList:{
        toggle(key,on) { if (on) classes.add(key); else classes.delete(key); },
        contains:key=>classes.has(key)
      },
      setAttribute(key,value){ attrs.set(key,String(value)); },
      getAttribute:key=>attrs.get(key),
      add(option){ if (!this.value) this.value = option.value; },
      addEventListener(type,listener){ listeners.set(type,listener); },
      async dispatch(type,target=this){
        assert.ok(!this.hidden && !this.disabled,'unavailable control '+id);
        assert.ok(listeners.has(type),'missing '+type+' handler on '+id);
        let prevented = false;
        await listeners.get(type)({target,preventDefault(){ prevented=true; }});
        if (type === 'submit') assert.ok(prevented,'native form submission must be suppressed');
        await tick();
      }
    });
  }
  const get = id=>{
    assert.ok(elements.has(id),'missing popup element '+id);
    return elements.get(id);
  };
  const initial = html.match(/<input[^>]*name="mode"[^>]*value="([^"]+)"[^>]*\schecked\b/);
  get('form').elements = {mode:{name:'mode',value:initial[1]}};
  return get;
}

async function openPopup(t,{os,internal=false,firefox=false,tabFilters=false,desktop='offline',granted=false}={}) {
  const get = popupDOM(), messages = [], grants = [], external = [];
  const id = 7, origin = 'https://www.microsoft.com';
  const tab = {id,active:true,url:internal?'about:debugging':origin+'/private-path?opaque-query#fragment'};
  const session = {desktopShield:desktop}, rules = new Map(), writes = [];
  const control = {failRead:false,failMessage:false,allow:false,ads:{
    enabled:false,sources:['easy','ru'],site:true,paused:'',pauses:0
  }};
  const base = (firefox?'moz':'chrome')+'-extension://test/';
  const asset = base+'aliases.dat';
  t.mock.method(globalThis,'fetch',async url=>{
    if (url === asset) return new Response(readFileSync(new URL('../src/aliases.dat',import.meta.url)));
    external.push(url);
    throw Error('network unavailable');
  });
  t.mock.method(globalThis,'setInterval',()=>0);
  t.mock.method(globalThis,'clearInterval',()=>{});
  let filterCommand;
  let profile=false;
  const api = {
    i18n:{getUILanguage:()=>firefox?'ru':'en'},
    runtime:{
      getURL:name=>base+name,
      async sendMessage(message) {
        messages.push(structuredClone(message));
        if (message.action==='vpnStatus') return {state:{enabled:true,zone:'Asia/Tokyo'}};
        if (message.action==='shieldStatus'||message.action==='shieldSet') {
          if (control.failMessage) throw Error('unavailable');
          if (message.action==='shieldSet') profile=message.enabled;
          return {state:{local:profile,desktop:desktop==='on',active:profile||desktop==='on',ok:true}};
        }
        if (message.action==='fingerprint') return {state:{active:profile,locked:profile,covered:profile}};
        if(message.action==='stopNetworkClock'){
          if(control.failMessage)return {error:'permission'};
          granted=false;
          return {stopped:true};
        }
        if (message.action.startsWith('ads')) {
          if (control.failMessage) throw Error('unavailable');
          const ads=control.ads;
          if (message.action==='adsSet') {
            ads.enabled=message.enabled;
            ads.sources=message.sources;
          }
          if (message.action==='adsSite' || message.action==='adsClear') {
            ads.paused=message.pause?'www.microsoft.com':'';
            ads.pauses=Number(!!ads.paused);
          }
          return {state:structuredClone(ads)};
        }
        if (message.action === 'desktopStatus') return {desktop,claude:'off'};
        if (message.action === 'read') return {state:session['clock:7'] ?? null};
        if (message.action === 'zone') {
          if (control.failMessage) {
            delete session['clock:7'];
            return {error:'calendar'};
          }
          return {state:session['clock:7']={mode:'zone',origin,zone:message.zone,offset:0}};
        }
        if (message.action === 'vpn' && control.singleZone && !message.repeat) {
          return {state:session['clock:7']={mode:'zone',origin,zone:control.singleZone,offset:0}};
        }
        if (message.action === 'vpn') return {state:{mode:'vpn',offline:true,reason:'desktop'}};
        if (control.failMessage) throw Error('worker disconnected');
        if (filterCommand) return {state:await filterCommand(message)};
        return {state:{external:false,aliases:false,paused:false}};
      }
    },
    permissions:{
      async contains(){return granted;},
      async getAll(){return {origins:granted?['https://get.geojs.io/*','https://ipwho.is/*']:[]};},
      async request(value){grants.push(structuredClone(value));return control.allow;}
    },
    tabs:{async query(){return [tab];},async get(){return tab;}},
    storage:{
      onChanged:{addListener(){}},
      session:{
        async get(key){return {[key]:structuredClone(session[key])};},
        async set(data){Object.assign(session,structuredClone(data));},
        async remove(key){delete session[key];}
      }
    },
    declarativeNetRequest:{
      async getSessionRules(query){
        if (control.failRead) throw Error('browser status unavailable');
        return structuredClone([...rules.values()].filter(r=>!query || query.ruleIds.includes(r.id)));
      },
      async updateSessionRules({removeRuleIds,addRules}){
        writes.push({removed:removeRuleIds,added:addRules.map(r=>r.id)});
        for (const n of removeRuleIds) rules.delete(n);
        for (const r of addRules) rules.set(r.id,structuredClone(r));
      },
      async getMatchedRules(){return {rulesMatchedInfo:[]};}
    }
  };
  if (firefox) {
    api.runtime.getBrowserInfo = async()=>({name:'Firefox'});
    api.runtime.getPlatformInfo = async()=>({os:'mac'});
  }
  if(os){
    api.runtime.getPlatformInfo=async()=>({os});
    api.runtime.getManifest=()=>({optional_permissions:['nativeMessaging']});
  }
  if(internal){
    api.runtime.getManifest=()=>({permissions:['<all_urls>']});
    globalThis.window={addEventListener(){}};
    t.after(()=>{delete globalThis.window;});
  }
  const name = firefox?'browser':'chrome';
  globalThis[name] = api;
  globalThis.document = {documentElement:{},getElementById:get};
  globalThis.Option = class {constructor(label,value){this.value=value;}};
  t.after(()=>{delete globalThis[name];delete globalThis.document;delete globalThis.Option;});
  if (tabFilters) {
    const filters = await import('../src/privacy.js?popup='+encodeURIComponent(t.name));
    filterCommand = filters.filterCommand;
    await filters.setFilter(id,origin,true,true);
  }
  await import('../src/popup.js?fixture='+encodeURIComponent(t.name));
  await tick();
  assert.equal(get('form').hidden,internal);
  assert.equal(get('tools').disabled,internal);
  assert.equal(get('host').textContent,internal?'Shifrus':'www.microsoft.com');
  t.after(()=>{
    assert.deepEqual(external,[]);
    assert.doesNotMatch(JSON.stringify(messages),/private-path|opaque-query|fragment/);
  });
  const click = key=>get(key).dispatch('click');
  const mode = async value=>{
    const choice = get('form').elements.mode;
    choice.value = value;
    await get('form').dispatch('change',choice);
  };
  return {get,click,mode,messages,grants,control,writes,rules,session,tab};
}

test('copy is rechecked on click and a selected fallback link is forgotten on leaving protection',async t=>{
  const {tab,get,click}=await openPopup(t);
  const field=get('copyFallback');
  field.focus=field.select=()=>{};
  await click('privacyView');
  assert.equal(get('copyLink').disabled,false);
  tab.url='https://www.microsoft.com/?next=https%3A%2F%2Fexample.test%2F%3Ftoken%3Ddemo';
  await click('copyLink');
  assert.equal(get('copyLink').disabled,true);
  assert.equal(field.value,'');
  tab.url='https://www.microsoft.com/doc?utm_medium=ads';
  await click('timeView');
  await click('privacyView');
  await click('copyLink');
  assert.equal(field.value,'https://www.microsoft.com/doc');
  await click('adsView');
  assert.equal(field.value,'');
  assert.equal(field.hidden,true);
});

test('The first screen toggles the profile in one click without a page address or new grants',async t=>{
  const {get,click,messages,grants,control}=await openPopup(t);
  const mode=()=>get('quickPanel').dataset.mode;
  assert.equal(mode(),'off');
  await click('quickShield');
  assert.equal(mode(),'on');
  assert.equal(get('quickShield').getAttribute('aria-pressed'),'true');
  control.failMessage=true;
  await click('quickShield');
  assert.equal(mode(),'error');
  assert.equal(get('quickShield').getAttribute('aria-pressed'),'mixed');
  control.failMessage=false;
  await click('quickShield');
  assert.equal(mode(),'on');
  await click('quickShield');
  assert.equal(mode(),'off');
  assert.deepEqual(messages.filter(m=>m.action==='shieldSet'),[true,false,false].map(enabled=>({action:'shieldSet',enabled})));
  assert.deepEqual(grants,[]);
});

test('The popup explains a desktop-only shield and does not let a tab release it',async t=>{
  const {get}=await openPopup(t,{firefox:true,desktop:'on'});
  assert.equal(get('quickPanel').dataset.mode,'on');
  assert.ok(get('quickShield').disabled);
  assert.match(get('quickHint').textContent,/Шифрус/);
  assert.doesNotMatch(get('quickHint').textContent,/Windows/);
});

test('revocation needs a click but no page details, stays retryable after a failure',async t=>{
  const {get,click,control,messages,grants}=await openPopup(t,{granted:true});
  assert.equal(get('stopNetwork').hidden,false);
  assert.ok(messages.every(m=>m.action!=='stopNetworkClock'));
  await click('adsView');
  assert.equal(get('stopNetwork').hidden,true);
  await click('timeView');
  control.failMessage=true;
  await click('stopNetwork');
  assert.equal(get('stopNetwork').hidden,false);
  assert.match(get('status').textContent,/Could not confirm/);
  control.failMessage=false;
  await click('stopNetwork');
  assert.equal(get('stopNetwork').hidden,true);
  assert.deepEqual(messages.at(-1),{action:'stopNetworkClock'});
  assert.match(get('status').textContent,/IP checks off/);
  assert.deepEqual(grants,[]);
});

test('ad controls choose sources, pause independently and never report stale success',async t=>{
  const {get,control,messages,click,grants}=await openPopup(t,{firefox:true});
  const set=async(id,value)=>{
    get(id).checked=value;
    await get(id).dispatch('change');
  };
  await click('adsView');
  assert.equal(get('timePanel').hidden,true);
  assert.equal(get('protection').hidden,true);
  assert.equal(get('adsPanel').hidden,false);
  assert.equal(get('adEnabled').checked,false);
  assert.equal(get('adSite').hidden,true);
  await set('adEasy',false);
  assert.deepEqual(control.ads.sources,['ru']);
  await set('adRu',false);
  assert.equal(get('adRu').checked,true);
  assert.equal(get('adError').hidden,false);
  await set('adEnabled',true);
  assert.equal(get('adsView').classList.contains('enabled'),true);
  await click('adSite');
  assert.equal(get('adsView').classList.contains('enabled'),false);
  assert.match(get('adStatus').textContent,/www\.microsoft\.com/);
  await click('adClear');
  assert.equal(get('adClear').hidden,true);
  control.failMessage=true;
  await set('adEnabled',false);
  assert.equal(get('adsView').classList.contains('enabled'),false);
  assert.equal(get('adEnabled').disabled,true);
  control.failMessage=false;
  await click('adRetry');
  assert.equal(get('adEnabled').checked,true);
  await click('timeView');
  assert.equal(get('adsPanel').hidden,true);
  assert.deepEqual(grants,[]);
  assert.ok(!messages.some(m=>['vpn','filter','pause','reset'].includes(m.action)));
});

test('one IP choice returns to the manual zone picker and a second submit stays local',async t=>{
  const {get,mode,control,messages}=await openPopup(t);
  assert.equal(get('repeatChoice').hidden,true);
  await mode('vpn');
  assert.equal(get('repeatChoice').hidden,false);
  assert.equal(get('repeatIP').checked,false);
  assert.match(get('note').textContent,/GeoJS/);
  control.singleZone='Etc/GMT+3';
  await get('form').dispatch('submit');
  assert.equal(messages.at(-1).repeat,false);
  assert.equal(get('form').elements.mode.value,'zone');
  assert.equal(get('zone').value,control.singleZone);
  assert.equal(get('repeatChoice').hidden,true);
  assert.match(get('status').textContent,/No further IP checks/);
  await get('form').dispatch('submit');
  assert.equal(messages.at(-1).action,'zone');
  assert.equal(messages.filter(m=>m.action==='vpn').length,1);
});

test('popup drops the previous calendar and badge after a failed clock change',async t=>{
  const {get,control,messages}=await openPopup(t);
  get('zone').value='Pacific/Kiritimati';
  await get('form').dispatch('submit');
  assert.match(get('detail').textContent,/Pacific\/Kiritimati/);
  assert.equal(get('reset').hidden,false);
  assert.equal(get('zoneCheck').hidden,false);
  control.failMessage=true;
  get('zone').value='Asia/Tokyo';
  await get('form').dispatch('submit');
  assert.equal(messages.at(-1).action,'read');
  assert.equal(get('zoneCheck').hidden,true);
  assert.equal(get('reset').hidden,true);
  assert.ok(get('detail').textContent.endsWith(Intl.DateTimeFormat().resolvedOptions().timeZone));
  assert.match(get('status').textContent,/verify the date and time/);
});

test('Popup withdraws stale protection and requires explicit restore or clear',async t=>{
  const {get,click,mode,writes,rules,session,messages,grants} = await openPopup(t,{tabFilters:true});
  const view = get('privacyView');
  assert.equal(view.classList.contains('enabled'),true);
  assert.equal(get('shield').checked && get('alias').checked,true);
  rules.clear();
  await click('privacyView');
  assert.equal(get('protection').hidden,false);
  assert.equal(view.classList.contains('enabled'),false);
  assert.equal(view.getAttribute('aria-label'),view.textContent);
  assert.equal(get('summaryValue').textContent,'Unverified');
  assert.equal(get('pause').textContent,'Restore');
  assert.equal(get('clearFilters').hidden,false);
  for (const key of ['shield','alias']) {
    assert.equal(get(key).checked,false);
    assert.equal(get(key).disabled,true);
  }
  assert.equal(writes.length,1);
  await click('pause');
  assert.equal(messages.at(-1).action,'resume');
  assert.equal(rules.size,2);
  assert.equal(view.classList.contains('enabled'),true);
  assert.equal(get('clearFilters').hidden,true);

  // Keep the remaining rule visible but never badge partial protection.
  rules.delete(session['filter:7'].ids[0]);
  await click('updateStats');
  assert.equal(get('shield').checked,false);
  assert.equal(get('alias').checked,true);
  assert.equal(view.classList.contains('enabled'),false);
  await click('clearFilters');
  assert.deepEqual(messages.at(-1),{id:7,origin:'https://www.microsoft.com',action:'filter',external:false,aliases:false});
  assert.equal(rules.size,0);
  assert.equal(session['filter:7'],undefined);
  assert.equal(get('summaryValue').textContent,'Off');
  assert.equal(get('shield').disabled,false);
  assert.equal(get('alias').disabled,false);
  await click('timeView');
  await mode('vpn');
  assert.equal(get('routeChoice').hidden,true);
  assert.deepEqual(grants,[]);
  assert.ok(!messages.some(m=>m.action==='vpn'));
});

test('A failed DNR read or disconnected worker never leaves old checkmarks on',async t=>{
  const {get,click,control,writes} = await openPopup(t,{tabFilters:true});
  await click('privacyView');
  for (const failure of ['failRead','failMessage']) {
    assert.equal(get('shield').checked && get('alias').checked,true);
    control[failure] = true;
    await click('updateStats');
    assert.equal(get('shield').checked,false);
    assert.equal(get('alias').checked,false);
    assert.equal(get('privacyView').classList.contains('enabled'),false);
    assert.equal(get('summaryValue').textContent,'Unverified');
    assert.match(get('scope').textContent,/unavailable/);
    control[failure] = false;
    await click('updateStats');
    assert.equal(get('privacyView').classList.contains('enabled'),true);
  }
  assert.equal(writes.length,1);
});

test('Firefox on macOS shows route comparison only for IP time and asks on explicit submit',async t=>{
  const {get,mode,control,messages,grants} = await openPopup(t,{firefox:true,desktop:'on',granted:true});
  const route = get('routeCheck');
  assert.equal(get('form').elements.mode.value,'zone');
  assert.equal(get('routeChoice').hidden,true);
  await mode('manual');
  assert.equal(get('routeChoice').hidden,true);
  await mode('vpn');
  assert.equal(get('routeChoice').hidden,false);
  assert.equal(route.checked,false);
  assert.match(get('routeText').textContent,/маршрут/);
  route.checked = true;
  await route.dispatch('change');
  assert.deepEqual(grants,[]);
  assert.deepEqual(messages.map(m=>m.action),['desktopStatus','shieldStatus','read','privacy']);
  assert.deepEqual(messages[0],{action:'desktopStatus'});
  await get('form').dispatch('submit');
  assert.deepEqual(grants,[{origins:['https://get.geojs.io/*','https://ipwho.is/*'],
    data_collection:['locationInfo','browsingActivity']}]);
  assert.ok(!messages.some(m=>m.action==='vpn'),'denied consent must stop the clock request');
  assert.equal(get('status').hidden,false);
  route.checked = false;
  await route.dispatch('change');
  control.allow = true;
  await get('form').dispatch('submit');
  assert.deepEqual(grants[1].data_collection,['locationInfo']);
  assert.deepEqual(grants[1].origins,['https://get.geojs.io/*']);
  assert.equal(messages.at(-1).repeat,false);
  assert.equal(messages.at(-1).action,'vpn');
  assert.equal(messages.at(-1).verify,false);
  assert.equal(messages.filter(m=>m.action==='vpn').length,1);
  get('repeatIP').checked=true;
  await get('repeatIP').dispatch('change');
  route.checked = true;
  await route.dispatch('change');
  await get('form').dispatch('submit');
  assert.deepEqual(grants[2].data_collection,['locationInfo','browsingActivity']);
  assert.equal(messages.at(-1).verify,true);
  assert.equal(messages.at(-1).repeat,true);
  assert.deepEqual(grants[2].origins,['https://get.geojs.io/*','https://ipwho.is/*']);
  assert.equal(messages.filter(m=>m.action==='vpn').length,2);
});

for(const os of ['mac','win','linux']){
  test('Chromium desktop link availability on '+os,async t=>{
    const {get,grants}=await openPopup(t,{os});
    assert.equal(get('desktopShield').hidden,os==='linux');
    assert.deepEqual(grants,[]);
  });
}

test('Firefox internal pages retain profile controls without requesting a site or switching to ads',async t=>{
  const {get,click,messages}=await openPopup(t,{firefox:true,internal:true});
  assert.equal(get('timeView').hidden,false);
  assert.equal(get('timePanel').hidden,false);
  assert.equal(get('filters').hidden,true);
  assert.equal(get('clock').hidden,true);
  assert.match(get('vpnStatus').textContent,/Asia\/Tokyo/);
  await click('privacyView');
  assert.ok(!get('protection').hidden);
  await click('timeView');
  assert.equal(get('timePanel').hidden,false);
  assert.ok(!messages.some(m=>m.id!==undefined));
});
