#!/usr/bin/env python3
"""Select supplemental CI jobs and verify the required workflow results."""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import sys


ALL_CHECKS = (True, True)
DOCUMENTATION = {'README.md', 'AGENTS.md', '.github/pull_request_template.md', 'desktop/README.md'}


def classify(paths):
    docker = desktop = changed = False
    for path in paths:
        changed = True
        if path in DOCUMENTATION or (path.startswith(('docs/', 'desktop/docs/')) and path.endswith('.md')):
            continue
        if (path.startswith('deploy/') or path == '.dockerignore'
                or re.fullmatch(r'(?:docker-)?compose(?:\.[^/]+)?\.ya?ml', path)):
            docker = True
        elif path.startswith('desktop/'):
            desktop = True
        else:
            return ALL_CHECKS
    return (docker, desktop) if changed else ALL_CHECKS


def resolve_commit(revision):
    if not revision:
        return None
    result = subprocess.run(
        ['git', 'rev-parse', '--verify', '--quiet', '--end-of-options', f'{revision}^{{commit}}'],
        capture_output=True,
    )
    if result.returncode == 1 and not result.stderr:
        return None
    result.check_returncode()
    return result.stdout.decode('ascii').strip()


def scope(base, head):
    base_commit, head_commit = resolve_commit(base), resolve_commit(head)
    if not base_commit or not head_commit:
        return ALL_CHECKS
    # Treat a rename as a deletion and an addition so both paths affect scope.
    result = subprocess.run(
        ['git', 'diff', '--name-only', '-z', '--no-renames', '--no-relative',
         '--no-ext-diff', '--ignore-submodules=none', base_commit, head_commit, '--'],
        check=True, capture_output=True,
    )
    return classify(os.fsdecode(path) for path in result.stdout.split(b'\0') if path)


def gate_error(needs):
    if not isinstance(needs, dict):
        return 'NEEDS must be a JSON object'

    scope_job = needs.get('scope')
    outputs = scope_job.get('outputs') if isinstance(scope_job, dict) else None
    if not isinstance(outputs, dict):
        return 'Missing scope outputs'

    expected_results = {'scope': 'success', 'checks': 'success'}
    for job in ('docker', 'desktop'):
        output = outputs.get(job)
        if output not in ('true', 'false'):
            return f'Scope output {job} must be "true" or "false", got {output!r}'
        expected_results[job] = 'success' if output == 'true' else 'skipped'

    for job, expected in expected_results.items():
        details = needs.get(job)
        actual = details.get('result') if isinstance(details, dict) else None
        if actual != expected:
            return f'Job {job} must be {expected}, got {actual!r}'
    return None


def gate(needs):
    return gate_error(needs) is None


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('command', choices=('scope', 'gate'))
    args = parser.parse_args()
    try:
        if args.command == 'scope':
            if os.environ.get('GITHUB_EVENT_NAME') == 'workflow_dispatch':
                required = ALL_CHECKS
            else:
                required = scope(os.environ.get('BASE_SHA'), os.environ.get('GITHUB_SHA'))
            with Path(os.environ['GITHUB_OUTPUT']).open('a', encoding='utf-8', newline='\n') as output:
                for job, enabled in zip(('docker', 'desktop'), required):
                    line = f'{job}={str(enabled).lower()}'
                    print(line, file=output)
                    print(line)
        else:
            error = gate_error(json.loads(os.environ['NEEDS']))
            if error:
                print(error, file=sys.stderr)
                return 1
    except subprocess.CalledProcessError as error:
        print(f'CI scope could not read the Git comparison: {error}', file=sys.stderr)
        if error.stderr:
            print(error.stderr.decode(errors='replace').strip(), file=sys.stderr)
        return 1
    except (KeyError, OSError, ValueError) as error:
        print(f'CI {args.command} failed: {error}', file=sys.stderr)
        return 1
    return 0


if __name__ == '__main__':
    raise SystemExit(main())
