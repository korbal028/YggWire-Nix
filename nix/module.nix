{ config, lib, pkgs, options, ... }:

let
  cfg = config.services.yggwire;
in
{
  options.services.yggwire = {
    enable = lib.mkEnableOption "the YggWire desktop VPN client";
    package = lib.mkOption {
      type = lib.types.package;
      default = pkgs.callPackage ./package.nix { };
      defaultText = lib.literalExpression "pkgs.callPackage ./package.nix { }";
      description = "YggWire package to install.";
    };
  };

  config = lib.mkIf cfg.enable {
    environment.systemPackages = [ cfg.package ];
    users.groups.yggwire = { };
    boot.kernelModules = [ "tun" ];
    boot.kernel.sysctl."net.ipv4.conf.all.src_valid_mark" = 1;

    # Older NixOS releases enabled pkexec with polkit; newer releases require
    # an explicit opt-in. Policies are picked up from systemPackages.
    security.polkit = { enable = true; }
      // lib.optionalAttrs (options.security.polkit ? enablePkexecWrapper) {
        enablePkexecWrapper = true;
      };
    services.resolved.enable = true;
    networking.networkmanager.dns = lib.mkIf config.networking.networkmanager.enable
      (lib.mkDefault "systemd-resolved");
    networking.networkmanager.unmanaged = [ "interface-name:yggwire0" ];
    # Policy routing through the VPN changes the return interface. Keep
    # source validation, but permit asymmetric routes (as with other VPNs).
    networking.firewall.checkReversePath = lib.mkDefault "loose";

    assertions = [
      {
        assertion = config.services.resolved.enable;
        message = "YggWire on NixOS requires services.resolved.enable = true.";
      }
      {
        assertion = !config.networking.networkmanager.enable
          || config.networking.networkmanager.dns == "systemd-resolved";
        message = "YggWire requires networking.networkmanager.dns = \"systemd-resolved\".";
      }
    ];
  };
}
