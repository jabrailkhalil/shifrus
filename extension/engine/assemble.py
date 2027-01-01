"""Compose Shifrus with the complete upstream browser engine, from verified release inputs."""
import argparse
import hashlib
import io
import json
from pathlib import Path, PurePosixPath
import re
import tempfile
from urllib.request import Request, urlopen
import zipfile

HERE = Path(__file__).resolve().parent
SRC = HERE.parent / 'src'
VERSION = json.loads((SRC/'manifest.json').read_bytes())['version']
LOCK = json.loads((HERE / 'engines.json').read_bytes())
REPOS = {'Firefox': ('gorhill/uBlock', 'uBlock0_', 'firefox.signed.xpi'),
         'Chrome': ('uBlockOrigin/uBOL-home', 'uBOLite_', 'chromium.zip')}
# Deliberately exclude the legacy advertising engine, lists and their permissions.
SHARED = ('aliases.dat browser-shield.js clickfix.js connection-check.js claude-filter.js clean-link.js clock.js domains.js '
          'fingerprint.js firefox-bridge.js icon.png LICENSE-AdGuard.txt LICENSE-Link-Wash.txt '
          'LICENSE-Time-Travel.txt link-rules.js NOTICE-AdAway.txt popup.css '
          'popup.html popup.js privacy.js region.js site-index.js vpn-clock.js worker.js').split()


def check(ok, message):
    if not ok:
        raise ValueError(message)


def fetch(url, limit):
    with urlopen(Request(url, headers={'User-Agent':'Shifrus-local-build'}),timeout=60) as response:
        data = response.read(limit + 1)
        check(len(data) <= limit, 'Unexpected response size')
        return data


def version(s):
    check(re.fullmatch(r'\d+\.\d+\.\d+(?:\.\d+)?', s), 'Invalid upstream version')
    return tuple(int(x) for x in s.split('.'))


def resolve(browser, locked=False):
    spec = dict(LOCK[browser])
    repo, prefix, suffix = REPOS[browser]
    if not locked:
        release = json.loads(fetch(f'https://api.github.com/repos/{repo}/releases/latest', 2_000_000))
        tag = release['tag_name']
        check(not release['draft'] and not release['prerelease'] and
              version(tag) >= version(spec['version']), 'Expected a stable non-downgrade release')
        target = f'{prefix}{tag}.{suffix}'
        asset, = [x for x in release['assets'] if x['name'] == target]
        digest = asset.get('digest', '')
        check(re.fullmatch('sha256:[0-9a-f]{64}', digest), 'Missing GitHub asset digest')
        if spec['version'] == tag:
            check(spec['sha256'] == digest[7:], 'Released asset changed in place')
        spec.update(version=tag, sha256=digest[7:])
    return spec


def retrieve(browser, spec, cache):
    repo, prefix, suffix = REPOS[browser]
    tag = spec['version']
    version(tag)
    asset = f'{prefix}{tag}.{suffix}'
    expected = spec['sha256']
    check(re.fullmatch('[0-9a-f]{64}',expected), 'Invalid digest')
    cached = cache / (expected + '.zip')
    data = cached.read_bytes() if cached.is_file() else fetch(
        f'https://github.com/{repo}/releases/download/{tag}/{asset}', 32_000_000)
    check(hashlib.sha256(data).hexdigest()==expected, 'Upstream SHA-256 mismatch')
    if not cached.exists():
        cache.mkdir(parents=True,exist_ok=True)
        cached.write_bytes(data)
    entries = {}
    seen = set()
    with zipfile.ZipFile(io.BytesIO(data)) as archive:
        check(sum(x.file_size for x in archive.infolist()) < 160_000_000, 'Large upstream archive')
        for entry in archive.infolist():
            name = entry.filename
            path = PurePosixPath(name)
            check(not path.is_absolute() and '\\' not in name and ':' not in name and
                  not any(part in ('..','.') or part.rstrip('. ') != part for part in path.parts) and
                  name.lower() not in seen and (entry.external_attr >> 16) & 0o170000 != 0o120000,
                  'Unsafe archive member')
            seen.add(name.lower())
            # Upstream signatures and store metadata do not apply to modified builds.
            if entry.is_dir() or name.lower().startswith('meta-inf/') or name=='mozilla-recommendation.json':
                continue
            entries[name]=archive.read(entry)
    return entries


def replace(text, before, after, n=1):
    check(text.count(before)==n, 'Adapter needs review at '+before[:78])
    return text.replace(before,after)


def between(text, start, end, replacement=''):
    check(text.count(start)==1, 'Missing Shifrus boundary '+start)
    i=text.index(start)
    return text[:i]+replacement+text[text.index(end,i):]


def patch(files, path, old, new, n=1):
    files[path]=replace(files[path].decode(),old,new,n).encode()


def compose(browser, spec, files, preview=False):
    ff = browser=='Firefox'
    mf=json.loads(files['manifest.json'])
    check(mf['version']==spec['version'] and mf['manifest_version']==(2 if ff else 3),
          'Unexpected engine version or manifest')
    check(sorted(mf['permissions'])==LOCK[browser]['permissions'] and
          mf.get('host_permissions',[])==LOCK[browser]['hosts'] and not mf.get('optional_permissions')
          and not mf.get('optional_host_permissions') and not mf.get('externally_connectable')
          and not mf.get('update_url'), 'Review new upstream access before building')
    check(not any(name in files for name in ('combined.js','integration.css','shifrus-return.js','SHIFRUS-NOTICE.txt')),
          'Unexpected local path in upstream archive')
    check('LICENSE.txt' in files and 'dashboard.html' in files, 'Incomplete distribution')
    source=json.loads(((HERE.parent/'firefox' if ff else SRC)/'manifest.json').read_bytes())
    check(source['version']==VERSION,'Different browser versions')
    action='browser_action' if ff else 'action'
    engine='uBlock Origin' if ff else 'uBlock Origin Lite'
    panel=mf[action]['default_popup']
    if ff:
        mf['browser_specific_settings']=source['browser_specific_settings']
        check(mf['background']=={'page':'background.html'}, 'Unexpected background page')
        patch(files,'background.html','</body>','<script type="module" src="worker.js"></script>\n</body>')
        patch(files,'js/vapi-background.js','onMessage(request, sender, callback) {',
              "onMessage(request, sender, callback) {\n        if ( typeof request?.channel !== 'string' ) { return; }")
        # Asset migrations must see the engine version, independent of Shifrus.
        patch(files,'js/vapi-background.js','let version = manifest.version_name || manifest.version;',
              'let version = '+json.dumps(spec['version'])+';')
        # uBO also chooses its bundled filter catalog from the engine's
        # release channel. A four-part Shifrus preview is not a uBO dev build.
        patch(files,'js/vapi-common.js','const version = manifest.version_name || manifest.version;',
              'const version = '+json.dumps(spec['version'])+';')
        # A settings reset in the upstream dashboard must not erase the
        # information needed to restore Firefox's desktop privacy controls.
        patch(files,'js/vapi-background.js','webext.storage.local.clear(...args)',
              "webext.storage.local.get(null).then(data=>webext.storage.local.remove("
              "Object.keys(data).filter(k=>!['desktopShieldLayers','shifrusBrowserShield','shifrusVpnClock','shifrusClickFix'].includes(k))))")
    else:
        check(panel=='popup.html' and mf['background']['service_worker']=='/js/background.js',
              'Unexpected Chromium entry points')
        panel='blocker.html'
        files[panel]=files.pop('popup.html')
        mf['optional_permissions']=['nativeMessaging']
        if preview:
            mf['key']=(HERE/'preview-key.txt').read_text(encoding='ascii').strip()
        mf['background']['service_worker']='combined.js'
        files['combined.js']=b"import './js/background.js';\nimport './worker.js';\n"
        patch(files,'js/background.js',"if ( request.what.includes(':') )",
              "if ( typeof request?.what !== 'string' || request.what.includes(':') )")
        patch(files,'js/background.js','return runtime.getManifest().version;',
              'return '+json.dumps(spec['version'])+';')
        # Native Complete mode on fresh profiles. Never overwrite an explicit
        # per-site selection, a managed setting or a saved default.
        patch(files,'js/mode-manager.js',"optimal: [ 'all-urls' ],\n    complete: [],",
              "optimal: [],\n    complete: [ 'all-urls' ],")
        # Keep the upstream strict-block cache separate from per-tab privacy.
        patch(files,'js/ruleset-manager.js','const currentRules = await dnr.getSessionRules();',
              'const currentRules = (await dnr.getSessionRules()).filter(r=>r.id < 1000000 || r.id >= 8000000);',2)
    mf.update(name='Shifrus',short_name='Shifrus',author='clickn.dev',version=VERSION,
              description=f'Shifrus with {engine}. Filter ads and trackers, clean links, and set the time zone for the current tab.',
              icons=source['icons'])
    mf[action].update(default_popup='popup.html', default_title='Shifrus', default_icon={'128':'icon.png'})
    mf['permissions']=sorted(set(mf['permissions']+source['permissions']))
    mf.setdefault('content_scripts',[]).append(dict(matches=['http://*/*','https://*/*'],
        js=['clickfix.js'],run_at='document_idle',all_frames=False))
    files['manifest.json']=(json.dumps(mf,indent=2)+'\n').encode()
    for name in SHARED:
        check(name not in files, 'Upstream file collision: '+name)
        files[name]=(SRC/name).read_bytes()
    if not ff:
        for size in (16,32,64,128):
            patch(files,'js/action.js',f"'/img/icon_{size}.png'", "'/icon.png'")
    if ff:
        files['icon-off.png']=files['img/icon_128-off.png'] if 'img/icon_128-off.png' in files else files['img/icon_64-off.png']
        files['icon-loading.png']=files['img/icon_64-loading.png']
    patch(files,'privacy.js','let next = 1;', 'let next = 3000000;')
    adapt_shifrus(files,panel,ff)
    anchor='<div id="main">' if ff else '<main>'
    patch(files,panel,anchor,anchor+'\n<button type="button" class="shifrus-return">'
          '<img src="icon.png" width="18" height="18" alt="">Shifrus<span>'+engine+'</span></button>')
    patch(files,panel,'</body>','<script src="shifrus-return.js"></script>\n</body>')
    files['shifrus-return.js']=b"document.querySelector('.shifrus-return').addEventListener('click',()=>location.replace('popup.html'));\n"
    patch(files,panel,'</head>','<link rel="stylesheet" href="integration.css">\n</head>')
    files['integration.css']=(HERE/'integration.css').read_bytes()
    repo=REPOS[browser][0]
    files['SHIFRUS-NOTICE.txt']=(f'Shifrus {VERSION} with {engine} {spec["version"]}\n'
        f'Copyright Raymond Hill and contributors. GNU GPL v3, see LICENSE.txt.\n'
        f'https://github.com/{repo}/releases/tag/{spec["version"]}\n'
        'Adapted by clickn.dev, December 2026. This is an independent modified release.\n'
        'Shifrus browser components copyright clickn.dev. Licensed under GNU GPL v3.\n'
        'Data and libraries retain their respective terms. Corresponding sources and build instructions:\n'
        f'https://github.com/jabrailkhalil/shifrus/releases/download/v{VERSION}/Shifrus-{VERSION}-Mozilla-source.zip\n'
        'Changes: browser identity, toolbar navigation, background entry point,\n'
        'message dispatch, data separation, Chromium Complete mode default and version handling.\n'
        'See extension/engine/assemble.py for the complete integration.\n').encode()
    return files


def adapt_shifrus(files,panel,ff):
    # Keep original inputs intact for reproducible builds.
    worker=files['worker.js'].decode()
    worker=between(worker,"import {createAdBlock}",'const key = id')
    worker=between(worker,"  if (['adsRead'","  if (!Number.isInteger(message?.id))")
    worker=between(worker,"  const text = !state ?",'  await schedule();')
    worker=replace(worker,"if (sender.id !== api.runtime.id || sender.url !== api.runtime.getURL('popup.html'))",
                   "if (typeof message?.action!=='string'||sender.id !== api.runtime.id || sender.url !== api.runtime.getURL('popup.html'))")
    # Both engines already require broad host access. No IP lookups without
    # an explicit clock action. Removing them must not revoke engine access.
    worker=replace(worker,'if (hasClockGrants(await clockGrants(api)) ||\n        await api.permissions.contains({origins}))',
                   'if (hasClockGrants(await clockGrants(api)))')
    worker=between(worker,'  // Chromium closes the popup', '    if (clockRequests.get(message.id) === message)',
                   '  // Only a popup action may start a lookup. command rechecks the active tab.\n'
                   '  enqueue(message.id, () => command(message)).finally(() => {\n')
    files['worker.js']=worker.encode()
    ui=files['popup.html'].decode()
    ui=between(ui,'    <section id="adsPanel"','    <button id="stopNetwork"')
    ui=replace(ui,' aria-controls="adsPanel" aria-pressed="false"','')
    files['popup.html']=ui.encode()
    js=files['popup.js'].decode()
    js=replace(js,"import {counts} from './ad-counts.js';",'')
    js=between(js,"const adsView=byId('adsView')",'function selectView(',
        "const adsView=byId('adsView');\nadsView.textContent='uBlock';\n")
    js=between(js,"  byId('adsPanel').hidden=", "  byId('timePanel').hidden")
    js=replace(js,"adsView.addEventListener('click',()=>selectView(false,true));",
               "adsView.addEventListener('click',()=>location.replace("+json.dumps(panel)+"));")
    js=replace(js,"  if (api.declarativeNetRequest?.getEnabledRulesets) updateAds();",'')
    js=replace(js,"  selectView(false,true);",
               "  selectView(false,true);\n  adsView.textContent=t('Open uBlock','Открыть uBlock');")
    js=replace(js,'Removes time service permissions. Manual clocks and filters stay on.',
               'Stops automatic time checks. Manual time and filtering stay on.')
    js=replace(js,'Отзовёт разрешения для определения пояса. Ручное время и фильтры сохранятся.',
               'Остановит автопроверки. Ручное время и фильтры сохранятся.')
    js=replace(js,'  catch {partialAccess=networkAllowed;}',
               "  catch {partialAccess=false;}\n  networkAllowed=partialAccess||state?.mode==='vpn';")
    if ff:
        js=replace(js,'api.permissions.request(grants)', 'api.permissions.request({data_collection:grants.data_collection})')
    files['popup.js']=js.encode()


def archive(files,path):
    with zipfile.ZipFile(path,'w') as out:
        for name,data in sorted(files.items()):
            info=zipfile.ZipInfo(name,(2000,1,1,0,0,0))
            info.create_system=3
            out.writestr(info,data,compress_type=zipfile.ZIP_DEFLATED)


def build(destination,cache,locked=False,preview=False):
    destination.mkdir(parents=True,exist_ok=True)
    with tempfile.TemporaryDirectory(dir=destination) as staging:
        work=Path(staging)
        report={}
        for browser in REPOS:
            spec=resolve(browser,locked)
            files=compose(browser,spec,retrieve(browser,spec,cache),preview=preview)
            name=f'Shifrus-{VERSION}-{browser}.zip'
            archive(files,work/name)
            report[browser]=dict(spec,package=name,package_sha256=hashlib.sha256((work/name).read_bytes()).hexdigest())
            print(browser,spec['version'],len(files),'files')
        (work/'build.json').write_text(json.dumps(report,indent=2)+'\n',encoding='utf8')
        for f in work.iterdir():
            f.replace(destination/f.name)


if __name__=='__main__':
    parser=argparse.ArgumentParser()
    parser.add_argument('destination',type=Path)
    parser.add_argument('--cache',type=Path,required=True)
    parser.add_argument('--locked',action='store_true')
    parser.add_argument('--preview',action='store_true',help='Use the unpacked Chromium test identity')
    args=parser.parse_args()
    build(args.destination,args.cache,args.locked,args.preview)
