import json
import hashlib
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest
import zipfile

import overlay

ROOT = Path(__file__).resolve().parents[1]


class DailySnapshotTests(unittest.TestCase):
    def test_materialized_schedule_in_beijing_time(self):
        with tempfile.TemporaryDirectory() as d:
            core = Path(d) / 'core'
            overlay.materialize(ROOT, core)
            schedule = core / 'internal/scheduler/daily_times.json'
            self.assertTrue(schedule.is_file())
            self.assertEqual(json.loads(schedule.read_bytes()), ['07:17', '12:17', '23:37'])

    def test_rejects_changed_source_and_extra_files(self):
        for name in ('workbuddy_daily.py', 'unlisted.py', 'LICENSE'):
            with self.subTest(name=name), tempfile.TemporaryDirectory() as d:
                snapshot = Path(d) / 'daily'
                shutil.copytree(ROOT / 'extensions/third_party/workbuddy_daily', snapshot)
                (snapshot / name).write_bytes(b'tampered')
                with self.assertRaises(ValueError):
                    overlay.verify_daily(snapshot)

    def test_unsupported_or_duplicate_schedules_fail_closed(self):
        workflow = 'on:\n  schedule:\n    - cron: "17 4 * * *"\n'
        for entry in ('- cron: "1 2 * * 1"', '- cron: "60 7 * * *"',
                      '- cron: "20 24 * * *"', '- cron: "17 4 * * *"',
                      '  timezone: Asia/Shanghai', '- cron: "*/2 * * * *"'):
            with self.subTest(entry=entry), self.assertRaises(ValueError):
                overlay.daily_times(workflow + '    ' + entry)
        with self.assertRaises(ValueError):
            overlay.daily_times('on:\n  workflow_dispatch:\n')


class LockedWheelTests(unittest.TestCase):
    def test_cached_wheel_preserves_license_and_rejects_tampering(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            wheel = root / 'demo-1.0-py3-none-any.whl'
            license = 'demo-1.0.dist-info/licenses/LICENSE'
            with zipfile.ZipFile(wheel, 'w') as archive:
                archive.writestr('demo/__init__.py', b'')
                archive.writestr(license, b'original')
            lock = root / 'third_party/workbuddy_daily_wheels.json'
            snapshot = root / 'third_party/workbuddy_daily'
            snapshot.mkdir(parents=True)
            lock.write_text(json.dumps([{
                'url': 'https://files.pythonhosted.org/' + wheel.name,
                'sha256': hashlib.sha256(wheel.read_bytes()).hexdigest(),
            }]))
            command = [sys.executable, str(ROOT / 'scripts/daily_deps.py'), str(root), '--cache-dir', str(root)]
            result = subprocess.run(command, capture_output=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual((snapshot / 'deps' / license).read_bytes(), b'original')
            shutil.rmtree(snapshot / 'deps')
            wheel.write_bytes(b'changed')
            result = subprocess.run(command, capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn(b'SHA-256', result.stderr)
            self.assertFalse((snapshot / 'deps').exists())
