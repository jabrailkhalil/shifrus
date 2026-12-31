"""Offline regression tests for engine discovery and the promotion gate."""
import copy
import hashlib
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import assemble
import build


class EngineTests(unittest.TestCase):
    def test_new_engine_is_selected_without_updating_shifrus_version(self):
        for platform,(repo,prefix,suffix) in assemble.REPOS.items():
            with self.subTest(platform=platform):
                tag='2099.3.1'
                release={'tag_name':tag,'draft':False,'prerelease':False,'assets':[
                    {'name':prefix+tag+'.irrelevant','digest':'other'},
                    {'name':prefix+tag+'.'+suffix,'digest':'sha256:'+'1'*64}]}
                with patch.object(assemble,'fetch',return_value=json.dumps(release).encode()) as request:
                    spec=assemble.resolve(platform)
                self.assertEqual(spec['version'],tag)
                self.assertEqual(spec['sha256'],'1'*64)
                self.assertIn('/'+repo+'/releases/latest',request.call_args.args[0])

    def test_unreviewed_or_stale_inputs(self):
        for tag,draft,preview in [('9999.0.0',True,False),('9999.0.0',False,True),
                                   ('0.0.1',False,False),('1.78.2',False,False)]:
            release={'tag_name':tag,'draft':draft,'prerelease':preview,
                     'assets':[{'name':'uBlock0_'+tag+'.firefox.signed.xpi','digest':'sha256:'+'0'*64}]}
            with patch.object(assemble,'fetch',return_value=json.dumps(release).encode()):
                with self.assertRaises(ValueError):
                    assemble.resolve('Firefox')

    def test_bad_bytes_never_cached(self):
        with tempfile.TemporaryDirectory() as tmp:
            with patch.object(assemble,'fetch',return_value=b'corrupt'):
                with self.assertRaisesRegex(ValueError,'SHA-256'):
                    assemble.retrieve('Chrome',assemble.LOCK['Chrome'],Path(tmp))
            self.assertEqual(list(Path(tmp).iterdir()),[])

    def test_review_changed_upstream_permissions_and_layout(self):
        spec=assemble.LOCK['Chrome']
        mf=dict(version=spec['version'],manifest_version=3,permissions=spec['permissions']+['history'])
        with self.assertRaisesRegex(ValueError,'new upstream access'):
            assemble.compose('Chrome',spec,{'manifest.json':json.dumps(mf).encode()})
        with self.assertRaises(ValueError):
            assemble.replace('ambiguous ambiguous','ambiguous','new')

    def test_failed_smoke_preserves_previous_working_pair(self):
        with tempfile.TemporaryDirectory() as tmp:
            dest=Path(tmp)
            old=json.dumps({'folder':'previous','engines':assemble.LOCK})
            (dest/'current.json').write_text(old)
            def fake(folder,*args):
                (folder/'build.json').write_text(json.dumps(assemble.LOCK))
            with patch.object(build,'build',side_effect=fake),patch.object(build,'smoke',side_effect=RuntimeError('fixture')):
                with self.assertRaisesRegex(RuntimeError,'fixture'):
                    build.checked_build(dest,dest)
            self.assertEqual((dest/'current.json').read_text(),old)
            self.assertEqual([f.name for f in dest.iterdir()],['current.json'])

    def test_downgrade_and_same_version_replacement(self):
        old=copy.deepcopy(assemble.LOCK)
        build.validate_upgrade(old,assemble.LOCK)
        old['Chrome']['sha256']=hashlib.sha256(b'unexpected').hexdigest()
        with self.assertRaisesRegex(ValueError,'changed'):
            build.validate_upgrade(old,assemble.LOCK)
        old['Chrome']['version']='2099.9.9'
        with self.assertRaisesRegex(ValueError,'backwards'):
            build.validate_upgrade(old,assemble.LOCK)


if __name__=='__main__':
    unittest.main()
