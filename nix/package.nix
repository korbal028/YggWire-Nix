{ lib, stdenv, callPackage, cmake, ninja, makeWrapper, qt6
, iproute2, nftables, procps, shadow, systemd
}:

let
  core = callPackage ./core.nix { };
  # pkexec replaces the caller's environment. Set a complete, fixed PATH in
  # the helper itself so the privileged process cannot pick user executables.
  helperPath = lib.makeBinPath [ iproute2 nftables procps shadow systemd ];
in
stdenv.mkDerivation {
  pname = "yggwire";
  version = "0.1.0";
  src = import ./source.nix { inherit lib; };
  sourceRoot = "source/desktop";

  nativeBuildInputs = [ cmake ninja makeWrapper qt6.wrapQtAppsHook ];
  buildInputs = [ qt6.qtbase qt6.qtwayland ];
  cmakeFlags = [ "-DYGGWIRE_PKEXEC=/run/wrappers/bin/pkexec" ];

  postInstall = ''
    mkdir -p "$out/libexec"
    makeWrapper ${core}/bin/yggwire-core "$out/libexec/yggwire-core" \
      --set PATH ${helperPath}
    mkdir -p "$out/share/licenses/yggwire"
    cp -r ${../licenses}/. "$out/share/licenses/yggwire/"

    mkdir -p "$out/share/polkit-1/actions"
    substitute ${./org.yggwire.vpn.policy.in} \
      "$out/share/polkit-1/actions/org.yggwire.vpn.policy" \
      --subst-var-by helper "$out/libexec/yggwire-core"
  '';

  passthru = { inherit core; };
  meta = {
    description = "WireGuard VPN through embedded Yggdrasil";
    license = lib.licenses.gpl3Plus;
    platforms = lib.platforms.linux;
    mainProgram = "yggwire";
  };
}
