# The module on a machine of its own. The devices in the example do not exist there, so everything is silent.
{ lib, ... }:
{
  name = "hearth-server";

  nodes.machine = {
    services.hearth = {
      enable = true;
      settings = lib.importTOML ../../examples/home.toml;
      secretsFile = "/etc/hearth-secrets";
    };
    environment.etc."hearth-secrets" = {
      mode = "0400";
      text = ''
        [keys]
        light-main = "0123456789abcdef"
      '';
    };
  };

  testScript = ''
    import json

    socket = "/run/hearth/hearth.sock"
    ask = f"curl --silent --fail --max-time 5 --unix-socket {socket} http://hearth"

    def view():
        text = machine.succeed(f"curl --silent --max-time 2 --unix-socket {socket} http://hearth/api/live || true")
        return json.loads(next(line for line in text.splitlines() if line.startswith("data:"))[5:])

    machine.wait_for_unit("hearth.service")
    machine.wait_until_succeeds(f"{ask}/health", timeout=20)

    with subtest("the web app is there"):
        machine.succeed(f"{ask}/ | grep -q '<title>Hearth'")
        machine.succeed(f"{ask}/hearth.wasm -o /tmp/app && test $(stat -c %s /tmp/app) -gt 1000000")

    with subtest("a key that is missing marks its own thing"):
        trouble = json.dumps(view()["trouble"])
        assert "key" in trouble.lower(), trouble
        assert len(view()["rows"]) > 0

    with subtest("nobody else can read or reach it"):
        machine.fail(f"su nobody -s /bin/sh -c '{ask}/health'")
        machine.fail("su nobody -s /bin/sh -c 'ls /var/lib/private/hearth'")
        machine.succeed("test $(stat -c %a /var/lib/private/hearth) = 700")

    with subtest("a stop saves, and takes less than five seconds"):
        machine.succeed("timeout 6 systemctl stop hearth")
        machine.succeed("test $(stat -c %a /var/lib/private/hearth/history-1/*/*.log | sort -u) = 600")
        exported = machine.succeed("hearth history export")
        assert exported.startswith("time,name,value"), exported
        machine.succeed("systemctl start hearth")
        machine.wait_until_succeeds(f"{ask}/health", timeout=20)

    with subtest("a script on the machine can ask for a change, and only as root"):
        said = machine.fail("hearth do attic 2>&1")
        assert "there is no such thing" in said, said
        said = machine.fail("su nobody -s /bin/sh -c 'hearth do attic' 2>&1")
        assert "permission denied" in said, said

    with subtest("no secret is in the log"):
        machine.fail("journalctl -u hearth | grep 0123456789abcdef")
        machine.log(machine.succeed("systemd-analyze security hearth.service --no-pager | tail -1"))
  '';
}
