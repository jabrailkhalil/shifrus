from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import uuid
import zipfile
import json
import hashlib

import submit

V = '1.4.10'
PREVIOUS = '1.4.7'
FF = dict(version=V, channel='listed', file={'status': 'unreviewed'})


def chrome_status(version, state):
    return {'submittedItemRevisionStatus': dict(state=state, distributionChannels=[dict(crxVersion=version)])}


class ReleaseChecks(unittest.TestCase):
    def test_only_stable_versions(self):
        for prefix in ('v', 'extensions-v'):
            self.assertEqual(submit.version_for(prefix + V), V)
        for tag in ('v01.4.2', '1.4.3', 'v1.2.3-beta', 'v0.0.0', 'v1.2.65536', 'main', 'v1.2.3.4'):
            with self.assertRaises(submit.Stop):
                submit.version_for(tag)

    def test_archive_mismatch(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = Path(tmp)
            for browser in ('Chrome', 'Firefox'):
                manifest = dict(name='Shifrus', manifest_version=3, permissions=[], version=V)
                if browser == 'Firefox':
                    manifest.update(permissions=['nativeMessaging'],
                                    browser_specific_settings=dict(gecko=dict(id=submit.FIREFOX_ID)))
                content = json.dumps(manifest).encode()
                with zipfile.ZipFile(folder / f'Shifrus-{V}-{browser}.zip', 'w') as archive:
                    archive.writestr('manifest.json', content)
            for expected in [hashlib.sha256(content).hexdigest(), 'wrong']:
                with zipfile.ZipFile(folder / f'Shifrus-{V}-Mozilla-source.zip', 'w') as source:
                    source.writestr('firefox-file-hashes.json', json.dumps({'manifest.json': expected}))
                if expected == 'wrong':
                    with self.assertRaises(submit.Stop):
                        submit.verify(folder, 'v' + V)
                else:
                    self.assertEqual(submit.verify(folder, 'v' + V), V)

    @patch('submit.amo')
    def test_firefox_rerun(self, api):
        api.return_value = {'results': [FF]}
        self.assertIn('already', submit.firefox(None, V))
        self.assertEqual(api.call_count, 1)

    @patch('submit.time.sleep')
    @patch('submit.amo')
    def test_firefox_waits_for_validation_and_attaches_sources(self, api, _sleep):
        uid = str(uuid.uuid4())
        api.side_effect = [{'results': [dict(version=PREVIOUS)]}, dict(uuid=uid),
                           dict(channel='listed', processed=True, valid=True, version=V), FF]
        self.assertEqual(submit.firefox(Path('Firefox.zip'), V), 'Awaiting review')
        api.assert_called_with(submit.VERSIONS, upload=uid, source=Path(f'Shifrus-{V}-Mozilla-source.zip'))

    @patch('submit.amo')
    def test_failed_validation_does_not_create_version(self, api):
        api.side_effect = [{'results': [dict(version=PREVIOUS)]},
                           dict(uuid=str(uuid.uuid4()), channel='listed', processed=True, valid=False)]
        with self.assertRaises(submit.Stop):
            submit.firefox(None, V)
        self.assertEqual(api.call_count, 2)

    @patch('submit.secret', return_value='test')
    @patch('submit.request')
    def test_chrome_no_downgrade_or_replacing_pending_reviews(self, api, _token):
        for version, state in [('1.4.11', 'PUBLISHED'), (PREVIOUS, 'PENDING_REVIEW'), (V, 'REJECTED')]:
            api.return_value = chrome_status(version, state)
            with self.assertRaises(submit.Stop):
                submit.chrome(None, V)
        api.return_value = chrome_status(V, 'PENDING_REVIEW')
        self.assertIn('already', submit.chrome(None, V))
        self.assertEqual(api.call_count, 4)

    @patch('submit.secret', return_value='test')
    @patch('submit.time.sleep')
    @patch('submit.request')
    def test_chrome_async(self, api, _sleep, _token):
        api.side_effect = [chrome_status(PREVIOUS, 'PUBLISHED'),
                           dict(crxVersion=V, uploadState='IN_PROGRESS'),
                           dict(lastAsyncUploadState='SUCCEEDED'), dict(state='PENDING_REVIEW')]
        self.assertEqual(submit.chrome(Path(__file__), V), 'PENDING_REVIEW')
        self.assertTrue(api.call_args.args[0].endswith(':publish'))
        self.assertEqual(json.loads(api.call_args.args[2]),
                         {'publishType': 'DEFAULT_PUBLISH', 'blockOnWarnings': True})

    @patch('submit.secret', return_value='test')
    @patch('submit.request')
    def test_chrome_wrong_upload_stops(self, api, _token):
        api.side_effect = [{}, dict(crxVersion='1.5.0', uploadState='SUCCEEDED')]
        with self.assertRaises(submit.Stop):
            submit.chrome(Path(__file__), V)
        self.assertEqual(api.call_count, 2)
