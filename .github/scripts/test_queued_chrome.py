import datetime as dt
import unittest
from queued_chrome import BUSY, REPO, candidate


class QueueTest(unittest.TestCase):
    def setUp(self):
        self.now = dt.datetime(2027, 1, 2, tzinfo=dt.timezone.utc)
        self.run = dict(head_branch='extensions-v1.5.1', created_at='2027-01-01T00:00:00Z',
                        run_number=5, id=42, run_attempt=2, conclusion='failure',
                        actor={'login':'jabrailkhalil'}, head_repository={'full_name': REPO},
                        path='.github/workflows/extensions.yml', head_sha='sha')
        self.job = dict(name='chrome-review', id=90, conclusion='failure', run_attempt=2, run_id=42)
        self.assets = [dict(name='Shifrus-extensions-1.5.1', expired=False)]
        self.logs = '2027-01-01T22:01:02.1234Z ' + BUSY
        self.runs = [dict(head_branch='main'), self.run]

    def check(self):
        return candidate({
            'actions/workflows/extensions.yml/runs?event=push&per_page=100': {'workflow_runs': self.runs},
            'commits/extensions-v1.5.1': {'sha':'sha'},
            'actions/runs/42/jobs?filter=latest': {'jobs':[self.job]},
            'actions/runs/42/artifacts': {'artifacts':self.assets},
            'actions/jobs/90/logs': self.logs,
        }.__getitem__, self.now)

    def test_busy(self):
        self.assertEqual(self.check(), 'actions/jobs/90/rerun')

    def test_no_retry_on_validation_error_or_unexpected_output(self):
        for line in ['HTTP 400', 'Google rejected', '', 'echo ' + BUSY]:
            self.logs = line
            self.assertIsNone(self.check())

    def test_latest_only(self):
        self.runs.append(dict(self.run, head_branch='v1.5.2', run_number=6, conclusion='success'))
        self.assertIsNone(self.check())

    def test_stop_on_changes(self):
        for key, value in [('conclusion', 'success'), ('run_attempt', 3), ('head_sha', 'moved'),
                           ('actor', {'login':'guest'}), ('created_at', '2026-11-01T00:00:00Z')]:
            with self.subTest(key=key):
                original = self.run[key]
                self.run[key] = value
                self.assertIsNone(self.check())
                self.run[key] = original
        self.job['conclusion'] = 'success'
        self.assertIsNone(self.check())
        self.job['conclusion'] = 'failure'
        self.assets[0]['expired'] = True
        self.assertIsNone(self.check())
