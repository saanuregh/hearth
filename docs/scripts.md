# Control from scripts

Whatever a screen can switch, a script can too: with the command `hearth do`, or with a web request.

**Hearth has no password.** Whoever can reach it can control the home, so keep it on a private network.

## The command

```sh
sudo hearth do film                             # a mood
sudo hearth do off                              # every lamp goes off; plugs stay as they are
sudo hearth do desk-lamp level=70 white=0.2     # a lamp, a group or a room
sudo hearth do purifier mode=quiet
sudo hearth do computer off --confirmed         # a plug with `confirm`
hearth do film --at https://hearth.example.org  # from another computer
```

| Setting | Meaning |
| --- | --- |
| `on`, `off` | nothing else means `on` |
| `level=70` | 1 to 100 |
| `white=0.2` | 0 is warm, 1 is cool |
| `color=#ff8a62` | |
| `mode=quiet` | a mode of the device |
| `fade=30` | goes off slowly, in 30 minutes; `fade=0` with the same id stops it |
| `play`, `pause`, `volume=40` | the music |

- It ends without a word once Hearth has **accepted** the change. The device may need a moment more, or not answer at all; the screens
  show that.
- Otherwise it says why, and ends with status 1. A plug with `locked` is always refused.
- **In a group or a room** a level, white or colour is for the lamps that are lit, and the brightest one gets the level. If none is
  lit, all of them go on.
- **Quote variables.** With an empty `$LAMP`, `hearth do $LAMP off` means `hearth do off`; `"$LAMP"` is refused.
- As a service Hearth answers on a socket that only root reaches. `--at` names another socket or an address.

A mood at a time of day, on NixOS, by the clock of the machine:

```nix
systemd.services.evening = {
  startAt = "18:30";
  serviceConfig.Type = "oneshot";
  script = "${config.services.hearth.package}/bin/hearth do evening";
};
```

## The web requests

The command sends one request, which any other program can send as well:

```sh
curl --json '{"level":70}' https://hearth.example.org/api/things/desk-lamp
curl --json '{"on":false}' "https://hearth.example.org/api/things/computer?confirmed=1"
```

The body has to be sent as `application/json`, which `--json` does. It has one or more of `on`, `level`, `color` and `mode`, or one of `play`, `volume`, `fadeOut`, `skip` (`"next"` or `"previous"`) and
`seek` (seconds). `color` is `{"white":true,"warmth":0.2}` or `{"rgb":"#ff8a62"}`.

| Answer | Meaning |
| --- | --- |
| 202 | accepted |
| 400 | that cannot be done; `error` says why |
| 403 | the plug is `locked` |
| 404 | there is no such thing, group, room or mood |
| 409 | the device does not answer |
| 415 | the body was not sent as `application/json` |
| 421 | Hearth does not know this name; see `--name` in [HTTPS on a private network](install.md#https-on-a-private-network) |
| 428 | the plug has `confirm`; ask again with `?confirmed=1` |
| 503 | Hearth is starting, stopping or busy; try again |

`GET /health` says `ok` while Hearth works. The other addresses under `/api/` belong to the web app and change with it. To read what was
measured, use [`hearth history export`](history.md#export).
