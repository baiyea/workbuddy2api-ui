#!/usr/bin/env python3
"""Detect a desktop release or apply its tag to the build manifests."""
import argparse
import json
from pathlib import Path
import re
import subprocess
import tomllib


def parse_tag(tag):
    number = r'(0|[1-9][0-9]*)'
    match = re.fullmatch(rf'v{number}\.{number}\.{number}(?:-(?:alpha|beta|rc)\.{number})?', tag)
    if not match or any(int(value) > 65535 for value in match.groups() if value is not None):
        raise ValueError('Expected vX.Y.Z or vX.Y.Z-{alpha|beta|rc}.N; numbers must be 0..65535')
    return tag[1:]


def changed_tag(before):
    def git(*args):
        return subprocess.check_output(['git', *args]).strip()

    def version_at(revision):
        return json.loads(git('show', f'{revision}:desktop/tauri.conf.json'))['version']

    version = version_at('HEAD')
    if version == version_at(before):
        return ''
    tag = f'v{version}'
    parse_tag(tag)
    if git('tag', '--list', tag):
        target = git('rev-parse', f'refs/tags/{tag}^{{commit}}')
        if target != git('rev-parse', 'HEAD'):
            raise ValueError(f'{tag} already points to another commit. Choose a new version.')
    return tag


def set_version(desktop, tag):
    version = parse_tag(tag)
    changes = {}
    for name in ('tauri.conf.json', 'package.json', 'package-lock.json'):
        path = desktop / name
        value = json.loads(path.read_text(encoding='utf-8'))
        value['version'] = version
        if name == 'package-lock.json':
            value['packages']['']['version'] = version
        changes[path] = json.dumps(value, indent=2, ensure_ascii=False) + '\n'
    for name, header in (
        ('Cargo.toml', r'\[package\]'),
        ('Cargo.lock', r'\[\[package\]\]'),
    ):
        path = desktop / name
        content = path.read_text(encoding='utf-8')
        pattern = rf'({header}\nname = "wb2api-desktop"\nversion = ")[^"]+("\n)'
        content, count = re.subn(pattern, lambda match: match[1] + version + match[2], content)
        if count != 1:
            raise ValueError(f'Expected exactly one wb2api-desktop package version in {name}')
        tomllib.loads(content)
        changes[path] = content
    # Validate every input before changing any file; dependency versions stay locked.
    for path, content in changes.items():
        path.write_text(content, encoding='utf-8', newline='\n')
    return version


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument('--tag')
    mode.add_argument('--changed-since', metavar='COMMIT')
    args = parser.parse_args()
    if args.changed_since is not None:
        print(changed_tag(args.changed_since))
    else:
        print(set_version(Path(__file__).resolve().parents[1], args.tag))
