{
  config,
  lib,
  pkgs,
  ...
}:
let
  cfg = config.services.hearth;
  toml = pkgs.formats.toml { };
  settings = toml.generate "hearth-unchecked.toml" cfg.settings;
in
{
  options.services.hearth = {
    enable = lib.mkEnableOption "Hearth, a small home hub";

    package = lib.mkOption {
      type = lib.types.package;
      defaultText = lib.literalMD "the package of Hearth's own flake";
      description = "The Hearth to run.";
    };

    settings = lib.mkOption {
      inherit (toml) type;
      default = { };
      example = lib.literalExpression ''
        {
          home = {
            timezone = "Europe/Berlin";
            location = [ 52.52 13.40 ];
          };
          things.light-main = {
            driver = "tuya-light";
            name = "Main";
            address = "192.0.2.11";
            device = "tuya-device-id";
            version = "3.3";
            has = [ "dim" "white" ];
          };
          screen.lamps = [ "light-main" ];
        }
      '';
      description = "The whole config of Hearth, as in `docs/config.md`. It ends up in the Nix store, so it holds no secret.";
    };

    configFile = lib.mkOption {
      type = lib.types.package;
      readOnly = true;
      # A mistake stops the build, not the running home.
      default = pkgs.runCommand "hearth.toml" { nativeBuildInputs = [ cfg.package ]; } ''
        hearth check ${settings}
        cp ${settings} $out
      '';
      defaultText = lib.literalMD "`settings` as a file that `hearth check` accepted";
      description = "The checked config.";
    };

    secretsFile = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      example = "/run/secrets/hearth";
      description = "Path of the TOML file with the keys of the devices and the secrets of the accounts. `hearth check` lists what it needs. Only root has to be able to read it.";
    };

    socket = lib.mkOption {
      type = lib.types.str;
      default = "/run/hearth/hearth.sock";
      readOnly = true;
      description = "The Unix socket Hearth answers on, unless `listen` is set. Only root can reach it, such as Tailscale Serve.";
    };

    listen = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      example = "127.0.0.1:8480";
      description = "Answer on this address instead of the socket. Hearth has no login of its own: whoever reaches it controls the home.";
    };

    name = lib.mkOption {
      type = lib.types.nullOr lib.types.str;
      default = null;
      example = "hearth.example.org";
      description = "With `listen`, the host name of the proxy in front. Hearth answers to no other name than this, `localhost` and an IP address.";
    };
  };

  config = lib.mkIf cfg.enable {
    environment.systemPackages = [ cfg.package ]; # for `hearth probe` and `hearth do`

    systemd.services.hearth = {
      description = "Hearth, the home hub";
      wantedBy = [ "multi-user.target" ];
      wants = [ "network-online.target" ];
      after = [ "network-online.target" ];
      # Go keeps below MemoryMax by itself, also when a large home packs a day of its history.
      environment.GOMEMLIMIT = "180MiB";
      serviceConfig = {
        ExecStart = lib.escapeShellArgs (
          [
            (lib.getExe cfg.package)
            "serve"
            "--config"
            cfg.configFile
            "--state"
            "/var/lib/hearth"
          ]
          ++ lib.optionals (cfg.secretsFile != null) [
            "--secrets"
            "/run/credentials/hearth.service/secrets"
          ]
          ++ (
            if cfg.listen == null then
              [
                "--socket"
                cfg.socket
              ]
            else
              [
                "--listen"
                cfg.listen
              ]
              ++ lib.optionals (cfg.name != null) [
                "--name"
                cfg.name
              ]
          )
        );
        LoadCredential = lib.optional (cfg.secretsFile != null) "secrets:${cfg.secretsFile}";
        Restart = "always";
        RestartSec = 5;

        DynamicUser = true;
        StateDirectory = "hearth";
        StateDirectoryMode = "0700";
        RuntimeDirectory = "hearth";
        RuntimeDirectoryMode = "0700";
        UMask = "0077";

        CapabilityBoundingSet = "";
        LockPersonality = true;
        MemoryDenyWriteExecute = true;
        MemoryMax = "256M";
        PrivateDevices = true;
        PrivateUsers = true;
        ProcSubset = "pid";
        ProtectClock = true;
        ProtectControlGroups = true;
        ProtectHome = true;
        ProtectHostname = true;
        ProtectKernelLogs = true;
        ProtectKernelModules = true;
        ProtectKernelTunables = true;
        ProtectProc = "invisible";
        RestrictAddressFamilies = [
          "AF_INET"
          "AF_INET6"
          "AF_UNIX"
        ];
        RestrictNamespaces = true;
        RestrictRealtime = true;
        SystemCallArchitectures = "native";
        SystemCallFilter = [
          "@system-service"
          "~@privileged @resources"
        ];
      };
    };
  };
}
