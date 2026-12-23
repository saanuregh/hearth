# The web app: the screens compiled to WebAssembly, and Go's loader for it.
{
  lib,
  buildGoModule,
  go,
  brotli,
  zstd,
}:
buildGoModule {
  pname = "hearth-web";
  version = "0.1.0";
  src = import ./source.nix lib;
  vendorHash = import ./vendor-hash.nix;

  nativeBuildInputs = [
    brotli
    zstd
  ];
  env.CGO_ENABLED = 0;
  doCheck = false;

  buildPhase = ''
    runHook preBuild
    GOOS=js GOARCH=wasm go build -trimpath -tags mygo_noinspector -ldflags '-s -w' -o hearth.wasm ./cmd/hearth-web
    runHook postBuild
  '';
  installPhase = ''
    runHook preInstall
    mkdir -p $out
    sh ${../scripts/pack.sh} hearth.wasm $out
    cp ${go}/share/go/lib/wasm/wasm_exec.js $out/
    runHook postInstall
  '';
  dontFixup = true;
}
