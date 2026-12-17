# Components

YggWire application code: GPL-3.0-or-later.

* Yggdrasil Go v0.5.15: LGPLv3 with upstream linking exception (`Yggdrasil.txt`).
* wireguard-go: MIT; see `../third_party/README.md` for the exact source revision
  and `../third_party/wireguard/LICENSE` for its license.
* gVisor: Apache-2.0 (`gVisor-Apache-2.0.txt`).
* Go and golang.org/x libraries: BSD-3-Clause (`Go-BSD.txt`).
* Qt6: LGPLv3, dynamically linked (`Qt-LGPL-3.0.txt`). Linux package bundles
  its ELF dependencies, platform plugins, distribution notices and a font.
* DejaVu Sans: see `DejaVu.txt`.
* AppImage runtime: see `AppImage-runtime.txt`.
* Wintun 0.14.1: official signed driver, normally obtained at first connection.
  Its extracted LICENSE.txt is stored beside the driver. The complete archive
  is verified against SHA-256
  `07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51`.

Build packaging copies license/notice files for actual Go module dependencies
and records local replacements, where applicable. Protocol/crypto components
are reused as source; the application does not reimplement WireGuard crypto.
