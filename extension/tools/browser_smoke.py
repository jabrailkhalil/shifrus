"""CI only. Exercise the shipped clock and DNR modules in temporary test extensions."""

import http.client
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import unquote
import json
import os
import re
import secrets
from pathlib import Path
import shutil
import socket
import subprocess
import sys
import tempfile
import time
import zipfile


ROOT = Path(__file__).resolve().parents[1]
PASS_TITLE = "Shifrus DNR PASS on/on/blocked/off/on/off"
FAIL_TITLE = "Shifrus DNR FAIL "
POPUP_PASS = "Shifrus AdBlock popup PASS"

# A second, clean installation with the production manifest, filter data,
# messaging and popup. Only the test launch hook and assertions are added.
POPUP = r"""
const api = globalThis.browser ?? globalThis.chrome;
const el = id=>document.getElementById(id);
let phase = 'popup-boot';
async function waitFor(test) {
  for (let i=0;i<100;i++) {
    if (await test()) return;
    await new Promise(resolve=>setTimeout(resolve,70));
  }
  throw Error();
}
async function expectLists(expected) {
  await waitFor(async()=> !el('adEnabled').disabled && el('adError').hidden &&
    (await api.declarativeNetRequest.getEnabledRulesets()).sort().join()===expected);
}
try {
  await waitFor(()=>!el('views').hidden && !el('adEnabled').disabled);
  if (el('adsPanel').hidden) el('adsView').click();
  await waitFor(()=>!el('adEnabled').disabled);
  if (sessionStorage.getItem('test-reopened')) {
    phase = 'popup-reopened';
    await expectLists('away,easy,privacy');
    if (!el('adEnabled').checked || el('adRu').checked || !el('adEasy').checked ||
        !el('adPrivacy').checked || !el('adAway').checked) throw Error();
    phase = 'popup-disable';
    el('adEnabled').click();
    await expectLists('');
    if (el('adEnabled').checked) throw Error();
    phase = 'popup-revoke-ungranted';
    const revoked=await api.runtime.sendMessage({action:'stopNetworkClock'});
    if(revoked?.stopped!==true)throw Error();
    document.title = 'Shifrus AdBlock popup PASS';
  } else {
    phase = 'popup-initial';
    await expectLists('');
    if (el('adEnabled').checked || !el('adSite').hidden) throw Error();
    phase = 'popup-global';
    el('adEnabled').click();
    await expectLists('easy,ru');
    if (el('adPrivacy').checked || el('adAway').checked) throw Error();
    el('adPrivacy').click();
    await expectLists('easy,privacy,ru');
    el('adAway').click();
    await expectLists('away,easy,privacy,ru');
    phase = 'popup-source';
    el('adRu').click();
    await expectLists('away,easy,privacy');
    sessionStorage.setItem('test-reopened','1');
    location.reload();
    await new Promise(()=>{});
  }
} catch {
  document.title = 'Shifrus DNR FAIL ' + phase;
}
"""

SCENARIO = r"""
import {claudeFilter, claudeRuleID} from './claude-filter.js';
import {domains} from './domains.js';
import {setFilter, filterCommand} from './privacy.js';
import {setPageClock} from './clock.js';
import {readPageZone, matchesPageZone} from './region.js';
import {createAdBlock} from './adblock.js';
const api = globalThis.browser ?? globalThis.chrome;
const dnr = api.declarativeNetRequest;
const set = claudeFilter(api);
const states = [];
let phase = 'start';

// Two loopback names act as unrelated sites. The test server counts the
// actual scripts it receives, including a control on every page load.
async function loadFixture(step) {
  phase='loopback-'+step;
  const {id}=await api.tabs.create({url:fixtureURL+step,active:false});
  try {
    for (let n=0;n<100;n++) {
      await new Promise(resolve=>setTimeout(resolve,50));
      if ((await api.tabs.get(id)).status==='complete') return;
    }
    throw Error();
  } finally { await api.tabs.remove(id); }
}

async function checkAds() {
  const command = createAdBlock(api);
  const host = async()=> 'news.example';
  const query = (action,opts={})=>command({action,...opts},host);
  const configure = (enabled,sources=['easy','ru'])=>query('adsSet',{enabled,sources});
  const {id:tabId} = await api.tabs.getCurrent();
  async function check(url, type, expected, initiator='https://news.example') {
    const result = await dnr.testMatchOutcome({url:'https://'+url, type, initiator, tabId});
    const sets = result.matchedRules.map(r=>r.rulesetId);
    if (expected ? !sets.includes(expected) : sets.some(s=>['easy','ru','privacy','away'].includes(s))) throw Error();
  }
  phase='ads-default';
  if ((await query('adsRead')).enabled) throw Error();
  await loadFixture('before');
  phase='ads-enable';
  if (!(await configure(true)).enabled) throw Error();
  await loadFixture('enabled');
  phase='ads-easy';
  await check('pagead2.googlesyndication.com/pagead/js/adsbygoogle.js','script','easy');
  phase='ads-ru';
  await check('ads.adfox.ru/banner','image','ru');
  phase='ads-compat';
  await check('ads.adfox.ru/banner','image',null,'https://mos.ru');
  await check('ads.adfox.ru/','main_frame',null);
  await check('ads.adfox.ru/file','image',null,'https://www.adfox.ru');
  await check('js.stripe.com/v3','script',null);
  phase='ads-pause';
  if (!(await query('adsSite',{pause:true})).paused) throw Error();
  await check('ads.adfox.ru/banner','image','_session');
  await check('ads.adfox.ru/banner','image','ru','https://other.example');
  // An explicit tracker setting must still win over an advertising pause.
  phase='ads-independent';
  await setFilter(tabId,'https://news.example',true);
  const [blocking] = (await dnr.getSessionRules()).filter(r=>r.action.type==='block');
  const result = await dnr.testMatchOutcome({url:'https://'+domains[0]+'/pixel.png',
    type:'image',initiator:'https://news.example',tabId});
  if (!result.matchedRules.some(r=>r.ruleId===blocking.id && r.rulesetId==='_session')) throw Error();
  await setFilter(tabId,'https://news.example',false);
  phase='ads-resume';
  await query('adsSite',{pause:false,parent:'news.example'});
  await check('ads.adfox.ru/banner','image','ru');
  phase='ads-select';
  await configure(true,['privacy']);
  await check('mc.yandex.ru/watch/1','image','privacy');
  await check('mc.yandex.ru/watch/1','image',null,'https://gosuslugi.ru');
  await check('mc.yandex.ru/asset','main_frame',null);
  await configure(true,['away']);
  await check('www.google-analytics.com/collect','image','away');
  await configure(true,['easy','ru','privacy','away']);
  await check('ads.adfox.ru/banner','image',null,'https://mos.ru');
  await check('js.stripe.com/v3','script',null);
  await check('accounts.google.com/client','script',null);
  await query('adsSite',{pause:true});
  await check('mc.yandex.ru/watch/1','image','_session');
  await query('adsSite',{pause:false,parent:'news.example'});
  await configure(true,['easy']);
  await check('ads.adfox.ru/banner','image',null);
  phase='ads-disable';
  await configure(false);
  await loadFixture('after');
  if ((await dnr.getEnabledRulesets()).length) throw Error();
  await expectRules(false);
}

function checkClock() {
  // Use only our disposable test page. No VPN lookup or site access.
  const origin = location.origin;
  const D = Date, F = Intl.DateTimeFormat, getDay = D.prototype.getDay;
  const date = new D('2026-12-31T10:00:00Z'), before = date.toString();
  const check = (zone, offset, year, day) => {
    phase = 'clock-' + zone;
    if (!setPageClock(origin,{zone,offset:0})) throw Error();
    if (date.getTimezoneOffset() !== offset || date.getFullYear() !== year ||
        date.getDate() !== day || date.getHours() !== 0 ||
        date.toISOString() !== '2026-12-31T10:00:00.000Z' ||
        !matchesPageZone(readPageZone(origin),zone)) throw Error();
  };
  try {
    check('Pacific/Kiritimati',-840,2027,1);
    const format = new Intl.DateTimeFormat('en-GB',{year:'numeric'}).format;
    const utc = new Intl.DateTimeFormat('en-GB',{year:'numeric',timeZone:'UTC'});
    if (format(date) !== '2027' || utc.format(date) !== '2026') throw Error();
    check('Pacific/Honolulu',600,2026,31);
    if (format(date) !== '2026') throw Error();
  } finally {
    setPageClock(origin,null);
  }
  phase = 'clock-reset';
  if (Date !== D || Intl.DateTimeFormat !== F || D.prototype.getDay !== getDay ||
      date.toString() !== before) throw Error();
}

async function checkRegions() {
  phase = 'optional-permissions';
  for (const host of ['https://get.geojs.io/*','https://ipwho.is/*']) {
    if (await api.permissions.contains({origins:[host]})) throw Error();
  }
}
async function expectRules(enabled) {
  const rules = await dnr.getSessionRules();
  const rule = rules[0];
  if (rules.length !== Number(enabled)) throw Error();
  if (enabled && (rule.id !== claudeRuleID || rule.action.type !== 'block' ||
      rule.condition.initiatorDomains?.join() !== 'claude.ai' ||
      rule.condition.requestDomains?.length !== domains.length + 1 ||
      !rule.condition.requestDomains.includes('s-cdn.anthropic.com'))) throw Error();
}
async function step(enabled, expected) {
  phase = 'step-' + (states.length + 1) + '-expect-' + expected;
  const actual = await set(enabled);
  states.push(actual);
  phase += '-got-' + actual;
  if (actual !== expected) throw Error();
  await expectRules(expected === 'on');
}
async function checkClaudeRequests() {
  phase = 'claude-sift';
  const {id:tabId} = await api.tabs.getCurrent();
  // Simulate matching inside the browser. No requests leave the test profile.
  async function check(url,type,expected,initiator='https://claude.ai') {
    const result = await dnr.testMatchOutcome({url:'https://'+url,type,initiator,tabId});
    const hit = result.matchedRules.some(r=>r.ruleId===claudeRuleID && r.rulesetId==='_session');
    if (hit !== expected) throw Error();
  }
  await check('s-cdn.anthropic.com/s.js','script',true);
  await check('s-cdn.anthropic.com/images/test.gif','image',true);
  await check('s-cdn.anthropic.com/s.js','script',false,'https://other.example');
  await check('api.anthropic.com/','xmlhttprequest',false);
  await check('auth.anthropic.com/','script',false);
  await check('claude.ai/','xmlhttprequest',false);
}
async function checkTabFilter() {
  phase = 'current-tab';
  const {id} = await api.tabs.getCurrent();
  if (!Number.isInteger(id) || id < 1) throw Error();
  // This is just an initiator condition. Never navigate the test tab.
  const origin = 'https://example.test';
  const key = 'filter:' + id;
  const read = () => filterCommand({id,origin,action:'privacy'});
  phase = 'tab-enable';
  await setFilter(id,origin,true);
  phase = 'tab-rule';
  const rules = await dnr.getSessionRules();
  if (rules.length !== 1 || rules[0].action.type !== 'block' ||
      rules[0].condition.tabIds?.join() !== String(id) ||
      rules[0].condition.initiatorDomains?.join() !== 'example.test') throw Error();
  phase = 'tab-state';
  const state = await read();
  const saved = (await api.storage.session.get(key))[key];
  if (!state.external || state.aliases || state.paused || saved?.origin !== origin ||
      saved.ids?.join() !== String(rules[0].id)) throw Error();
  phase = 'tab-disable';
  await setFilter(id,origin,false);
  await expectRules(false);
  phase = 'tab-cleanup';
  if ((await read()).external || Object.hasOwn(await api.storage.session.get(key),key)) throw Error();
}
try {
  await checkRegions();
  phase = 'initial-rules';
  await expectRules(false);
  await step(true,'on');
  await step(true,'on');
  await checkClaudeRequests();
  phase = 'external-removal';
  await dnr.updateSessionRules({removeRuleIds:[claudeRuleID],addRules:[]});
  await expectRules(false);
  await step(true,'blocked');
  await step(false,'off');
  await step(true,'on');
  await step(false,'off');
  await checkTabFilter();
  await checkAds();
  checkClock();
  await checkRegions();
  document.title = 'Shifrus DNR PASS ' + states.join('/');
} catch {
  document.title = 'Shifrus DNR FAIL ' + phase;
}
"""


def build_extension(directory, firefox=True, popup=False):
    """Create an unpacked test copy. Both browsers use the same local page."""
    directory = Path(directory)
    shutil.copytree(ROOT / "src", directory)
    if firefox:
        shutil.copyfile(ROOT / "firefox/manifest.json", directory / "manifest.json")
    if popup:
        with (directory / "worker.js").open("a",encoding="utf-8") as worker:
            worker.write("\napi.runtime.onInstalled.addListener(()=>"
                         "api.tabs.create({url:api.runtime.getURL('popup.html')}));\n")
        with (directory / "popup.html").open("a",encoding="utf-8") as html:
            html.write('<script type="module" src="smoke.js"></script>')
        (directory / "smoke.js").write_text(POPUP,encoding="utf-8")
        return directory
    # Only the disposable fixture may simulate requests. Never ship this
    # permission. No advertising or measurement endpoint is contacted.
    mf = directory / "manifest.json"
    manifest = json.loads(mf.read_text(encoding="utf-8"))
    assert "declarativeNetRequestFeedback" not in manifest["permissions"]
    manifest["permissions"].append("declarativeNetRequestFeedback")
    mf.write_text(json.dumps(manifest),encoding="utf-8")
    (directory / "worker.js").write_text(
        "const api = globalThis.browser ?? globalThis.chrome;\n"
        "api.tabs.create({url:api.runtime.getURL('smoke.html')});\n",
        encoding="utf-8",
    )
    (directory / "smoke.html").write_text(
        '<!doctype html><meta charset="utf-8"><title>Shifrus DNR loading</title>'
        '<script type="module" src="smoke.js"></script>',
        encoding="utf-8",
    )
    (directory / "smoke.js").write_text(SCENARIO, encoding="utf-8")
    return directory


class Result(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        if self.path.startswith(self.server.prefix):
            action = unquote(self.path[len(self.server.prefix):])
            if action.startswith('page/'):
                step = action.split('/')[1]
                if step not in ('before','enabled','after'):
                    self.send_error(404)
                    return
                ad = f'http://127.0.0.1:{self.server.server_port}{self.server.prefix}ad/{step}'
                html = (f'<script src="{ad}"></script>'
                        f'<script src="{self.server.prefix}control/{step}"></script>')
                self.send_response(200)
                self.send_header("Content-Type","text/html")
                self.send_header("Cache-Control","no-store")
                self.end_headers()
                self.wfile.write(html.encode())
                return
            if action.startswith(('ad/','control/')):
                self.server.hits.append(action)
                self.send_response(200)
                self.send_header("Content-Type","application/javascript")
                self.send_header("Cache-Control","no-store")
                self.end_headers()
                self.wfile.write(b'void 0;')
                return
            self.server.result = action
        self.send_response(204)
        self.end_headers()


def run(temp, browser, popup=False):
    # WebDriver does not need access to privileged extension pages. The
    # fixture navigates to a one-time loopback address with its test result.
    with ThreadingHTTPServer(("127.0.0.1", 0), Result) as server:
        server.prefix = "/" + secrets.token_urlsafe(24) + "/"
        server.result = ""
        server.hits = []
        server.timeout = 1
        exercise(temp, browser, server, popup)


def exercise(temp, browser, server, popup):
    firefox = browser == "firefox"
    unpacked = build_extension(temp / "extension", firefox=firefox, popup=popup)
    endpoint = f"http://127.0.0.1:{server.server_port}{server.prefix}"
    # Extend one block rule in this copy only. Neither production snapshot
    # contains IP literals or a localhost entry.
    if not popup:
        rules_file = unpacked / "ads-easy.json"
        rules = json.loads(rules_file.read_text(encoding="utf-8"))
        rules[0]["condition"]["requestDomains"].append("127.0.0.1")
        rules_file.write_text(json.dumps(rules),encoding="utf-8")
        target = f"http://localhost:{server.server_port}{server.prefix}page/"
        (unpacked / "smoke.js").write_text(f"const fixtureURL={json.dumps(target)};\n"+SCENARIO,encoding="utf-8")
    with (unpacked / "smoke.js").open("a", encoding="utf-8") as script:
        script.write(f"\nlocation.replace({json.dumps(endpoint)} + encodeURIComponent(document.title));\n")
    if firefox:
        xpi = temp / "smoke.xpi"
        with zipfile.ZipFile(xpi, "w", zipfile.ZIP_DEFLATED) as archive:
            for file in unpacked.iterdir():
                archive.write(file, file.name)

    host = "127.0.0.1"
    with socket.socket() as sock:
        sock.bind((host, 0))
        port = sock.getsockname()[1]

    def request(method, path, body=None):
        connection = http.client.HTTPConnection(host, port, timeout=45)
        try:
            data = None if body is None else json.dumps(body)
            connection.request(method, path, data, {"Content-Type": "application/json"})
            response = connection.getresponse()
            if response.status != 200:
                # Limit diagnostics to the driver's first line. No stack,
                # profile path, session ID or page contents.
                failure = json.load(response)["value"]
                reason = re.sub(r"(?:[a-z]+:)?/\S+|[a-f0-9]{16,}", "...",
                                failure.get("message", "").split("\n")[0][:160])
                raise RuntimeError(f"WebDriver {method} {response.status} {failure.get('error')} {reason}")
            return json.load(response)["value"]
        finally:
            connection.close()

    # Geckodriver creates a fresh profile in TMPDIR. No host browser profile,
    # public sites or remote HTTP endpoints are required for this test.
    env = dict(os.environ, TMPDIR=str(temp), MOZ_CRASHREPORTER_DISABLE="1")
    chrome = browser == "chrome"
    chromium_driver = os.environ["TEST_CHROMEDRIVER"] if chrome else "msedgedriver"
    if not firefox:
        subprocess.run([chromium_driver, "--version"], check=True)
    command = (["geckodriver", "--host", host, "--port", str(port)] if firefox
               else [chromium_driver, f"--port={port}"])
    driver = subprocess.Popen(
        command,
        env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
    )
    session = None
    try:
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline and driver.poll() is None:
            try:
                if request("GET", "/status")["ready"]:
                    break
            except ConnectionRefusedError:
                pass
            time.sleep(0.1)
        else:
            raise RuntimeError("WebDriver did not start")
        prefs = {
            "extensions.dnr.feedback": not popup,
            "network.proxy.type": 1,
            "network.proxy.socks": host, "network.proxy.socks_port": 9,
            "network.proxy.socks_remote_dns": True, "network.proxy.no_proxies_on": host+",localhost",
            "network.dns.disablePrefetch": True, "network.trr.mode": 5,
            "network.captive-portal-service.enabled": False,
            "network.connectivity-service.enabled": False,
            "datareporting.healthreport.uploadEnabled": False,
        }
        capabilities = {
            "browserName": "firefox",
            "moz:firefoxOptions": {"args": ["-headless"], "prefs": prefs},
        } if firefox else {
            "browserName": "chrome" if chrome else "MicrosoftEdge",
            ("goog:chromeOptions" if chrome else "ms:edgeOptions"): {
                "excludeSwitches": ["disable-extensions"],
                "args": ["--headless=new", "--no-first-run", "--disable-background-networking",
                         "--proxy-server=http://127.0.0.1:9", "--disable-sync",
                         f"--load-extension={unpacked}"],
            },
        }
        if chrome:
            capabilities["goog:chromeOptions"]["binary"] = os.environ["TEST_CHROME"]
        info = request("POST", "/session", {"capabilities": {"alwaysMatch": capabilities}})
        session = "/session/" + info["sessionId"]
        print(browser, info["capabilities"]["browserVersion"], flush=True)
        if firefox:
            addon = request("POST", session + "/moz/addon/install", {"path": str(xpi), "temporary": True})
            manifest = json.loads((unpacked / "manifest.json").read_text(encoding="utf-8"))
            if addon != manifest["browser_specific_settings"]["gecko"]["id"]:
                raise RuntimeError("Unexpected temporary add-on ID")
        deadline = time.monotonic() + 25
        while time.monotonic() < deadline:
            server.handle_request()
            if popup and server.result == POPUP_PASS:
                print(POPUP_PASS, "with unchanged manifest and worker routing")
                return
            if server.result == PASS_TITLE:
                want = ['control/before','control/enabled','control/after','ad/before','ad/after']
                if sorted(server.hits) != sorted(want):
                    raise RuntimeError(f"Unexpected loopback requests {server.hits}")
                print("Verified actual HTTP script requests: controls 3/3, ad allowed/blocked/allowed.")
                print(PASS_TITLE, "with EasyList, RU AdList, EasyPrivacy, AdAway, exceptions, pause, clock and tab cleanup")
                return
            if server.result.startswith(FAIL_TITLE):
                raise RuntimeError(server.result[:100])
        raise RuntimeError("The extension did not report the DNR result")
    finally:
        try:
            if session:
                request("DELETE", session)
        finally:
            driver.terminate()
            try:
                driver.wait(timeout=5)
            except subprocess.TimeoutExpired:
                driver.kill()
                driver.wait()


if __name__ == "__main__":
    if (sys.platform not in ("linux", "win32") or os.getenv("CI") != "true" or
            os.getenv("GITHUB_ACTIONS") != "true" or os.getenv("RUNNER_ENVIRONMENT") != "github-hosted"):
        sys.exit("This smoke test requires a disposable GitHub-hosted runner.")
    with tempfile.TemporaryDirectory(dir=os.environ["RUNNER_TEMP"]) as folder:
        if len(sys.argv) != 2 or sys.argv[1] not in ("firefox", "edge", "chrome"):
            sys.exit("Specify firefox, edge or chrome")
        for scenario in ("rules","popup"):
            directory = Path(folder) / scenario
            directory.mkdir()
            run(directory, sys.argv[1], popup=scenario=="popup")
