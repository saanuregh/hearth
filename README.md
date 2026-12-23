# Hearth

A small home hub for people who like their home written down in one file. One program talks to your lamps, plugs, air
purifier, calendar, weather and music, and serves one web app that a phone can install.

<p>
<img src="docs/pictures/home.png" width="240" alt="The first screen: weather, what comes next, the air, the power, the music, two lamps and three moods">
<img src="docs/pictures/light.png" width="240" alt="A lamp's page: its colours, its whites and a fade">
<img src="docs/pictures/power.png" width="240" alt="Power: what each plug uses now, today and this month">
<br>
<img src="docs/pictures/kiosk.png" width="728" alt="A wide window, on a kiosk: the time and what comes next on the left, the music, the lamps and the moods on the right">
</p>

- **One app on every device.** It fits any upright or wide window. The config can give a device a screen of its own, such as a kiosk
  in the hall.
- **One file is the whole configuration.** `hearth check` explains every mistake in it. On NixOS a mistake stops the build.
- **One program, no database, no cloud of its own.** It uses about 30 MB of memory. Devices are spoken to directly on your
  network.
- **What a device reports is what you see.** A screen never shows what was only asked for, and unknown is never shown as zero.
- **It remembers everything.** What the devices report is kept for good, in plain text files, with a chart for each thing over a
  day, a week, a month or a year. See [history](docs/history.md).
- **Little to trust.** The server has one dependency, a TOML parser. The screens use [MyGo](https://mygo.run).

It does not do automations, voice, or more than one home. For a mood at a time of day, a timer can run
[`hearth do`](docs/scripts.md).

## Try it

    nix run github:saanuregh/hearth -- demo

`demo --situation rooms` shows a home of three rooms, and two more screens of its own: `/?screen=hall`, a
kiosk for the wall, and `/?screen=bedroom`.

Or, on Linux with only Go installed:

    make && ./build/hearth demo

Then open <http://127.0.0.1:8480>. The home in the demo is invented: simulated lamps, plugs, a purifier and accounts, behind
the real drivers.

With a keyboard, 1 to 3 choose a mood, 0 switches the lamps off, space pauses the music, the arrow keys dim a chosen lamp, and Escape
goes back.

## What it speaks

| `driver` | What | How |
| --- | --- | --- |
| `tuya-light`, `tuya-plug` | Tuya lamps and plugs, protocol 3.3, 3.4 and 3.5 | local network |
| `xiaomi-purifier` | Xiaomi purifier `zhimi.airp.mb5` | local network |
| `pirate-weather` | forecast | [Pirate Weather](https://pirateweather.net) |
| `google-calendar`, `google-tasks` | events and tasks | Google |
| `spotify` | what plays, with control (needs Premium) | Spotify |

Another device is [one package and one line](docs/adding-a-device.md).

## Read on

- [Install](docs/install.md): NixOS, any other Linux, your phone, and how to undo it
- [Config](docs/config.md): every key
- [Keys](docs/keys.md): getting the keys of Tuya and Xiaomi devices, and the weather
- [Sign-in](docs/sign-in.md): Google and Spotify
- [History](docs/history.md): what is recorded, the files, export and backup
- [Control from scripts](docs/scripts.md): `hearth do film`, and the web requests behind it
- [Adding a device](docs/adding-a-device.md)
- [Measurements](docs/measurements.md)

**Hearth has no login of its own.** Whoever reaches it controls the home, so keep it on a private network such as
Tailscale, and never put it on the internet.

[MIT](LICENSE)
