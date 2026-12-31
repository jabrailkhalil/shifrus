"""Local 1.5 build. Resolve stable engines, exercise both packages, then promote."""
import argparse
import hashlib
import json
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
import tempfile
import zipfile

from assemble import REPOS, VERSION, build, check, version
from smoke import smoke


def validate_upgrade(old, new):
    for browser in REPOS:
        a, b = old[browser], new[browser]
        check(version(b['version'])>=version(a['version']),browser+' release went backwards')
        if a['version']==b['version']:
            check(a['sha256']==b['sha256'],browser+' archive changed at the same tag')


def checked_build(destination,cache,locked=False):
    destination.mkdir(parents=True,exist_ok=True)
    current = destination/'current.json'
    prior = json.loads(current.read_bytes()) if current.exists() else None
    with tempfile.TemporaryDirectory(dir=destination,prefix='.staging-') as tmp:
        folder=Path(tmp)
        build(folder,cache,locked)
        report=json.loads((folder/'build.json').read_bytes())
        if prior:
            validate_upgrade(prior['engines'],report)
        with ThreadPoolExecutor(max_workers=3) as pool:
            results=list(pool.map(lambda browser: smoke(folder,browser), ['firefox','chrome','edge']))
        (folder/'checks/results.json').write_text(json.dumps(results,indent=2)+'\n',encoding='utf8')
        checksums=''
        for spec in report.values():
            pkg=folder/spec['package']
            check(hashlib.sha256(pkg.read_bytes()).hexdigest()==spec['package_sha256'],'unexpected change during test')
            checksums+=spec['package_sha256']+'  '+pkg.name+'\n'
        (folder/'SHA256SUMS.txt').write_text(checksums,encoding='ascii')
        with zipfile.ZipFile(folder/report['Chrome']['package']) as src:
            src.extractall(folder/'Chromium')
        identity=hashlib.sha256(checksums.encode()).hexdigest()[:12]
        result=destination/(VERSION+'-'+identity)
        if result.exists():
            check(result.is_dir() and not result.is_symlink(),'invalid destination')
            for f in folder.rglob('*'):
                if f.is_file() and f.relative_to(folder).parts[0]!='checks':
                    check((result/f.relative_to(folder)).read_bytes()==f.read_bytes(),'Existing output changed')
        else:
            # The staging name is generated here and the target is a new
            # content-addressed sibling. No existing directory is replaced.
            check(result.resolve().parent==destination.resolve(),'invalid destination')
            folder.rename(result)
        new = {'folder':result.name,'engines':report}
        with tempfile.NamedTemporaryFile(dir=destination,mode='w',encoding='utf8',delete=False) as f:
            json.dump(new,f,indent=2)
            f.write('\n')
        Path(f.name).replace(current)
        return result


if __name__=='__main__':
    parser=argparse.ArgumentParser()
    parser.add_argument('destination',type=Path)
    parser.add_argument('--cache',type=Path)
    parser.add_argument('--locked',action='store_true')
    args=parser.parse_args()
    cache=args.cache or args.destination/'.cache'
    print('Verified',checked_build(args.destination,cache,args.locked))
