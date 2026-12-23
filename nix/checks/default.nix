{
  self,
  pkgs,
  formatter,
}:
let
  inherit (pkgs) lib;

  # The program's sources, with the modules it needs, for tests written in Go or that start a Go program.
  withSource =
    name: attrs: script:
    pkgs.hearth.overrideAttrs (old: {
      name = "hearth-${name}";
      nativeBuildInputs = old.nativeBuildInputs ++ attrs.packages or [ ];
      inherit (pkgs.hearth) goModules;
      preBuild = "";
      buildPhase = ''
        runHook preBuild
        export HOME=$TMPDIR
        ${script}
        runHook postBuild
      '';
      installPhase = "touch $out";
      dontFixup = true;
    });

  python = pkgs.python3.withPackages (p: [
    p.pillow
    p.playwright
    p.python-miio
    p.tinytuya
  ]);
in
{
  formatting =
    pkgs.runCommand "hearth-formatting"
      {
        nativeBuildInputs = [ formatter ];
      }
      ''
        cp -r --no-preserve=mode ${self} source
        cd source
        treefmt --ci
        touch $out
      '';

  go = withSource "go" { } ''
    export LD_LIBRARY_PATH=${pkgs.callPackage ../text.nix { }}
    export FONTCONFIG_FILE=${pkgs.makeFontsConf { fontDirectories = [ ]; }}
    cp -r ${../../docs} docs
    cp ${../../README.md} README.md
    go vet ./...
    go test ./...
  '';

  protocols = withSource "protocols" { packages = [ python ]; } ''
    mkdir -p nix
    cp -r ${./.} nix/checks
    python3 nix/checks/tuya.py
    python3 nix/checks/miio.py
  '';

  app =
    pkgs.runCommand "hearth-app"
      {
        nativeBuildInputs = [ python ];
        CHROMIUM = lib.getExe pkgs.chromium;
        FONTCONFIG_FILE = pkgs.makeFontsConf { fontDirectories = [ ]; };
      }
      ''
        export HOME=$TMPDIR
        python3 ${
          lib.fileset.toSource {
            root = ./.;
            fileset = lib.fileset.unions [
              ./app.py
              ./phone.py
              ./screens.py
            ];
          }
        }/app.py ${lib.getExe pkgs.hearth}
        touch $out
      '';

  # A config with a mistake must stop the build of a system. That system's own Go may be too old for Hearth.
  wrong-config =
    let
      system = import pkgs.path {
        inherit (pkgs.stdenv.hostPlatform) system;
        overlays = [ (_: _: { buildGoModule = throw "Hearth is built with the Go of the system"; }) ];
      };
      built =
        (system.nixos {
          imports = [ self.nixosModules.server ];
          services.hearth = {
            enable = true;
            settings = {
              home.timezone = "Europe/Berlin";
              home.location = [
                52.52
                13.4
              ];
              things.lamp.driver = "no-such-driver";
            };
          };
        }).config.services.hearth.configFile;
    in
    pkgs.runCommand "hearth-wrong-config" { failed = pkgs.testers.testBuildFailure built; } ''
      grep -q 'unknown driver "no-such-driver"' $failed/testBuildFailure.log
      touch $out
    '';

  server = pkgs.testers.runNixOSTest {
    imports = [ ./server.nix ];
    defaults.imports = [ self.nixosModules.server ];
  };

  contrib = pkgs.testers.runNixOSTest ./contrib.nix;
}
