{ lib, buildGoModule }:

buildGoModule {
  pname = "yggwire-core";
  version = "0.1.0";
  src = import ./source.nix { inherit lib; };
  vendorHash = "sha256-7zFcrnMcmh3M0f3DZBJAiYH4m27JXME0oevRL3sqyDs=";
  subPackages = [ "cmd/yggwire-core" ];
  env.CGO_ENABLED = 0;
  ldflags = [ "-s" "-w" ];

  checkPhase = ''
    runHook preCheck
    go test ./core/... ./cmd/...
    runHook postCheck
  '';

  meta = {
    description = "WireGuard over embedded Yggdrasil, Linux backend";
    license = lib.licenses.gpl3Plus;
    platforms = lib.platforms.linux;
  };
}
