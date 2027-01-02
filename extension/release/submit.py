"""Submit the tagged archives to existing store items. Never log API payloads."""
import base64
import hashlib
import hmac
import json
import os
from pathlib import Path
import re
import sys
import time
import urllib.error
import urllib.request
import uuid
import zipfile

AMO = 'https://addons.mozilla.org/api/v5/addons/'
FIREFOX_ID = 'shifrus@clickn.dev'
VERSIONS = AMO + 'addon/shifrus%40clickn.dev/versions/'
CHROME_ID = 'bllofjgnkodcglcldieibopcniglngma'
GOOGLE = 'https://chromewebstore.googleapis.com'
ITEM = '/v2/publishers/101b18d4-8967-4b5f-adff-b9e5ad3555ab/items/' + CHROME_ID
VERSION = r'(?:0|[1-9][0-9]{0,4})'
TAG = re.compile(r'(?:extensions-)?v(' + VERSION + r'(?:\.' + VERSION + r'){2})')


class Stop(Exception):
    pass


def check(ok, message):
    if not ok:
        raise Stop(message)


def numbers(value):
    check(re.fullmatch(r'[0-9]+(?:\.[0-9]+){1,3}', value or ''), 'Unrecognized store version')
    parts = list(map(int, value.split('.')))
    return tuple(parts + [0] * (4 - len(parts)))


def version_for(tag):
    m = TAG.fullmatch(tag)
    check(m and max(numbers(m[1])) <= 65535 and any(numbers(m[1])), 'Expected a stable version tag')
    return m[1]


def verify(folder, tag):
    version = version_for(tag)
    for browser in ['Chrome', 'Firefox']:
        path = folder / f'Shifrus-{version}-{browser}.zip'
        with zipfile.ZipFile(path) as archive:
            names = archive.namelist()
            integrated = numbers(version) >= numbers('1.5.0')
            check(len(set(n.casefold() for n in names)) == len(names) and
                  all(all(x not in ('', '.', '..') and not x.endswith(('.', ' ')) for x in n.split('/'))
                      and not any(c in n for c in '\\:*?"<>|') and not any(ord(c)<32 for c in n)
                      and (integrated or '/' not in n) for n in names),
                  'Unexpected ZIP paths')
            manifest = json.loads(archive.read('manifest.json'))
            check(manifest['version'] == version and manifest['name'] == 'Shifrus'
                  and manifest['manifest_version'] == (2 if integrated and browser == 'Firefox' else 3), 'Manifest/tag mismatch')
            if integrated:
                check({'SHIFRUS-NOTICE.txt','LICENSE.txt','dashboard.html','worker.js'} <= set(names)
                      and ('background.html' if browser=='Firefox' else 'combined.js') in names
                      and '<all_urls>' in manifest.get('host_permissions',manifest['permissions'])
                      and 'update_url' not in manifest, 'Missing engine or invalid distribution')
            gecko = manifest.get('browser_specific_settings', {}).get('gecko', {}).get('id')
            check(gecko == (FIREFOX_ID if browser == 'Firefox' else None), 'Incorrect browser ID')
            check(('nativeMessaging' in manifest['permissions']) == (browser == 'Firefox'),
                  'Incorrect native messaging permissions')
            if browser == 'Firefox' or integrated:
                with zipfile.ZipFile(folder / f'Shifrus-{version}-Mozilla-source.zip') as source:
                    check(json.loads(source.read(browser.lower()+'-file-hashes.json')) ==
                          {n: hashlib.sha256(archive.read(n)).hexdigest() for n in names},
                          'Mozilla sources do not match this extension')
    return version


def secret(name):
    value = os.environ.get(name, '').strip()
    check(value, f'Missing {name} in the store environment. Configure it and rerun this job.')
    return value


class Direct(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        raise Stop('Unexpected API redirect')


def request(url, auth, data=None, kind='application/json'):
    headers = {'Authorization': auth, 'User-Agent': 'Shifrus-release/1', 'Accept': 'application/json'}
    if data is not None:
        headers['Content-Type'] = kind
    req = urllib.request.Request(url, data=data, headers=headers)
    try:
        with urllib.request.build_opener(Direct).open(req, timeout=90) as response:
            return json.load(response)
    except urllib.error.HTTPError as error:
        # Never echo validation details, user input, access tokens or signed URLs.
        stage = 'upload' if url.endswith(':upload') else 'publish' if url.endswith(':publish') else req.get_method()
        raise Stop(f'{stage} {req.host} returned HTTP {error.code}. Check the developer dashboard before retrying.') from None
    except (OSError, ValueError):
        raise Stop(f'{req.host} did not return a valid response. Check the dashboard before retrying.') from None


def b64(data):
    return base64.urlsafe_b64encode(data).rstrip(b'=')


def jwt():
    now = int(time.time())
    claims = dict(iss=secret('AMO_JWT_ISSUER'), jti=str(uuid.uuid4()), iat=now, exp=now + 60)
    data = b64(b'{"alg":"HS256","typ":"JWT"}') + b'.' + b64(json.dumps(claims).encode())
    signature = hmac.new(secret('AMO_JWT_SECRET').encode(), data, hashlib.sha256).digest()
    return 'JWT ' + (data + b'.' + b64(signature)).decode()


def amo(url, **fields):
    if not fields:
        return request(url, jwt())
    boundary = uuid.uuid4().hex
    parts = []
    for field, value in fields.items():
        head = f'--{boundary}\r\nContent-Disposition: form-data; name="{field}"'
        if isinstance(value, Path):
            head += f'; filename="{value.name}"\r\nContent-Type: application/zip'
            body = value.read_bytes()
        else:
            body = value.encode()
        parts.append(head.encode() + b'\r\n\r\n' + body + b'\r\n')
    parts.append(f'--{boundary}--\r\n'.encode())
    return request(url, jwt(), b''.join(parts), 'multipart/form-data; boundary=' + boundary)


def firefox_status(item, version):
    check(item.get('version') == version and item.get('channel') == 'listed', 'Unexpected AMO version')
    status = item.get('file', {}).get('status')
    check(status in ('public', 'unreviewed'), 'AMO version requires manual review in the dashboard')
    return 'Published' if status == 'public' else 'Awaiting review'


def firefox(path, version):
    page = amo(VERSIONS + '?filter=all_without_unlisted&page_size=50')
    check(page.get('results'), 'No existing listed versions found in this AMO account')
    for item in page['results']:
        if item['version'] == version:
            return firefox_status(item, version) + ' (already submitted)'
        check(numbers(item['version']) < numbers(version), 'A newer Firefox version exists')
    upload = amo(AMO + 'upload/', channel='listed', upload=path)
    uid = str(uuid.UUID(upload['uuid']))
    for _ in range(60):
        if upload.get('processed'):
            break
        time.sleep(5)
        upload = amo(AMO + 'upload/' + uid + '/')
    check(upload.get('processed') and upload.get('valid') and upload.get('channel') == 'listed',
          'Mozilla validation failed or timed out. Check the AMO validator.')
    if upload.get('version'):
        check(upload['version'] == version, 'AMO upload version mismatch')
    source = path.with_name(f'Shifrus-{version}-Mozilla-source.zip')
    response = amo(VERSIONS, upload=uid, source=source)
    return firefox_status(response, version)


def chrome_state(status, version):
    check(not status.get('takenDown'), 'Chrome item taken down')
    for group in ('submittedItemRevisionStatus', 'publishedItemRevisionStatus'):
        revision = status.get(group) or {}
        state = revision.get('state')
        versions = [c.get('crxVersion') for c in revision.get('distributionChannels', [])]
        if state in ('PENDING_REVIEW', 'STAGED', 'PUBLISHED', 'PUBLISHED_TO_TESTERS'):
            if version in versions:
                return state + ' (already submitted)'
            check(state not in ('PENDING_REVIEW', 'STAGED'), 'A different Chrome submission is pending')
        check(not any(numbers(v) > numbers(version) for v in versions), 'A newer Chrome version exists')
        check(version not in versions, 'Check the existing Chrome submission before retrying')
    check(status.get('lastAsyncUploadState') != 'IN_PROGRESS', 'Another Chrome upload is running')


def chrome(path, version):
    bearer = 'Bearer ' + secret('CWS_ACCESS_TOKEN')
    def status():
        return request(GOOGLE + ITEM + ':fetchStatus', bearer)
    existing = chrome_state(status(), version)
    if existing:
        return existing
    result = request(GOOGLE + '/upload' + ITEM + ':upload', bearer, path.read_bytes(), 'application/zip')
    check(result.get('itemId', CHROME_ID) == CHROME_ID, 'Unexpected Chrome item')
    if result.get('crxVersion'):
        check(result['crxVersion'] == version, 'Chrome upload version mismatch')
    state = result.get('uploadState')
    for _ in range(60):
        if state != 'IN_PROGRESS':
            break
        time.sleep(5)
        state = status().get('lastAsyncUploadState')
    check(state == 'SUCCEEDED', 'Chrome upload failed or timed out')
    submission = request(GOOGLE + ITEM + ':publish', bearer,
                         b'{"publishType":"DEFAULT_PUBLISH","blockOnWarnings":true}')
    check(submission.get('state') in ('PENDING_REVIEW', 'PUBLISHED', 'STAGED'),
          'Chrome requires attention in the dashboard')
    return submission['state']


def main(store, directory, tag):
    folder = Path(directory)
    version = verify(folder, tag)
    if store == 'verify':
        print(f'Checked both manifests and Mozilla source for {version}')
        return
    submit = {'Firefox': firefox, 'Chrome': chrome}[store]
    outcome = submit(folder / f'Shifrus-{version}-{store}.zip', version)
    message = f'{store} {version} — {outcome}'
    print(message)
    if os.getenv('GITHUB_STEP_SUMMARY'):
        with open(os.environ['GITHUB_STEP_SUMMARY'], 'a', encoding='utf8') as summary:
            print(message, file=summary)


if __name__ == '__main__':
    try:
        main(*sys.argv[1:])
    except Stop as exc:
        sys.exit(str(exc))
