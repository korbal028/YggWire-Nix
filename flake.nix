{
  description = "YggWire desktop VPN client and NixOS module";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" ];
      forAllSystems = nixpkgs.lib.genAttrs systems;
    in
    {
      packages = forAllSystems (system:
        let pkgs = import nixpkgs { inherit system; };
        in rec {
          yggwire = pkgs.callPackage ./nix/package.nix { };
          default = yggwire;
        });
      apps = forAllSystems (system: {
        default = {
          type = "app";
          program = "${self.packages.${system}.yggwire}/bin/yggwire";
          meta.description = "YggWire desktop VPN client";
        };
      });
      nixosModules.default = { lib, pkgs, ... }: {
        imports = [ ./nix/module.nix ];
        services.yggwire.package = lib.mkDefault
          self.packages.${pkgs.stdenv.hostPlatform.system}.default;
      };
      nixosModules.yggwire = self.nixosModules.default;
      nixosTests.smoke = nixpkgs.legacyPackages.x86_64-linux.testers.runNixOSTest
        (import ./nix/tests/nixos.nix {
          yggwireModule = self.nixosModules.default;
          package = self.packages.x86_64-linux.default;
        });
      checks = forAllSystems (system: {
        package = self.packages.${system}.yggwire;
        nixos-module = import ./nix/tests/module.nix {
          inherit system;
          inherit (nixpkgs) lib;
          pkgs = nixpkgs.legacyPackages.${system};
          yggwireModule = self.nixosModules.default;
          package = self.packages.${system}.default;
        };
      });
    };
}
