#!/usr/bin/env python3
"""Stage locked pure-Python wheels at build time, including their dist-info licenses."""
import argparse
import hashlib
import json
from pathlib import Path, PurePosixPath
import shutil
import tempfile
import urllib.parse
import urllib.request
import zipfile


def verify_digest(path, expected):
    with path.open('rb') as stream:
        actual = hashlib.file_digest(stream, 'sha256').hexdigest()
    if actual != expected:
        raise ValueError(f'SHA-256 mismatch for {path.name}: expected {expected}, got {actual}')


def cached_download(entry, cache):
    cache.mkdir(parents=True, exist_ok=True)
    name = urllib.parse.unquote(Path(urllib.parse.urlparse(entry['url']).path).name)
    path = cache / name
    if path.exists():
        verify_digest(path, entry['sha256'])
        return path
    print(f'Downloading locked build dependency: {name}', flush=True)
    with tempfile.TemporaryDirectory(prefix='download-', dir=cache) as tmp:
        pending = Path(tmp) / name
        with urllib.request.urlopen(entry['url'], timeout=120) as response, pending.open('wb') as stream:
            shutil.copyfileobj(response, stream)
        verify_digest(pending, entry['sha256'])
        pending.replace(path)
    return path


def prepare_deps(core, cache):
    source = core / 'third_party/workbuddy_daily'
    lock = source.parent / 'workbuddy_daily_wheels.json'
    target = source / 'deps'
    if target.exists():
        raise FileExistsError(target)
    with tempfile.TemporaryDirectory(dir=source) as temporary:
        staged = Path(temporary) / 'deps'
        staged.mkdir()
        shutil.copy2(lock, staged / 'wheels.json')
        for entry in json.loads(lock.read_bytes()):
            url = urllib.parse.urlparse(entry['url'])
            if (url.scheme != 'https' or url.netloc != 'files.pythonhosted.org'
                    or '%' in url.path or not url.path.endswith('-py3-none-any.whl')):
                raise ValueError('expected a universal wheel from PyPI')
            archive = cached_download(entry, cache)
            with zipfile.ZipFile(archive) as wheel:
                for item in wheel.infolist():
                    name = PurePosixPath(item.filename)
                    if (name.is_absolute() or '..' in name.parts or '\\' in item.filename
                            or ':' in item.filename or not name.parts):
                        raise ValueError(f'Unsafe wheel path: {item.filename}')
                    if item.is_dir():
                        continue
                    path = staged.joinpath(*name.parts)
                    path.parent.mkdir(parents=True, exist_ok=True)
                    with path.open('xb') as dest:
                        dest.write(wheel.read(item))
        staged.rename(target)


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('core', type=Path)
    parser.add_argument('--cache-dir', type=Path,
                        default=Path(__file__).resolve().parents[1] / '.build/desktop-cache')
    args = parser.parse_args()
    prepare_deps(args.core, args.cache_dir)
