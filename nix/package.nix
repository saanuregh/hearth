{
  lib,
  buildGoModule,
  hearth-web,
}:
buildGoModule {
  pname = "hearth";
  version = "0.1.0";
  src = import ./source.nix lib;
  vendorHash = import ./vendor-hash.nix;

  env.CGO_ENABLED = 0;
  subPackages = [ "cmd/hearth" ];
  ldflags = [
    "-s"
    "-w"
  ];
  preBuild = ''
    install -m 644 ${hearth-web}/* internal/server/app/
  '';
  doCheck = false; # nix/checks runs the tests, which need far more than the program

  meta = {
    description = "Small, declarative home hub";
    homepage = "https://github.com/saanuregh/hearth";
    license = lib.licenses.mit;
    mainProgram = "hearth";
    platforms = lib.platforms.linux;
  };
}
