# Local source dependencies

* `wireguard/`: source from the cached upstream wireguard-go revision
  `v0.0.0-20231211153847-12269c276173` (MIT, WireGuard LLC). Includes the protocol
  engine and supporting packages. Native TUN backends and upstream tests were
  omitted: YggWire supplies OS packet I/O and an overlay UDP Bind. `tun/errors.go`
  declares the adapter-compatible ErrTooManySegments symbol. The nested go.mod
  uses the project's pinned x/crypto, x/net and x/sys. A local Go replacement
  applies regardless of the higher version requested by Yggdrasil's graph;
  that graph version is **not** the provenance of this local source.
* `term/`: golang.org/x/term v0.43.0, copied from Go 1.27.3's cmd/vendor
  (BSD-3-Clause). Supplies the module while gomobile tidies SSH test dependencies;
  it is not imported by the VPN data plane. Includes LICENSE/PATENTS.

All local source replacements are included so every platform can be built from
this directory. No generated module or driver archive is silently substituted
for the upstream version advertised in a download.
