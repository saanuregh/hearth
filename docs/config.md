# Config

One TOML file. `hearth check home.toml` finds unknown keys, unknown things and impossible moods, and lists the secrets the file
needs. Whole examples are [`examples/home.toml`](../examples/home.toml) and, with rooms and two screens,
[`examples/rooms.toml`](../examples/rooms.toml).

## `[home]`

```toml
[home]
timezone = "Europe/Berlin"
location = [52.52, 13.40]
clock = "24h"
units = "metric"
week = "monday"
```

| Key | Meaning |
| --- | --- |
| `timezone` | a name such as `Europe/Berlin` |
| `location` | latitude and longitude, for the forecast, sunrise and sunset. Two decimals are sent to the weather service |
| `clock` | `12h` (default) or `24h` |
| `units` | `metric` (default) or `imperial`, which shows Fahrenheit |
| `week` | the first day in the calendar: `sunday` (default) or `monday` |

## `[things.<id>]`

One table for each device or service. You choose the id, and use it everywhere else. Keys for every thing:

| Key | Meaning |
| --- | --- |
| `driver` | which kind of thing it is |
| `name` | what the screens call it. Default: the kind's own name |
| `room` | the id of the [room](#roomsid) it is in. Services such as a calendar have none |
| `icon` | only what can be switched: see [icons](#icons) |
| `confirm` | plugs only: ask before cutting the power, with this reason |
| `locked` | plugs only: never switch it, with this reason. No screen has a control for it, and the hub refuses commands |
| `history` | `false` keeps this thing out of the [history](history.md), because lamps and doors tell who is home. Default: `true` |
| `was` | ids that it had before, such as `["old-lamp"]`, so that their history goes on under the new id |

Tuya lamps and plugs. `hearth probe` prints this block for you:

```toml
[things.desk-lamp]
driver = "tuya-light"
name = "Desk"
address = "192.0.2.11"
device = "tuya-device-id"
version = "3.5"
has = ["dim", "white", "color"]

[things.computer]
driver = "tuya-plug"
name = "Computer"
address = "192.0.2.21"
device = "tuya-device-id"
version = "3.3"
has = ["meter"]
confirm = "Unsaved work is lost"
```

| Key | Meaning |
| --- | --- |
| `address` | its fixed address on your network. Two things cannot share one |
| `device` | Tuya's id of the device |
| `version` | of the protocol: `3.3`, `3.4` or `3.5` |
| `has` | what it can do beyond on and off: `dim`, `white` (from warm to cool) and `color` for a lamp, `meter` for a plug |

The others:

```toml
[things.purifier]
driver = "xiaomi-purifier"
address = "192.0.2.31"

[things.weather]
driver = "pirate-weather"

[things.calendar]
driver = "google-calendar"
calendars = ["Family", "Work"]

[things.tasks]
driver = "google-tasks"
list = "My Tasks"

[things.spotify]
driver = "spotify"

[accounts]
google = "client-id"
spotify = "client-id"
```

- `calendars` is a list of names, or `"all"`. A name that the account does not have is told once in the log, and the others
  are shown. `list` is one task list; without it, the account's first one.
- `[accounts]` holds the public client ids from [sign-in.md](sign-in.md).

## `[rooms.<id>]`

A room says where things are, and nothing about what a screen shows. Rooms are optional.

```toml
[rooms.bedroom]
name = "Bedroom"
icon = "bed"

[things.bed-lamp]
driver = "tuya-light"
name = "Main"
room = "bedroom"
address = "192.0.2.15"
device = "tuya-device-id"
version = "3.3"
has = ["dim", "white"]
```

- The page **Devices** lists everything by room, also what is on no screen. "All devices" on the pages of the sensors and of the
  power leads there. A thing without a room stands under "No room".
- A room can stand wherever a [group](#groupsid) can: it is all lamps in it.
- Two things may have the same name in two rooms. Where that matters they are called "Bedroom: Main".

### Icons

`icon` is for rooms, groups, and things that can be switched. Three lamps side by side on a screen are too narrow for most
names, so they show their icons, once all three have one. The names: `balcony`, `bath`, `bed`, `ceiling`, `desk`, `dining`,
`door`, `flower`, `food`, `garage`, `home`, `lamp`, `shower`, `sofa`, `stairs`, `standing`, `stove`, `strip`, `teddy`, `tree`,
`tv`, `wardrobe` and `washing`.

## `[groups.<id>]`

Several lamps that act as one:

```toml
[things.left]
driver = "tuya-light"
address = "192.0.2.12"
device = "tuya-device-id"
version = "3.4"
has = ["dim", "color"]

[things.right]
driver = "tuya-light"
address = "192.0.2.13"
device = "tuya-device-id"
version = "3.4"
has = ["dim", "color"]

[groups.shelf]
name = "Shelf"
lamps = ["left", "right"]

[moods.evening]
name = "Evening"
left = { level = 60, color = "#ff8a62" }
right = { level = 40, color = "#d08cf0" }

[screen]
rows = ["shelf"]
moods = ["evening"]
```

## `[moods.<id>]`

What each thing does in a mood. A lamp that is not named goes off; any other thing that is not named stays as it is.

| Key | Meaning |
| --- | --- |
| `on` | `true` or `false` |
| `level` | brightness, 1 to 100 |
| `white` | from 0, warm, to 1, cool |
| `color` | such as `"#ff8a62"` |
| `mode` | such as `"quiet"` for a purifier |

With `room = "bedroom"` a mood touches only that room: it can name only things in it, and only its other lamps go off. A mood that
names no thing switches every lamp off, in its room or in the whole home.

A mood cannot switch off a plug with `confirm`, nor touch one that is `locked`.

## `[screen]`

What stands where. Everything is optional.

| Key | Meaning |
| --- | --- |
| `name` | what to call this screen where one chooses between several |
| `room` | "Off" is for the lamps of this room. Without it, for the whole home |
| `rows` | the big lamps on the first screen: things, groups or rooms, at most three |
| `moods` | the moods beside them, at most three. "Off" follows them |
| `numbers` | the numbers on the first screen, at most three: `<thing>.<quantity>`, or `power` for all plugs together. Without any, the number of devices leads to their page |
| `graphs` | the graphs on the page of the sensors, from the top |
| `plugs` | the order on the page Power. Plugs that are not named follow |
| `music` | the player on the first screen |

A purifier measures `temperature`, `humidity`, `pm25`, `filter` and `fan`. A plug with a `meter` measures `power`, `current` and
`voltage`.

### `[screens.<id>]`

More screens, such as one for a panel in the bedroom. They have the same keys, and `name` is needed. A screen takes nothing over
from `[screen]`.

```toml
[screens.bedroom]
name = "Bedroom"
room = "bedroom"
rows = ["bed-lamp"]
moods = ["sleep"]

[rooms.bedroom]
name = "Bedroom"

[moods.sleep]
name = "Sleep"
room = "bedroom"
bed-lamp = { level = 5 }

[things.bed-lamp]
driver = "tuya-light"
room = "bedroom"
address = "192.0.2.15"
device = "tuya-device-id"
version = "3.3"
has = ["dim"]
```

- The address chooses the screen: this one is at `/?screen=bedroom`, and `[screen]` at `/`. `hearth check` prints the addresses. Add
  Hearth to the home screen from there, and the app opens with that screen. The last line of **Devices** also changes it.
- An address with an unknown name shows no lamps, but lets one choose.
- A screen is not a permission. Whoever reaches Hearth can switch everything.

## The secrets file

Keep it out of git and readable by root only. Hearth starts without a secret that is missing and marks the thing it belongs to.

```toml secrets
[keys]
desk-lamp = "the local key of the lamp"
purifier = "the token of the purifier"
weather = "the key from Pirate Weather"

[accounts]
google = "the client secret"
```

`hearth check home.toml --secrets secrets.toml` names what is missing.
