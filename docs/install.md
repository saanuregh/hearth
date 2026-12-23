# Install

You need a machine that is always on and on the same network as the devices. Give each device a fixed address in your
router first.

1. Write the config. Start from [`examples/home.toml`](../examples/home.toml); [config.md](config.md) has every key.
2. Get the [keys](keys.md) and write the secrets file.
3. Install it, as below.
4. Put it behind HTTPS on a private network, then [sign in](sign-in.md) to Google and Spotify.

## NixOS

```nix
{
  inputs.hearth.url = "github:saanuregh/hearth";
  # in the modules of your machine:
  imports = [ inputs.hearth.nixosModules.server ];
  services.hearth = {
    enable = true;
    settings = lib.importTOML ./home.toml; # or the same tree written in Nix
    secretsFile = "/run/secrets/hearth";   # from sops-nix, agenix or by hand; root has to read it
  };
}
```

The build fails when `hearth check` finds a mistake in the settings. Hearth answers on the Unix socket
`/run/hearth/hearth.sock`, which only root can reach. Set `listen = "127.0.0.1:8480"` for a proxy that runs as another user.

The module runs the package of Hearth's own flake, so your system may have an older Go. `services.hearth.package` changes it.

## Any other Linux with systemd

You need Go, in the version that `go.mod` names or newer. With `brotli` and `zstd` installed too, the web app is a smaller
download.

```sh
make
./build/hearth check home.toml --secrets secrets.toml
sudo install -m 755 build/hearth /usr/local/bin/hearth
sudo install -d -m 700 /etc/hearth
sudo install -m 600 home.toml secrets.toml /etc/hearth/
sudo install -m 644 contrib/hearth.service /etc/systemd/system/hearth.service
sudo systemctl daemon-reload
sudo systemctl enable --now hearth
sudo curl --unix-socket /run/hearth/hearth.sock http://hearth/health   # says ok
```

Here too Hearth answers on a socket that only root can reach. systemd reads both files as root and hands them to Hearth, so
after a change to one of them restart it: `sudo systemctl restart hearth`.

## HTTPS on a private network

A phone installs web apps only over HTTPS, and Google and Spotify accept only HTTPS addresses. With Tailscale:

```sh
sudo tailscale serve --bg unix:/run/hearth/hearth.sock
```

Another proxy must not buffer `/api/live`, and has to pass the name the browser used as `Host` or `X-Forwarded-Host`.

Instead of the socket, `--listen 127.0.0.1:8480` answers on an address. There Hearth answers only to an IP address,
`localhost` and the one name you give with `--name hearth.example.org`, because a web page can point its own name at your
machine. On NixOS these are the options `listen` and `name`.

## Your phone

Open the address in Chrome or Safari and choose "Add to Home screen". On Android a long press on the icon shows the moods.
A link on another page cannot set a mood; it only opens Hearth.

A device can have [a screen of its own](config.md#screensid), such as a tablet on the wall.

## When something is wrong

- **The app shows a yellow band.** It says which thing needs what. Touch it.
- **The log:** `journalctl -u hearth`. It never contains a key, a token or a device id.
- **A device does not answer.** Stop Hearth and ask the device itself: `sudo hearth probe <thing id> <address> <device id>
  --secrets <file>`, without the device id for a Xiaomi purifier. It refuses while Hearth answers on its socket; if yours
  uses `--listen`, add the same `--listen <address>` here. Most devices take one connection at a time, so close their
  own app and other hubs too.

## Backup, update, undo

- `/var/lib/private/hearth` holds the [history](history.md) (`history-1`) and the sign-ins (`logins.json`). Back up at least the
  history, which nothing can bring back. Without the sign-ins you only have to sign in again; keep them like a password file.
  `/var/lib/hearth` is only a link to the folder, which many backup programs do not follow.
- To go back to an older version, install it. It reads the same files.
- To remove Hearth, disable the service and delete `/etc/hearth`, `/var/lib/private/hearth` and the link
  `/var/lib/hearth`. The devices keep nothing of it. Remove
  its access in your [Google](https://myaccount.google.com/connections) and [Spotify](https://www.spotify.com/account/apps/)
  account.
