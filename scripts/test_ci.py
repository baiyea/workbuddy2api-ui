import contextlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

from ci import classify, gate, scope


SCRIPT = Path(__file__).with_name('ci.py').resolve()


class ClassifyTests(unittest.TestCase):
    def test_documentation_and_templates_do_not_require_extra_jobs(self):
        for path in ('README.md', 'AGENTS.md', 'docs/api.md', 'docs/design/AGENTS.md',
                     '.github/pull_request_template.md', 'desktop/README.md',
                     'desktop/docs/verification.md'):
            with self.subTest(path=path):
                self.assertEqual(classify([path]), (False, False))

    def test_deployment_and_desktop_paths_select_their_jobs(self):
        for path in ('deploy/a', '.dockerignore', 'docker-compose.yml', 'docker-compose.build.yaml'):
            with self.subTest(path=path):
                self.assertEqual(classify([path]), (True, False))
        self.assertEqual(classify(['desktop/src/lib.rs']), (False, True))
        self.assertEqual(classify(['desktop/src/lib.rs', 'deploy/a']), (True, True))

    def test_empty_or_unrecognized_changes_require_all_jobs(self):
        self.assertEqual(classify([]), (True, True))
        for path in ('upstream/a', 'extensions/a', 'patches/a', 'console/a', 'scripts/a',
                     '.github/workflows/ci.yml', 'LICENSE', 'new/a', 'desktop.md', 'docs/a.sh'):
            with self.subTest(path=path):
                self.assertEqual(classify([path]), (True, True))


class ScopeTests(unittest.TestCase):
    def setUp(self):
        self.repo = Path(self.enterContext(tempfile.TemporaryDirectory())).resolve()
        self.enterContext(contextlib.chdir(self.repo))
        self.git('init', '--quiet')

    def git(self, *args):
        result = subprocess.run(
            ['git', '-c', 'user.name=CI Test', '-c', 'user.email=ci@example.invalid', *args],
            check=True, capture_output=True, text=True,
        )
        return result.stdout.strip()

    def add(self, path):
        path = Path(path)
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text('one line\n', encoding='utf-8')

    def commit(self):
        self.git('add', '-A')
        self.git('commit', '--quiet', '--no-gpg-sign', '-m', 'fixture')
        return self.git('rev-parse', 'HEAD')

    def test_rename_across_directories_preserves_both_paths(self):
        filename = '改动 (draft) & test.rs'
        if os.name != 'nt':
            filename = '改动\t(draft)\n& test.rs'
        self.add(f'desktop/{filename}')
        base = self.commit()
        self.git('config', 'diff.renames', 'true')
        Path('deploy').mkdir()
        self.git('mv', f'desktop/{filename}', f'deploy/{filename}')
        self.assertEqual(scope(base, self.commit()), (True, True))

    def test_deletion_triggers_the_removed_paths_job(self):
        self.add('desktop/src/lib.rs')
        base = self.commit()
        Path('desktop/src/lib.rs').unlink()
        self.assertEqual(scope(base, self.commit()), (False, True))

    def test_missing_history_or_empty_diff_requires_all_jobs(self):
        self.add('README.md')
        head = self.commit()
        missing = '1' * len(head)
        for base, tip in (('', head), ('0' * len(head), head), (missing, head), (head, missing), (head, head)):
            with self.subTest(base=base, head=tip):
                self.assertEqual(scope(base, tip), (True, True))

    def test_git_errors_are_not_treated_as_missing_history(self):
        self.add('README.md')
        head = self.commit()
        with tempfile.TemporaryDirectory() as outside, contextlib.chdir(outside):
            with self.assertRaises(subprocess.CalledProcessError):
                scope(head, head)

    def test_scope_cli_writes_lowercase_outputs_and_manual_run_is_full(self):
        self.add('README.md')
        base = self.commit()
        filename = '改动 & test.md' if os.name == 'nt' else '改动\t&\n test.md'
        self.add(f'docs/{filename}')
        head = self.commit()
        output = self.repo / 'github.output'
        for event, expected in (('push', 'false'), ('workflow_dispatch', 'true')):
            with self.subTest(event=event):
                output.write_text('existing=kept\n', encoding='utf-8')
                subprocess.run(
                    [sys.executable, str(SCRIPT), 'scope'], check=True, capture_output=True,
                    env={**os.environ, 'BASE_SHA': base, 'GITHUB_SHA': head,
                         'GITHUB_OUTPUT': str(output), 'GITHUB_EVENT_NAME': event},
                )
                self.assertEqual(output.read_text(encoding='utf-8'),
                                 f'existing=kept\ndocker={expected}\ndesktop={expected}\n')


def needs_for(outputs, docker, desktop):
    return {'scope': {'result': 'success', 'outputs': outputs},
            'checks': {'result': 'success', 'outputs': {}},
            'docker': {'result': docker, 'outputs': {}},
            'desktop': {'result': desktop, 'outputs': {}}}


class GateTests(unittest.TestCase):
    def test_success_requires_each_jobs_expected_result(self):
        needs = needs_for({'docker': 'true', 'desktop': 'false'}, 'success', 'skipped')
        self.assertTrue(gate(needs))
        for job, expected in (('scope', 'success'), ('checks', 'success'),
                              ('docker', 'success'), ('desktop', 'skipped')):
            for result in ('success', 'skipped', 'failure', 'cancelled', 'unexpected', None):
                with self.subTest(job=job, result=result):
                    if result == expected:
                        continue
                    candidate = {**needs, job: {**needs[job], 'result': result}}
                    if result is None:
                        del candidate[job]['result']
                    self.assertFalse(gate(candidate))
            with self.subTest(job=job, result='missing job'):
                self.assertFalse(gate({key: value for key, value in needs.items() if key != job}))

        needs = needs_for({'docker': 'false', 'desktop': 'true'}, 'skipped', 'success')
        self.assertTrue(gate(needs))
        needs['desktop']['result'] = 'skipped'
        self.assertFalse(gate(needs))

    def test_missing_and_noncanonical_outputs_are_rejected(self):
        for outputs in ({}, {'docker': 'false'}, {'desktop': 'false'}, None, [],
                        {'docker': False, 'desktop': 'false'},
                        {'docker': 'False', 'desktop': 'false'},
                        {'docker': 'false', 'desktop': '0'}):
            with self.subTest(outputs=outputs):
                self.assertFalse(gate(needs_for(outputs, 'skipped', 'skipped')))
        self.assertFalse(gate(None))

    def test_gate_cli_status_matches_verdict_and_rejects_invalid_json(self):
        needs = needs_for({'docker': 'false', 'desktop': 'false'}, 'skipped', 'skipped')
        invalid_needs = {**needs, 'checks': {'result': 'cancelled'}}
        for payload, expected in ((json.dumps(needs), 0), (json.dumps(invalid_needs), 1), ('{', 1)):
            result = subprocess.run([sys.executable, str(SCRIPT), 'gate'], capture_output=True,
                                    env={**os.environ, 'NEEDS': payload})
            self.assertEqual(result.returncode, expected)
            if expected:
                self.assertTrue(result.stderr)
