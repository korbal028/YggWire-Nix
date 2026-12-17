#!/usr/bin/env python3
"""Create a standalone source archive for a remote Nix flake input."""
import gzip
import hashlib
from pathlib import Path
import tarfile

root = Path(__file__).resolve().parents[1]
output = root / 'dist' / 'yggwire-nix-0.1.0.tar.gz'
output.parent.mkdir(exist_ok=True)
paths = [
    'flake.nix', 'flake.lock', 'default.nix', 'go.mod', 'go.sum',
    'README.md', 'NIXOS.md', '.gitignore', 'nix', 'cmd', 'core',
    'third_party', 'licenses', 'desktop/CMakeLists.txt', 'desktop/src',
    'desktop/assets', 'tests', 'scripts/package-nix-source.py',
]

def metadata(info):
    if '__pycache__' in Path(info.name).parts or info.name.endswith('.pyc'):
        return None
    info.uid = info.gid = 0
    info.uname = info.gname = 'root'
    info.mtime = 0
    return info

with output.open('wb') as raw:
    with gzip.GzipFile(filename='', fileobj=raw, mode='wb', mtime=0) as compressed:
        with tarfile.open(fileobj=compressed, mode='w') as archive:
            for path in paths:
                archive.add(root / path, arcname='yggwire-nix/' + path, filter=metadata)
checksum = hashlib.sha256(output.read_bytes()).hexdigest()
(output.parent / 'SHA256SUMS').write_text(f'{checksum}  {output.name}\n')
print(output)
print(f'SHA256: {checksum}')
