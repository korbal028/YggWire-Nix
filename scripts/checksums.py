#!/usr/bin/env python3
from pathlib import Path
import hashlib
root=Path(__file__).resolve().parents[1]/'dist'
paths=sorted(p for p in root.iterdir() if p.is_file() and p.suffix.lower() in ['.exe','.zip','.appimage','.apk'])
(root/'SHA256SUMS').write_text(''.join(hashlib.sha256(p.read_bytes()).hexdigest()+'  '+p.name+'\n' for p in paths))
