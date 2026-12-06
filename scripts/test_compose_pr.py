import hashlib
import os
import unittest
from unittest.mock import call, patch

import compose_pr
from release import REPOSITORY


class ComposePRTests(unittest.TestCase):
    @patch.dict(os.environ, GITHUB_REPOSITORY_OWNER='example', GITHUB_REPOSITORY='example/repo',
                GITHUB_SERVER_URL='https://github.com', GITHUB_RUN_ID='12')
    def test_retry_reuses_only_the_exact_commit(self):
        pr = {'head': {'sha': 'head', 'repo': {'full_name': 'example/repo'}}, 'merged_at': None}
        for tree in ('verified', 'unrelated'):
            with self.subTest(tree=tree), patch.object(compose_pr, 'api') as api:
                api.side_effect = [[pr], {'object': {'sha': 'base'}}, {'tree': {'sha': 'original'}},
                                   {'sha': 'verified'}, {'tree': {'sha': tree}, 'parents': [{'sha': 'base'}]}]
                if tree == 'verified':
                    self.assertEqual(compose_pr.propose('base', '1790000000', 'updated'), pr)
                else:
                    with self.assertRaises(RuntimeError):
                        compose_pr.propose('base', '1790000000', 'updated')
                self.assertFalse(any(c.args[0] in ('pulls', 'git/refs') for c in api.call_args_list))

    def test_verified_pair_only(self):
        original = ''.join(f'    image: {REPOSITORY}:wb2api-{name}-1780000000\n'
                           for name in ('core', 'webui')) + '    restart: always\n'
        stamp = '1790000000'
        expected = original.replace('1780000000', stamp)
        digest = hashlib.sha256(expected.encode()).hexdigest()
        self.assertEqual(compose_pr.verified_compose(original, stamp, digest), expected)
        for text, version in [(original, 'invalid'), (original, '1770000000'), (expected, stamp),
                              (original + original, stamp), (original.replace('webui', 'core'), stamp),
                              (original.replace('always', 'no'), stamp)]:
            with self.subTest(text=text, version=version), self.assertRaises((ValueError, RuntimeError)):
                compose_pr.verified_compose(text, version, digest)

    def test_merge_requires_success_for_unchanged_head_and_base(self):
        pr = {'state': 'open', 'head': {'sha': 'head'}, 'base': {'ref': 'main', 'sha': 'base'}}
        for result, current in [('success', pr), ('failure', pr), ('skipped', pr),
                                ('success', dict(pr, head={'sha': 'changed'})),
                                ('success', dict(pr, base={'ref': 'main', 'sha': 'moved'})),
                                ('success', dict(pr, state='closed'))]:
            with self.subTest(result=result, pr=current), patch.object(compose_pr, 'api') as api:
                gate = {'name': 'CI gate', 'app': {'slug': 'github-actions'}, 'head_sha': 'head',
                        'status': 'completed', 'conclusion': result}
                api.side_effect = [{'check_runs': [gate]}, current, {'merged': True, 'sha': 'merged'}]
                merge = call('pulls/8/merge', 'PUT', {'sha': 'head', 'merge_method': 'squash'})
                if current == pr and result == 'success':
                    compose_pr.merge_after_checks(8, 'head', 'base')
                    self.assertIn(merge, api.call_args_list)
                else:
                    with self.assertRaises(RuntimeError):
                        compose_pr.merge_after_checks(8, 'head', 'base')
                    self.assertNotIn(merge, api.call_args_list)

    def test_no_gate_from_actions_times_out_without_merging(self):
        with patch.object(compose_pr, 'api') as api, patch('time.sleep'):
            api.return_value = {'check_runs': [{'name': 'CI gate', 'app': {'slug': 'other'},
                                               'head_sha': 'head', 'conclusion': 'success'}]}
            with self.assertRaises(TimeoutError):
                compose_pr.merge_after_checks(8, 'head', 'base')
            self.assertTrue(all(c.args[0].startswith('commits/head/') for c in api.call_args_list))
