#!/usr/bin/env python3
"""Build and package YggWire for Windows 10 x64, on Linux or Windows."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import urllib.request
import zipfile

ROOT = Path(__file__).resolve().parents[1]
VERSION = '0.1.0'
DRIVER_URLS = ('https://files.lainlife.org/wintun.zip',
               'https://www.wintun.net/builds/wintun-0.14.1.zip')
DRIVER_SHA256 = '07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51'


def run(args, env, **kwargs):
    return subprocess.run(args, cwd=ROOT, env=env, check=True, **kwargs)


def driver_archive(args, env):
    supplied = args.wintun_archive or os.environ.get('YGG_WINTUN_ARCHIVE')
    if not supplied and not args.bundle_driver:
        return b''
    path = Path(supplied).expanduser().resolve() if supplied else ROOT / '.tools/wintun-0.14.1.zip'
    if not path.exists():
        if supplied:
            raise SystemExit(f'Archive not found: {path}')
        path.parent.mkdir(parents=True, exist_ok=True)
        partial = path.with_suffix('.part')
        try:
            failures = []
            for source in DRIVER_URLS:
                try:
                    proxy = os.environ.get('YGG_BUILD_PROXY', '')
                    if proxy.startswith(('socks5:', 'socks5h:')):
                        curl = shutil.which('curl')
                        if not curl:
                            raise SystemExit('curl is required for a SOCKS build proxy')
                        run([curl, '--fail', '--location', '--max-time', '45',
                             '--proxy', proxy, '--output', str(partial), source], env)
                    else:
                        with urllib.request.urlopen(source, timeout=45) as src, partial.open('wb') as dst:
                            shutil.copyfileobj(src, dst)
                    data = partial.read_bytes()
                    if hashlib.sha256(data).hexdigest() != DRIVER_SHA256:
                        raise ValueError('Wintun checksum mismatch')
                    partial.replace(path)
                    break
                except (OSError, ValueError, subprocess.CalledProcessError) as exc:
                    failures.append(f'{source}: {exc}')
                    partial.unlink(missing_ok=True)
            else:
                raise SystemExit('Wintun download failed:\n' + '\n'.join(failures))
        finally:
            partial.unlink(missing_ok=True)
    data = path.read_bytes()
    if hashlib.sha256(data).hexdigest() != DRIVER_SHA256:
        raise SystemExit('Wintun checksum mismatch; refusing to embed this archive')
    return data


def licenses(env, stage):
    target = stage / 'licenses'
    shutil.copytree(ROOT / 'licenses', target, dirs_exist_ok=True, copy_function=shutil.copyfile)
    goroot = run(['go', 'env', 'GOROOT'], env, capture_output=True, text=True).stdout.strip()
    go_license = Path(goroot) / 'LICENSE'
    if go_license.exists():
        shutil.copyfile(go_license, target / 'Go-BSD.txt')
    raw = run(['go', 'list', '-deps', '-json', './windows/cmd/yggwire'], env, capture_output=True, text=True).stdout
    dec, index, manifest, seen = json.JSONDecoder(), 0, [], set()
    while index < len(raw):
        index += len(raw[index:]) - len(raw[index:].lstrip())
        if index >= len(raw):
            break
        package, index = dec.raw_decode(raw, index)
        module = package.get('Module', {})
        if not module or module['Path'] in seen:
            continue
        seen.add(module['Path'])
        directory = module.get('Replace', {}).get('Dir') or module.get('Dir')
        if not directory or module.get('Main') or module['Path'] == 'yggwire/android':
            continue
        copied = []
        for path in sorted(Path(directory).iterdir()):
            if path.is_file() and path.name.lower().startswith(('license', 'copying', 'notice')):
                dest = target / 'dependencies' / module['Path'].replace('/', '_') / path.name
                dest.parent.mkdir(parents=True, exist_ok=True)
                shutil.copyfile(path, dest)
                copied.append(str(dest.relative_to(stage)))
        manifest.append({'module': module['Path'], 'version': module.get('Version'), 'replacement': module.get('Replace', {}).get('Path'), 'licenses': copied})
    (target / 'modules.json').write_text(json.dumps(manifest, indent=2) + '\n')


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--bundle-driver', action='store_true', help='Download and embed the official signed Wintun archive')
    parser.add_argument('--wintun-archive', help='Embed an existing official wintun-0.14.1.zip, verified by SHA-256')
    args = parser.parse_args()
    os.chdir(ROOT)
    env = os.environ.copy()
    env['GOFLAGS'] = (env.get('GOFLAGS', '') + ' -buildvcs=false').strip()
    if env.get('YGG_BUILD_PROXY'):
        env['HTTPS_PROXY'] = env['HTTP_PROXY'] = env['YGG_BUILD_PROXY']
    if not shutil.which('go'):
        raise SystemExit('Go 1.26+ is required')
    compiler = shutil.which('llvm-windres') or shutil.which('x86_64-w64-mingw32-windres') or shutil.which('windres')
    if not compiler:
        raise SystemExit('Install LLVM (llvm-windres) or MinGW-w64 (windres) to embed Windows resources')
    archive = driver_archive(args, env)
    native = env.copy()
    native.pop('GOOS', None)
    native.pop('GOARCH', None)
    run(['go', 'test', './core/profile', './core/driver'], native)
    env.update(GOOS='windows', GOARCH='amd64', CGO_ENABLED='0')
    resource = ROOT / 'windows/cmd/yggwire/resources_windows_amd64.syso'
    run([compiler, '--target=pe-x86-64', '--input=windows/assets/yggwire.rc', '--include-dir=windows/assets',
         '--output-format=coff', f'--output={resource}'], env)
    embedded = ROOT / 'core/driver/wintun.zip'
    previous = embedded.read_bytes()
    stage = ROOT / 'build' / f'YggWire-{VERSION}-windows-x64'
    if stage.exists():
        shutil.rmtree(stage)
    stage.mkdir(parents=True)
    try:
        embedded.write_bytes(archive)
        run(['go', 'build', '-trimpath', '-ldflags=-s -w -H=windowsgui',
             '-o', str(stage / 'YggWire.exe'), './windows/cmd/yggwire'], env)
    finally:
        embedded.write_bytes(previous)
    shutil.copyfile(ROOT / 'README.md', stage / 'README.md')
    licenses(env, stage)
    metadata = {'version': VERSION, 'target': 'windows/amd64', 'wintun_bundled': bool(archive),
                'wintun_download_urls': DRIVER_URLS,
                'wintun_archive_sha256': DRIVER_SHA256,
                'go': run(['go', 'version'], env, capture_output=True, text=True).stdout.strip()}
    (stage / 'build-info.json').write_text(json.dumps(metadata, indent=2) + '\n')
    dist = ROOT / 'dist'
    dist.mkdir(exist_ok=True)
    exe = dist / f'YggWire-{VERSION}-windows-x64.exe'
    shutil.copyfile(stage / 'YggWire.exe', exe)
    package = dist / f'YggWire-{VERSION}-windows-x64.zip'
    with zipfile.ZipFile(package, 'w', zipfile.ZIP_DEFLATED) as z:
        for path in sorted(stage.rglob('*')):
            if path.is_file():
                z.write(path, path.relative_to(stage.parent))
    lines = [hashlib.sha256(p.read_bytes()).hexdigest() + '  ' + p.name for p in (exe, package)]
    (dist / 'SHA256SUMS').write_text('\n'.join(lines) + '\n')
    subprocess.run([os.sys.executable, str(ROOT/'scripts/checksums.py')], check=True)
    print(package)
    print('Wintun: ' + ('embedded; no driver download at first launch' if archive else 'downloaded and verified automatically on first connection'))


if __name__ == '__main__':
    main()
