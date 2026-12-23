# The unit for other Linux systems, installed as docs/install.md says.
{ pkgs, ... }:
{
  name = "hearth-contrib";

  nodes.machine = {
    systemd.packages = [
      (pkgs.runCommand "hearth-contrib-unit" { } ''
        install -Dm 644 ${../../contrib/hearth.service} $out/lib/systemd/system/hearth.service
      '')
    ];
    systemd.tmpfiles.rules = [ "L+ /usr/local/bin/hearth - - - - ${pkgs.hearth}/bin/hearth" ];
  };

  testScript = ''
    health = "curl --silent --fail --max-time 5 --unix-socket /run/hearth/hearth.sock http://hearth/health"

    machine.wait_for_unit("multi-user.target")
    machine.succeed(
        "install -d -m 700 /etc/hearth",
        "install -m 600 ${../../examples/home.toml} /etc/hearth/home.toml",
        "install -m 600 ${pkgs.writeText "secrets.toml" "[keys]\nlight-main = \"0123456789abcdef\"\n"} /etc/hearth/secrets.toml",
    )

    with subtest("it starts and answers on its socket"):
        machine.succeed("systemctl start hearth")
        machine.wait_until_succeeds(health, timeout=20)
        machine.fail(f"su nobody -s /bin/sh -c '{health}'")

    with subtest("its data is where the docs say"):
        machine.succeed("test $(readlink -f /var/lib/hearth) = /var/lib/private/hearth")
        machine.succeed("test $(stat -c %a /var/lib/private/hearth) = 700")

    with subtest("it restarts, also after it was killed"):
        machine.succeed("systemctl restart hearth")
        machine.wait_until_succeeds(health, timeout=20)
        machine.succeed("ls /var/lib/private/hearth/history-1/*/*.log")
        machine.succeed("systemctl kill --signal=KILL hearth")
        machine.wait_until_fails(health, timeout=5)
        machine.wait_until_succeeds(health, timeout=20)

    machine.fail("journalctl -u hearth | grep 0123456789abcdef")
  '';
}
