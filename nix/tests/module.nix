{ lib, pkgs, system, yggwireModule, package }:

let
  evaluate = extra: (lib.nixosSystem {
    inherit system;
    modules = [
      yggwireModule
      {
        boot.isContainer = true;
        system.stateVersion = "26.11";
      }
      extra
    ];
  }).config;
  disabled = evaluate { };
  enabled = evaluate {
    services.yggwire.enable = true;
    networking.networkmanager.enable = true;
  };
  networkd = evaluate {
    services.yggwire.enable = true;
    systemd.network.enable = true;
  };
  wrongDNS = evaluate {
    services.yggwire.enable = true;
    networking.networkmanager.enable = true;
    networking.networkmanager.dns = lib.mkForce "none";
  };
  noResolver = evaluate {
    services.yggwire.enable = true;
    services.resolved.enable = lib.mkForce false;
  };
  overridden = evaluate {
    services.yggwire.enable = true;
    services.yggwire.package = pkgs.hello;
  };
  rejectsYggwireConfig = cfg: lib.any
    (a: lib.hasPrefix "YggWire" a.message && !a.assertion)
    cfg.assertions;
in
assert !(disabled.users.groups ? yggwire);
assert enabled.users.groups ? yggwire;
assert lib.elem package enabled.environment.systemPackages;
assert overridden.services.yggwire.package == pkgs.hello;
assert enabled.security.polkit.enable;
assert enabled.security.wrappers.pkexec.enable;
assert enabled.services.resolved.enable;
assert enabled.networking.networkmanager.dns == "systemd-resolved";
assert lib.elem "interface-name:yggwire0" enabled.networking.networkmanager.unmanaged;
assert enabled.networking.firewall.checkReversePath == "loose";
assert enabled.boot.kernel.sysctl."net.ipv4.conf.all.src_valid_mark" == 1;
assert networkd.services.resolved.enable && !networkd.networking.networkmanager.enable;
assert rejectsYggwireConfig wrongDNS;
assert rejectsYggwireConfig noResolver;
pkgs.runCommand "yggwire-nixos-module-check" { } ''
  touch "$out"
''
