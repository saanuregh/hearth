{
  description = "Hearth: a small, declarative home hub";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs =
    { self, nixpkgs }:
    let
      forAllSystems = nixpkgs.lib.genAttrs [
        "x86_64-linux"
        "aarch64-linux"
      ];
      overlay = final: _prev: {
        hearth-web = final.callPackage ./nix/web.nix { };
        hearth = final.callPackage ./nix/package.nix { };
      };
      pkgsFor =
        system:
        import nixpkgs {
          inherit system;
          overlays = [ overlay ];
        };
    in
    {
      overlays.default = overlay;

      packages = forAllSystems (
        system:
        let
          pkgs = pkgsFor system;
        in
        {
          default = pkgs.hearth;
          inherit (pkgs) hearth hearth-web;
        }
      );

      nixosModules.server =
        { lib, pkgs, ... }:
        {
          imports = [ ./nix/modules/server.nix ];
          # Not built with the system's own packages, whose Go may be too old.
          services.hearth.package = lib.mkDefault self.packages.${pkgs.stdenv.hostPlatform.system}.hearth;
        };

      checks = forAllSystems (
        system:
        import ./nix/checks {
          inherit self;
          pkgs = pkgsFor system;
          formatter = self.formatter.${system};
        }
      );

      formatter = forAllSystems (system: import ./nix/formatter.nix (pkgsFor system));

      devShells = forAllSystems (system: {
        default = import ./nix/shell.nix (pkgsFor system);
      });
    };
}
