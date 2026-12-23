pkgs:
pkgs.mkShell {
  packages = [
    pkgs.go
    pkgs.brotli
    pkgs.zstd
    (pkgs.python3.withPackages (p: [
      p.fonttools
      p.numpy
      p.pillow
      p.playwright
      p.python-miio
      p.tinytuya
    ]))
  ];
  LD_LIBRARY_PATH = pkgs.callPackage ./text.nix { };
  # Read by scripts/fonts.py and nix/checks/app.py.
  FONTS = pkgs.symlinkJoin {
    name = "hearth-font-sources";
    paths = [
      pkgs.roboto-flex
      pkgs.hanken-grotesk
      pkgs.material-design-icons
    ];
  };
  CHROMIUM = pkgs.lib.getExe pkgs.chromium;
}
