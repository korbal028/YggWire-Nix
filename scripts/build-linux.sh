#!/usr/bin/env bash
set -euo pipefail
project_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
cd "$project_dir"
export GOFLAGS="${GOFLAGS:+$GOFLAGS }-buildvcs=false"
cmake -S desktop -B desktop/build -G Ninja -DCMAKE_BUILD_TYPE=Release
cmake --build desktop/build
CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o desktop/build/yggwire-core ./cmd/yggwire-core
python3 scripts/package-linux.py --runtime desktop/vendor/runtime-x86_64

python3 scripts/checksums.py
