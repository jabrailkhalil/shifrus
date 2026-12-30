"""Make a self-contained, tested Firefox reviewer archive from pinned inputs."""
import concurrent.futures
import hashlib
import io
import json
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
import time
import urllib.request
import zipfile

HERE = Path(__file__).resolve().parent
EXT = HERE.parent
RAW = 'https://raw.githubusercontent.com/'
GENERATED = {'ad-counts.js', 'ads-away.json', 'ads-easy.json', 'ads-privacy.json',
             'ads-ru.json', 'site-scope.js', 'clock.js', 'LICENSE-Time-Travel.txt',
             'domains.js', 'aliases.dat', 'link-rules.js'}


def fetch(url):
    for attempt in range(3):
        try:
            with urllib.request.urlopen(url, timeout=40) as response:
                return response.read()
        except OSError:
            if attempt == 2:
                raise
            time.sleep(2 ** attempt)


def digest(content):
    return hashlib.sha256(content).hexdigest()


def inputs():
    hashes = json.loads((HERE / 'sources.json').read_bytes())
    urls = {
        'inputs/cname.txt': RAW + 'AdguardTeam/cname-trackers/7e363934743a97565fca97ada121478d48ff5501/data/combined_disguised_trackers_justdomains.txt',
        'inputs/rules.js': RAW + 'Its-sultan/Link_Wash/cdf6c2cd2a65c5b9ffb2a5a83bc4f3845868d8fb/src/lib/rules.js',
    }
    for path in hashes:
        if path.startswith('inputs/time-travel/'):
            urls[path] = RAW + 'cpulvermacher/time-travel/373f8d9fb37b3dacdcd11ed324a885a3eb45b065/' + path[19:]
    ads = json.loads(subprocess.check_output(['node', EXT / 'tools/build-ads.mjs', '--sources']))
    for name, spec in ads.items():
        urls['inputs/ads/' + name] = RAW + '/'.join(spec)
    with concurrent.futures.ThreadPoolExecutor(5) as pool:
        data = dict(zip(urls, pool.map(fetch, urls.values())))
    package = fetch('https://registry.npmjs.org/tldts/-/tldts-7.6.10.tgz')
    with tarfile.open(fileobj=io.BytesIO(package), mode='r:gz') as archive:
        for path in hashes:
            if path.startswith('inputs/package/'):
                data[path] = archive.extractfile(path[7:]).read()
    for path, expected in hashes.items():
        if digest(data[path]) != expected:
            raise ValueError(f'Unexpected source {path}')
    # build-ads also checks every snapshot against its Git blob ID.
    return data


def write_json(obj):
    return (json.dumps(obj, sort_keys=True, indent=2) + '\n').encode()


def build(folder):
    version = json.loads((EXT / 'firefox/manifest.json').read_bytes())['version']
    prefix = folder / f'Shifrus-{version}-Firefox.zip'
    with zipfile.ZipFile(prefix) as package:
        entries = {name: package.read(name) for name in package.namelist()}
    if not GENERATED.issubset(entries):
        raise ValueError('Missing generated files')
    files = inputs()
    files['input-hashes.json'] = write_json({k: digest(v) for k, v in files.items()})
    files['firefox-file-hashes.json'] = write_json({k: digest(v) for k, v in entries.items()})
    for name, content in entries.items():
        if name not in GENERATED:
            files['extension/' + ('firefox/' if name == 'manifest.json' else 'src/') + name] = content
    for name in ['build-clock.mjs', 'build-ads.mjs', 'build-domains.mjs', 'build-privacy.mjs', 'page-clock.in.js']:
        files['extension/tools/' + name] = (EXT / 'tools' / name).read_bytes()
    for name in ['THIRD_PARTY.md', 'EXTENSION-PRIVACY.md', 'STORES.md']:
        files['docs/' + name] = (EXT.parent / 'docs' / name).read_bytes()
    files['build.mjs'] = (HERE / 'rebuild.mjs').read_bytes()
    node = subprocess.check_output(['node', '-v'], text=True).strip()
    files['README.md'] = f"""# Shifrus {version} for Firefox

Extract in an empty directory on Windows x64. With Node.js {node} run `node build.mjs`.
No network, package install, browser profile or API key is required.
Compare the contents of dist/ with the submitted ZIP. Every file is checked by SHA-256.
The Node release matters for the built-in TypeScript transformer and gzip output.

The original JS, CSS and HTML are under extension/src. Four tools generate the clock,
tracker aliases, link parameters and static filter rules from the inputs in this archive.
The tldts parser is used only for the offline build. See docs/THIRD_PARTY.md for attribution
and docs/STORES.md for the test procedure. No desktop helper is required to test the popup.
""".encode()
    with tempfile.TemporaryDirectory() as tmp:
        for name, content in files.items():
            dest = Path(tmp) / name
            dest.parent.mkdir(parents=True, exist_ok=True)
            dest.write_bytes(content)
        subprocess.run(['node', 'build.mjs'], cwd=tmp, check=True)
    with zipfile.ZipFile(folder / f'Shifrus-{version}-Mozilla-source.zip', 'w') as archive:
        for name, content in sorted(files.items()):
            archive.writestr(zipfile.ZipInfo(name), content, compress_type=zipfile.ZIP_DEFLATED)


if __name__ == '__main__':
    build(Path(sys.argv[1]))
