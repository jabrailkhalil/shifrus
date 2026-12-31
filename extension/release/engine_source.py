"""Package reproducible sources and both upstream engines for the stores."""
from pathlib import Path
import concurrent.futures
import hashlib
import io
import json
import subprocess
import sys
import tempfile
import zipfile

from review_source import inputs, EXT, HERE, GENERATED, digest, write_json
sys.path.insert(0, str(EXT/'engine'))
from assemble import VERSION, LOCK, SHARED, archive, check, fetch

# Include uBOL's actual core submodule as well as the tagged source trees.
TREES = {
    'uBlock-1.78.2': ('gorhill/uBlock','6e0acf8de00de87d8982f14ae58a4fdcab258b19'),
    'uBOL-2026.1228.1533': ('uBlockOrigin/uBOL-home','5705e9eec17ee113608b48526857cb5f2dc73bca'),
    'uBOL-core': ('gorhill/uBlock','7603773c4f6b9fa08850618275adb841941ecbeb'),
}


def tree(name, cache):
    repo, commit = TREES[name]
    path = cache/(name+'.zip')
    data = path.read_bytes() if path.is_file() else fetch(
        f'https://codeload.github.com/{repo}/zip/{commit}', 64_000_000)
    with zipfile.ZipFile(io.BytesIO(data)) as z:
        check(all(n.startswith(repo.split('/')[-1]+'-'+commit+'/') for n in z.namelist())
              and z.testzip() is None, 'Source tree mismatch')
    return data


def source(folder,cache):
    check('uBlock-'+LOCK['Firefox']['version'] in TREES and 'uBOL-'+LOCK['Chrome']['version'] in TREES,
          'Pin the updated engine sources before distribution')
    with concurrent.futures.ThreadPoolExecutor(3) as pool:
        trees={name:pool.submit(tree,name,cache) for name in TREES}
        files=inputs()
        for name,task in trees.items():
            files['upstream/'+name+'.zip']=task.result()
    for browser,spec in LOCK.items():
        name=spec['sha256']+'.zip'
        data=(cache/name).read_bytes()
        check(digest(data)==spec['sha256'],'Invalid engine input')
        files['cache/'+name]=data
        with zipfile.ZipFile(folder/f'Shifrus-{VERSION}-{browser}.zip') as z:
            files[browser.lower()+'-file-hashes.json']=write_json({n:digest(z.read(n)) for n in z.namelist()})
    for name in set(SHARED)-GENERATED | {'manifest.json'}:
        files['extension/src/'+name]=(EXT/'src'/name).read_bytes()
    for name in ('LICENSE','firefox/manifest.json','engine/assemble.py','engine/engines.json','engine/integration.css',
                 'tools/build-clock.mjs','tools/build-domains.mjs','tools/build-privacy.mjs','tools/build-ads.mjs','tools/page-clock.in.js'):
        files['extension/'+name]=(EXT/name).read_bytes()
    for name in ['THIRD_PARTY.md','EXTENSION-PRIVACY.md','STORES.md']:
        files['docs/'+name]=(EXT.parent/'docs'/name).read_bytes()
    files['build.mjs']=(HERE/'rebuild.mjs').read_bytes()
    files['build.py']=(HERE/'rebuild_engine.py').read_bytes()
    files['README.md']=f"""# Shifrus {VERSION} browser source · GPLv3

Extract the archive to a new short path. With Python 3.11+ and Node.js 24.24.0 on PATH,
run 'python -B build.py' from this directory. No network or npm install is needed.
The script verifies the inputs, regenerates the Shifrus data and page clock, then
rebuilds both ZIPs in dist and verifies every file against the submission hashes.

The original Shifrus code is in extension/src. extension/engine/assemble.py contains
the integration changes. Inputs in cache are the exact unmodified upstream release
archives pinned by SHA-256 in engines.json. Their corresponding source trees are
included under upstream, including uBOL's uBlock submodule. These upstream releases
are inputs to the adapter, not programs to run during the build. The extension never
downloads executable updates to itself. See docs/STORES.md for review steps and
docs/THIRD_PARTY.md for attribution. No desktop app or account is needed.
""".encode()
    files['input-hashes.json']=write_json({n:digest(data) for n,data in files.items()})
    with tempfile.TemporaryDirectory() as temp:
        for name,data in files.items():
            target=Path(temp)/name
            target.parent.mkdir(parents=True,exist_ok=True)
            target.write_bytes(data)
        subprocess.run([sys.executable,'-B','build.py'],cwd=temp,check=True)
    archive(files,folder/f'Shifrus-{VERSION}-Mozilla-source.zip')


if __name__=='__main__':
    source(Path(sys.argv[1]), Path(sys.argv[2]))
