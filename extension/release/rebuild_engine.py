from pathlib import Path
import hashlib
import json
import subprocess
import sys
import zipfile

sys.path.insert(0, str(Path('extension/engine').resolve()))
from assemble import build, VERSION, LOCK, check

subprocess.run(['node','build.mjs','--integrated'],check=True)
build(Path('dist'),Path('cache'),locked=True)
for browser in LOCK:
    with zipfile.ZipFile(f'dist/Shifrus-{VERSION}-{browser}.zip') as z:
        got = {n:hashlib.sha256(z.read(n)).hexdigest() for n in z.namelist()}
    expected=json.loads(Path(browser.lower()+'-file-hashes.json').read_bytes())
    check(got==expected,'Rebuild mismatch: '+str([n for n in got.keys()|expected.keys() if got.get(n)!=expected.get(n)][:10]))
    print(browser,len(got),'files verified')
