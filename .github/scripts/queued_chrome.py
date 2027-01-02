import datetime as dt
import json
import os
import re
import urllib.error
import urllib.request

REPO = 'jabrailkhalil/shifrus'
BASE = 'https://api.github.com/repos/' + REPO + '/'
BUSY = 'A different Chrome submission is pending'
TAG = re.compile(r'(?:extensions-)?v(\d+\.\d+\.\d+)')


class Direct(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


def api(path, method='GET'):
    req = urllib.request.Request(BASE + path, method=method, headers={
        'Authorization': 'Bearer ' + os.environ['GH_TOKEN'],
        'Accept': 'application/vnd.github+json',
        'User-Agent': 'Shifrus-release-queue',
    })
    try:
        with urllib.request.build_opener(Direct).open(req, timeout=25) as res:
            if method == 'POST':
                if res.status != 201:
                    raise RuntimeError('Unexpected retry response')
                return
            return json.load(res)
    except urllib.error.HTTPError as exc:
        if exc.code != 302 or not path.endswith('/logs'):
            raise RuntimeError('GitHub HTTP ' + str(exc.code)) from None
        target = exc.headers['Location']
    # GitHub issues a short-lived URL. Do not forward credentials or print logs.
    if not target.startswith('https://'):
        raise RuntimeError('Unexpected log location')
    with urllib.request.urlopen(target, timeout=25) as res:
        return res.read(2_000_000).decode('utf-8-sig', 'replace')


def candidate(get, now):
    runs = get('actions/workflows/extensions.yml/runs?event=push&per_page=100')['workflow_runs']
    tags = [r for r in runs if TAG.fullmatch(r['head_branch'] or '')]
    if not tags:
        return
    run = max(tags, key=lambda r: r['run_number'])
    tag = run['head_branch']
    version = TAG.fullmatch(tag)[1]
    age = now - dt.datetime.fromisoformat(run['created_at'].replace('Z', '+00:00'))
    if (age >= dt.timedelta(days=28) or run['run_attempt'] >= 56 or
        run['conclusion'] != 'failure' or run['actor']['login'] != 'jabrailkhalil' or
        run['head_repository']['full_name'] != REPO or
        run['path'] != '.github/workflows/extensions.yml'):
        return
    if get('commits/' + tag)['sha'] != run['head_sha']:
        return
    path = 'actions/runs/' + str(int(run['id']))
    jobs = get(path + '/jobs?filter=latest')['jobs']
    chrome = [j for j in jobs if j['name'] == 'chrome-review']
    if len(chrome) != 1 or chrome[0]['conclusion'] != 'failure':
        return
    job = chrome[0]
    if job['run_attempt'] != run['run_attempt'] or job['run_id'] != run['id']:
        return
    if not any(a['name'] == 'Shifrus-extensions-' + version and not a['expired']
               for a in get(path + '/artifacts')['artifacts']):
        return
    job_path = 'actions/jobs/' + str(int(job['id']))
    lines = get(job_path + '/logs').splitlines()
    if any(re.fullmatch(r'\d{4}-\d\d-\d\dT[\d:.]+Z ' + re.escape(BUSY), line) for line in lines):
        return job_path + '/rerun'


if __name__ == '__main__':
    retry = candidate(api, dt.datetime.now(dt.timezone.utc))
    if retry:
        api(retry, 'POST')
        print('Requested a retry of the existing Chrome job only.')
    else:
        print('No eligible Chrome submission waiting for a review slot.')
