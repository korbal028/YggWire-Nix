#!/usr/bin/env python3
"""Bundle an already-built Qt GUI + engines into an x86_64 AppImage, offline."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess

ROOT = Path(__file__).resolve().parents[1] / 'desktop'
parser = argparse.ArgumentParser(description=__doc__)


parser.add_argument('--runtime', required=True, type=Path, help='Type-2 x86_64 AppImage runtime (SquashFS-capable)')
parser.add_argument('--qt-plugins', type=Path, default=Path('/usr/lib/qt6/plugins'))
args = parser.parse_args()
appdir = ROOT / 'build' / 'YggWire.AppDir'
if appdir.exists(): shutil.rmtree(appdir)
for folder in ['usr/bin', 'usr/lib', 'usr/libexec', 'usr/plugins', 'usr/share/yggwire', 'usr/share/licenses']:
    (appdir / folder).mkdir(parents=True)

def copy(source, destination):
    shutil.copy2(source, destination, follow_symlinks=True)

for source,name,folder in [(ROOT/'build/yggwire','yggwire','usr/bin'),(ROOT/'build/yggwire-core','yggwire-core','usr/libexec')]:
    copy(source,appdir/folder/name)
    (appdir/folder/name).chmod(0o755)

# Qt platform plugins and all their ELF dependencies, including a matched loader/libc.
plugins = ['platforms/libqxcb.so', 'platforms/libqwayland.so', 'platforms/libqoffscreen.so',
           'platforms/libqwayland-generic.so', 'platforms/libqwayland-egl.so',
           'xcbglintegrations/libqxcb-glx-integration.so', 'imageformats/libqsvg.so']
for name in plugins:
    source = args.qt_plugins/name
    if source.exists():
        (appdir/'usr/plugins'/name).parent.mkdir(parents=True, exist_ok=True)
        copy(source, appdir/'usr/plugins'/name)
# Wayland Qt releases sometimes load a shell integration plugin dynamically.
for category in ['wayland-shell-integration', 'wayland-decoration-client', 'wayland-graphics-integration-client']:
    source = args.qt_plugins/category
    if source.is_dir(): shutil.copytree(source, appdir/'usr/plugins'/category)
seen = set()
bundled_sources = []
def dependencies(binary):
    report = subprocess.run(['ldd', str(binary)], text=True, capture_output=True)
    for line in report.stdout.splitlines():
        if 'not found' in line: raise RuntimeError(f'Missing dependency: {line}')
        match = re.search(r'(?:=>\s+)?(/\S+)\s+\(', line)
        if not match: continue
        source = Path(match[1]); name = source.name
        if name in seen: continue
        seen.add(name)
        bundled_sources.append(source)
        copy(source, appdir/'usr/lib'/name)
        dependencies(source)
for binary in list((appdir/'usr/bin').iterdir()) + list((appdir/'usr/plugins').rglob('*.so')):
    dependencies(binary)
# Provide a font without requiring font packages or writing a host font cache.
copy(ROOT/'assets/DejaVuSans.ttf', appdir/'usr/share/yggwire/DejaVuSans.ttf')
shutil.copytree(ROOT.parent/'licenses', appdir/'usr/share/licenses', dirs_exist_ok=True)
# Collect distribution notices for bundled shared libraries on Arch build hosts.
if shutil.which('pacman'):
    packages = set()
    for source in bundled_sources:
        report = subprocess.run(['pacman','-Qqo',str(source)],text=True,capture_output=True)
        packages.update(report.stdout.split())
    for name in packages:
        source = Path('/usr/share/licenses')/name
        if source.is_dir(): shutil.copytree(source, appdir/'usr/share/licenses/system'/name, dirs_exist_ok=True)
copy(ROOT/'assets/yggwire.desktop', appdir/'yggwire.desktop')
copy(ROOT/'assets/yggwire.svg', appdir/'yggwire.svg')
copy(ROOT/'assets/yggwire.svg', appdir/'.DirIcon')
copy(ROOT/'assets/AppRun', appdir/'AppRun');(appdir/'AppRun').chmod(0o755)
output = ROOT.parent/'dist/YggWire-0.1.0-x86_64.AppImage';output.parent.mkdir(exist_ok=True)
filesystem=ROOT/'build/yggwire.squashfs'
subprocess.run(['mksquashfs',str(appdir),str(filesystem),'-noappend','-comp','zstd','-processors','1','-all-root'],check=True,stdout=subprocess.DEVNULL)
with output.open('wb') as target:
    with args.runtime.open('rb') as source:shutil.copyfileobj(source,target)
    with filesystem.open('rb') as source:shutil.copyfileobj(source,target)
output.chmod(0o755)
print(output)
print('SHA256:',hashlib.sha256(output.read_bytes()).hexdigest())
