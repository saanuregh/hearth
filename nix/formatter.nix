pkgs:
pkgs.treefmt.withConfig {
  runtimeInputs = with pkgs; [
    nixfmt
    go
    ruff
  ];
  settings = {
    tree-root-file = "flake.nix";
    formatter = {
      nixfmt = {
        command = "nixfmt";
        includes = [ "*.nix" ];
      };
      gofmt = {
        command = "gofmt";
        options = [ "-w" ];
        includes = [ "*.go" ];
      };
      ruff-check = {
        command = "ruff";
        options = [
          "check"
          "--fix"
        ];
        includes = [ "*.py" ];
        priority = 1;
      };
      ruff-format = {
        command = "ruff";
        options = [ "format" ];
        includes = [ "*.py" ];
        priority = 2;
      };
    };
  };
}
