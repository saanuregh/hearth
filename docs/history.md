# History

Hearth keeps everything your devices report, for good. Nothing is thinned out or deleted, and there is nothing to set up.

## What is recorded

- **Recorded:** every reading, on and off, level, colour, mode and fault of every device, when it did not answer, and the outside
  temperature of the forecast. For a plug with a `meter` also the energy it used.
- **Never recorded:** calendars, tasks, music, and who pressed what.
- A lamp or a door tells who is home. `history = false` on a [thing](config.md#thingsid) leaves it out from then on. The
  energy of such a plug is not counted either.

A switch is written at every change. A number is written when it changes as the screens show it, at most every five seconds, and
its last value is never lost.

## The charts

A chart opens from a small graph, from a plug on the page Power, from a sensor on the page Devices, and from "History" on the page of
a lamp or the weather. It shows a day, a week, a month or a year. The faint line is the time before. Touch the chart, point at it or
use the arrow keys to read a moment. Where nothing is known the chart is empty, or dotted for a switch. A `+` after an amount of
energy says that a part was missed. The row below that compares with the time before is there only when Hearth knows all of that
time.

## The files

`/var/lib/hearth/history-1` has one file a day. The file of today is plain text, one line for each change:

```text
2026-12-23T18:03:31+01:00 purifier.pm25 6
2026-12-23T18:04:02+01:00 desk-lamp.on 1
2026-12-23T18:05:00+01:00 * alive
```

- Each line has three parts without spaces: the time, the name and the value. `-` is a value that nobody knows. A value holds until the next line about it, and never past the last line of the file.
- `* alive` says that all values still hold. `* start` says that nothing is known any more, and it cancels lines with a later time that
  came before it, which a wrong clock wrote.
- Hearth writes every five minutes and when it stops, so a power cut costs five minutes at most. They show as a gap.
- After midnight the day is packed into a `.gz` file. `zcat` prints it. It never changes again, unless a wrong clock goes back into
  that day. `#` stands before a line that was cancelled, and before the first one, which
  is a table of contents.

[Measurements](measurements.md) says how large it gets.

## Export

```sh
sudo hearth history export > everything.csv
sudo hearth history export --from 2026-12-01 --to 2026-12-31 purifier.pm25 desk-lamp
```

DuckDB reads the packed days as they are:

```sql
select * from read_csv('/var/lib/hearth/history-1/2026/*.gz', delim = ' ', auto_detect = false, compression = 'gzip',
  columns = {'time': 'varchar', 'name': 'varchar', 'value': 'varchar', 'rest': 'varchar'}, null_padding = true)
where time <> '#';
```

## Backup

Copy the folder; Hearth may run meanwhile. Packed days never change, so a backup that goes by changes copies about one small
file a day. Without a backup the history is as safe as the disk it is on.

## When something changes

- **Another id in the config:** write the old one in `was`, or the thing starts with an empty history. The name, the room and the
  address may change freely.
- **A thing that is gone** keeps its history, and its part of the total energy.
- **A wrong clock:** a small computer without a battery learns the time after its start. If that happens within the first five
  minutes, what it saw until then is moved to the right time; later it shows as a gap. A clock that is behind the last line is
  believed after ten minutes, and nothing is saved until then.
- **A full disk:** Hearth keeps up to a day in memory and tries again, and "History is not being saved" stands under "Needs attention".
- **Two Hearths** cannot use one folder. The second one does not start.
