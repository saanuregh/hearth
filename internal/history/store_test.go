package history

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"log/slog"
	"math"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

func zoneOf(t testing.TB, name string) *time.Location {
	t.Helper()
	z, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return z
}

// rig is a store whose clock the test turns.
type rig struct {
	*Store
	t      *testing.T
	folder string
	zone   *time.Location
	now    time.Time
	log    bytes.Buffer
}

func newRig(t *testing.T, zone, start string) *rig {
	t.Helper()
	r := &rig{t: t, folder: t.TempDir(), zone: zoneOf(t, zone)}
	r.set(start)
	r.open()
	t.Cleanup(func() { r.lock.Close() })
	return r
}

func (r *rig) set(clock string) {
	r.t.Helper()
	at, err := time.ParseInLocation(time.DateTime, clock, r.zone)
	if err != nil {
		r.t.Fatal(err)
	}
	r.now = at
}

func (r *rig) open() {
	r.t.Helper()
	s, err := Open(r.folder, r.zone, slog.New(slog.NewTextHandler(&r.log, nil)))
	if err != nil {
		r.t.Fatal(err)
	}
	r.Store = s
}

func (r *rig) record(name, value string) { r.Record(r.now, name, value) }

// pass lets time go by as the hub does, and saves every five minutes, or twice an hour in a long time.
func (r *rig) pass(d time.Duration) {
	r.t.Helper()
	every := 5
	if d > 3*time.Hour {
		every = 30
	}
	for end := r.now.Add(d); r.now.Before(end); {
		r.now = r.now.Add(min(time.Minute, end.Sub(r.now)))
		r.Tick(r.now)
		if r.now.Minute()%every == 0 {
			r.save()
		}
	}
}

func (r *rig) save() {
	r.t.Helper()
	if err := r.Save(); err != nil {
		r.t.Fatal(err)
	}
}

// crash ends the store without a word, and close with one. The next record begins another run.
func (r *rig) crash() { r.lock.Close(); r.open() }

func (r *rig) close() {
	r.t.Helper()
	if err := r.Close(r.now); err != nil {
		r.t.Fatal(err)
	}
	r.open()
}

// at is the value a chart finds at a moment, "" for none.
func (r *rig) at(name, clock string) string {
	r.t.Helper()
	at, err := time.ParseInLocation(time.DateTime, clock, r.zone)
	if err != nil {
		r.t.Fatal(err)
	}
	thing, fact, _ := strings.Cut(name, ".")
	p, err := r.Pieces(Of{Things: []string{thing}, Fact: fact}, []time.Time{at, at.Add(time.Second)}, r.now.Add(time.Hour))
	if err != nil {
		r.t.Fatal(err)
	}
	if p[0].Known == 0 {
		return ""
	}
	return fmt.Sprint(p[0].Mean)
}

func (r *rig) wants(name string, at map[string]string) {
	r.t.Helper()
	for clock, want := range at {
		if got := r.at(name, clock); got != want {
			r.t.Errorf("%s at %s is %q, want %q", name, clock, got, want)
		}
	}
}

func (r *rig) file(day string) string {
	r.t.Helper()
	text, err := os.ReadFile(r.path(day, ".log"))
	if err != nil {
		r.t.Fatal(err)
	}
	return string(text)
}

func (r *rig) chart(thing, fact string, span home.Span) home.Chart {
	r.t.Helper()
	a := Ask{Of: Of{Fact: fact}, Span: span, At: r.now, Monday: true}
	if thing != "" {
		a.Things = strings.Split(thing, ",")
	}
	c, err := r.Chart(a, r.now)
	if err != nil {
		r.t.Fatal(err)
	}
	return c
}

func near(t *testing.T, what string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-6 {
		t.Errorf("%s is %v, want %v", what, got, want)
	}
}

func TestWhatIsWritten(t *testing.T) {
	r := newRig(t, "Europe/Berlin", "2026-12-23 18:00:00")
	r.record("lamp.on", "1")
	r.record("plug.power", "525")
	r.now = r.now.Add(time.Second)
	r.record("plug.power", "3") // within the limit, and the next one too
	r.now = r.now.Add(time.Second)
	r.record("plug.power", "0")
	r.record("lamp.on", "0") // a switch does not wait
	if due := r.Tick(r.now); !due.Equal(r.now.Add(3 * time.Second)) {
		t.Errorf("the last value is due at %v", due)
	}
	r.now = r.now.Add(3 * time.Second)
	r.Tick(r.now)
	r.record("plug.power", "0")
	r.record("air.fault", "filter_door_is_open")
	r.record("air.pm25", "-") // never known
	r.save()
	want := `2026-12-23T18:00:00+01:00 * start
2026-12-23T18:00:00+01:00 lamp.on 1
2026-12-23T18:00:00+01:00 plug.power 525
2026-12-23T18:00:02+01:00 lamp.on 0
2026-12-23T18:00:05+01:00 plug.power 0
2026-12-23T18:00:05+01:00 air.fault filter_door_is_open
2026-12-23T18:00:05+01:00 * alive
`
	if got := r.file("2026-12-23"); got != want {
		t.Errorf("the log is\n%s\nnot\n%s", got, want)
	}
	if info, err := os.Stat(r.path("2026-12-23", ".log")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("others may read who is home: %v, %v", info.Mode(), err)
	}
}

func TestDayIsPacked(t *testing.T) {
	r := newRig(t, "Europe/Berlin", "2026-12-23 22:00:00")
	r.record("air.temperature", "21.5")
	r.record("lamp.on", "1")
	r.pass(3 * time.Hour)
	if _, err := os.Stat(r.path("2026-12-23", ".log")); !os.IsNotExist(err) {
		t.Errorf("the log of a day that is over is still there: %v", err)
	}
	packed, err := os.ReadFile(r.path("2026-12-23", ".gz"))
	if err != nil {
		t.Fatal(err)
	}
	// zcat prints the lines, after one with the contents.
	in, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		t.Fatal(err)
	}
	all, err := io.ReadAll(in)
	contents, text, _ := strings.Cut(string(all), "\n")
	if !strings.HasPrefix(contents, "# contents {") || strings.Count(contents, " ") != 2 {
		t.Errorf("the contents are %q", contents)
	}
	want := `2026-12-23T22:00:00+01:00 air.temperature 21.5
2026-12-24T00:00:00+01:00 air.temperature -
2026-12-23T22:00:00+01:00 lamp.on 1
2026-12-24T00:00:00+01:00 lamp.on -
`
	if err != nil || string(text) != want {
		t.Errorf("the packed day has\n%s\n%v", text, err)
	}
	if got := r.file("2026-12-24"); !strings.HasPrefix(got, "2026-12-24T00:00:00+01:00 * start\n2026-12-24T00:00:00+01:00 air.temperature 21.5\n") {
		t.Errorf("the next day does not begin with every value:\n%s", got)
	}
	r.wants("air.temperature", map[string]string{"2026-12-23 23:59:59": "21.5", "2026-12-24 00:00:00": "21.5", "2026-12-23 21:59:59": ""})

	r.pass(48 * time.Hour)
	if again, err := os.ReadFile(r.path("2026-12-23", ".gz")); err != nil || !bytes.Equal(again, packed) {
		t.Errorf("a packed day changed: %v", err)
	}
}

// A crash while packing leaves the packed day and the log. The day must not be taken twice.
func TestCrashAfterPacking(t *testing.T) {
	r := newRig(t, "Europe/Berlin", "2026-12-23 23:00:00")
	r.record("door.on", "0")
	r.pass(50 * time.Minute)
	for range 3 { // on, off, on within one second
		r.record("door.on", "1")
		r.record("door.on", "0")
	}
	r.pass(11 * time.Minute) // into the next day
	r.save()
	p, err := openPacked(r.path("2026-12-23", ".gz"))
	if err != nil {
		t.Fatal(err)
	}
	log, err := p.lines("door.on")
	p.close()
	if err != nil || strings.Count(string(log), "door.on 1") != 3 {
		t.Fatalf("%v\n%s", err, log)
	}
	// The log that was packed, as the crash leaves it.
	before := r.chart("door", "on", home.SpanWeek)
	text := []byte("2026-12-23T23:00:00+01:00 * start\n2026-12-23T23:00:00+01:00 door.on 1\n2026-12-24T00:00:00+01:00 * alive\n")
	if err := r.writePacked(gzip.BestSpeed, "2026-12-23", text, []mark{markOf(text)}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.path("2026-12-23", ".log"), text, 0o600); err != nil {
		t.Fatal(err)
	}
	want := r.chart("door", "on", home.SpanWeek).Whole
	if want == before.Whole {
		t.Fatal("the test does not see the day")
	}
	near(t, "the time on", want.On, 3600)
	r.crash()
	r.record("door.on", "0")
	r.save()
	if _, err := os.Stat(r.path("2026-12-23", ".log")); !os.IsNotExist(err) {
		t.Errorf("the log is still there: %v", err)
	}
	near(t, "the time on after the start", r.chart("door", "on", home.SpanWeek).Whole.On, 3600)
}

// Whatever a crash leaves of a log, the next start works, and no value is seen that was not there.
func TestLogCutAnywhere(t *testing.T) {
	t.Parallel()
	r := newRig(t, "Europe/Berlin", "2026-12-23 12:00:00")
	r.record("air.temperature", "20.5")
	r.pass(5 * time.Minute)
	r.record("air.temperature", "21.5")
	r.pass(5 * time.Minute)
	text := r.file("2026-12-23")
	r.set("2026-12-23 13:00:00")
	for cut := range len(text) + 1 {
		if err := os.WriteFile(r.path("2026-12-23", ".log"), []byte(text[:cut]), 0o600); err != nil {
			t.Fatal(err)
		}
		r.crash()
		r.record("air.temperature", "19.5")
		r.save()
		for clock, allowed := range map[string]string{"12:02:00": " 20.5", "12:07:00": " 21.5", "12:30:00": "", "13:00:00": "19.5"} {
			if got := r.at("air.temperature", "2026-12-23 "+clock); !strings.Contains(allowed, got) || clock == "13:00:00" && r.first == 0 {
				t.Fatalf("cut after %d bytes, %s shows %q", cut, clock, got)
			}
		}
		if n := strings.Count(r.file("2026-12-23"), "\n"); strings.Count(r.file("2026-12-23"), "+01:00") != n {
			t.Fatalf("cut after %d bytes, lines are mixed up:\n%s", cut, r.file("2026-12-23"))
		}
	}
}

func TestCrashIsAGap(t *testing.T) {
	r := newRig(t, "Europe/Berlin", "2026-12-23 12:00:00")
	r.record("air.temperature", "20.5")
	r.pass(12 * time.Minute)
	r.crash() // two minutes are lost
	r.set("2026-12-23 14:00:00")
	r.record("air.temperature", "20.5")
	r.pass(10 * time.Minute)
	r.wants("air.temperature", map[string]string{"2026-12-23 12:09:59": "20.5", "2026-12-23 12:10:01": "", "2026-12-23 13:59:59": "", "2026-12-23 14:00:00": "20.5"})
}

func TestSilenceIsAGap(t *testing.T) {
	r := newRig(t, "Europe/Berlin", "2026-12-23 12:00:00")
	r.record("air.temperature", "20.5")
	r.pass(10 * time.Minute)
	r.record("air.temperature", Unknown)
	r.pass(10 * time.Minute)
	r.record("air.temperature", "20.5") // the same value as before is written again
	r.pass(10 * time.Minute)
	r.wants("air.temperature", map[string]string{"2026-12-23 12:05:00": "20.5", "2026-12-23 12:15:00": "", "2026-12-23 12:25:00": "20.5"})
}

// The clock is set while time goes on: now has a monotonic reading in real life, and here the store is told by hand.
func TestClockSetBeforeTheFirstSave(t *testing.T) {
	r := newRig(t, "Europe/Berlin", "2026-12-23 12:00:00")
	r.record("air.temperature", "20.5")
	r.Tick(r.now.Add(time.Minute))
	r.mu.Lock()
	r.shift(3 * 3600) // what advance does once it knows by how much
	r.mu.Unlock()
	r.set("2026-12-23 15:02:00")
	r.Tick(r.now)
	r.save()
	r.wants("air.temperature", map[string]string{"2026-12-23 12:00:30": "", "2026-12-23 15:00:30": "20.5"})
	if got := r.Began(); !got.Equal(r.now.Add(-2 * time.Minute)) {
		t.Errorf("it began at %v", got)
	}
}

func TestClockGoesForwardAndBack(t *testing.T) {
	r := newRig(t, "Europe/Berlin", "2026-12-23 12:00:00")
	r.record("air.temperature", "20.5")
	r.pass(20 * time.Minute)
	r.set("2026-12-23 16:00:00")
	r.record("air.temperature", "23.5")
	r.pass(20 * time.Minute)
	r.wants("air.temperature", map[string]string{"2026-12-23 12:19:00": "20.5", "2026-12-23 13:00:00": "", "2026-12-23 16:10:00": "23.5"})
	r.set("2026-12-23 12:41:00") // it was wrong
	r.record("air.temperature", "21.5")
	r.pass(20 * time.Minute)
	r.wants("air.temperature", map[string]string{"2026-12-23 12:19:00": "20.5", "2026-12-23 12:50:00": "21.5", "2026-12-23 16:10:00": ""})
	if !strings.Contains(r.file("2026-12-23"), "T16:01:00+01:00 air.temperature 23.5") {
		t.Error("what was cancelled is gone from the file")
	}
}

// Days that a wrong clock wrote, and even packed, are cancelled when they really come.
func TestClockDaysAhead(t *testing.T) {
	t.Parallel()
	r := newRig(t, "Europe/Berlin", "2026-12-23 12:00:00")
	r.record("air.temperature", "20.5")
	r.pass(20 * time.Minute)
	r.set("2026-12-25 23:00:00")
	r.record("air.temperature", "30.5")
	r.pass(2 * time.Hour) // the 25th is packed now
	r.set("2026-12-23 14:20:00")
	r.record("air.temperature", "21.5")
	r.pass(72 * time.Hour)
	r.wants("air.temperature", map[string]string{
		"2026-12-23 12:19:00": "20.5", "2026-12-23 13:00:00": "", "2026-12-23 15:00:00": "21.5",
		"2026-12-25 12:00:00": "21.5", "2026-12-25 23:30:00": "21.5", "2026-12-26 00:30:00": "21.5",
	})
	sums, _, err := r.parts("2026-12-25", func(string) bool { return true }, r.now.Unix(), true)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "the highest of the 25th", sums["air.temperature"].sum.High, 21.5)
	text, err := r.read("2026-12-25", func(string) bool { return true })
	if err != nil || !strings.Contains(string(text.text), "# 2026-12-25T23:01:00+01:00 air.temperature 30.5") {
		t.Errorf("the cancelled line is gone, %v:\n%s", err, text.text)
	}
}

// A small computer starts hours behind. What it already knows must survive that.
func TestStartWithTheClockBehind(t *testing.T) {
	r := newRig(t, "Europe/Berlin", "2026-12-23 12:00:00")
	r.record("air.temperature", "20.5")
	r.pass(time.Hour)
	r.close()
	text := r.file("2026-12-23")
	r.set("2026-12-23 06:00:00")
	r.record("air.temperature", "30.5")
	r.pass(6 * time.Minute)
	if r.file("2026-12-23") != text {
		t.Error("something was written while the clock is behind")
	}
	r.pass(15 * time.Minute) // nobody corrects it, so it is believed
	r.wants("air.temperature", map[string]string{"2026-12-23 06:10:00": "30.5", "2026-12-23 12:30:00": ""})
}

func TestTwoHearths(t *testing.T) {
	r := newRig(t, "Europe/Berlin", "2026-12-23 12:00:00")
	if _, err := Open(r.folder, r.zone, slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), "another Hearth") {
		t.Errorf("a second one may write too: %v", err)
	}
	r.record("air.temperature", "20.5")
	r.save()
	n := 0
	if s, err := Read(r.folder); err != nil || s.Export("", "", func(string) bool { return true }, func([]string) error { n++; return nil }) != nil || n != 2 { // its value, and that it is not known after the last line
		t.Errorf("reading beside it gives %d lines, %v", n, err)
	}
}

func TestDiskThatDoesNotTakeAnything(t *testing.T) {
	t.Parallel()
	r := newRig(t, "Europe/Berlin", "2026-12-23 12:00:00")
	r.record("air.temperature", "20.5")
	r.save()
	log := r.path("2026-12-23", ".log")
	aside := log + ".aside"
	if err := os.Rename(log, aside); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(log, 0o700); err != nil { // nothing can be written there
		t.Fatal(err)
	}
	r.now = r.now.Add(time.Minute)
	r.record("air.temperature", "21.5")
	for range 3 {
		if err := r.Save(); err == nil || !r.Failing() {
			t.Fatal("nobody hears that it is not saved")
		}
	}
	if n := strings.Count(r.log.String(), "not saved"); n != 1 {
		t.Errorf("the log says it %d times", n)
	}
	if err := os.Remove(log); err != nil {
		t.Fatal(err)
	}
	// Half a line got through before the disk was full.
	good, err := os.ReadFile(aside)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(log, append(good, "2026-12-23T12:0"...), 0o600); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(time.Minute)
	r.Tick(r.now)
	r.save()
	if r.Failing() {
		t.Error("it still says that it fails")
	}
	r.wants("air.temperature", map[string]string{"2026-12-23 12:00:30": "20.5", "2026-12-23 12:01:00": "21.5"})

	// After a day in memory the oldest part is given up.
	if err := os.Rename(log, aside); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(log, 0o700); err != nil {
		t.Fatal(err)
	}
	for end := r.now.Add(26 * time.Hour); r.now.Before(end); {
		r.now = r.now.Add(time.Minute)
		r.Tick(r.now)
		if r.now.Minute()%5 == 0 {
			r.Save()
		}
	}
	if len(r.waiting) > 3000 || !strings.Contains(r.log.String(), "a part of the history is lost") {
		t.Errorf("%d lines wait", len(r.waiting))
	}
}

func TestDamagedDayIsSaid(t *testing.T) {
	t.Parallel()
	r := newRig(t, "Europe/Berlin", "2026-12-22 12:00:00")
	r.record("air.temperature", "20.5")
	r.pass(36 * time.Hour)
	path := r.path("2026-12-22", ".gz")
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string][]byte{
		"empty": {}, "cut": good[:len(good)-5], "other": []byte("nothing of ours, but long enough"),
		"changed": append(bytes.Clone(good[:len(good)-12]), "............"...), "contents": gzipped(t, "# contents {{{{\n"), "heading": gzipped(t, "something else\n"),
	} {
		if err := os.WriteFile(path, bad, 0o600); err != nil {
			t.Fatal(err)
		}
		c, err := r.Chart(Ask{Of: Of{Things: []string{"air"}, Fact: "temperature"}, Span: home.SpanWeek, At: r.now}, r.now)
		if err == nil || !strings.Contains(err.Error(), "2026-12-22") {
			t.Errorf("%s: the error is %v", name, err)
		}
		if c.Whole.Known == 0 || c.Whole.Mean != 20.5 {
			t.Errorf("%s: the other days are lost too", name)
		}
	}
	r.crash() // a damaged day keeps nobody from starting
}

// TestAnythingThatHappens compares the store with a table of every second, over random changes, silences, crashes, clean
// ends and days, before and after packing.
func TestAnythingThatHappens(t *testing.T) {
	for seed := range uint64(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			random := rand.New(rand.NewPCG(seed, 1))
			r := newRig(t, "Europe/Berlin", "2026-10-24 20:00:00") // the clocks change that night
			start := r.now.Unix()
			type value struct {
				v     float64
				known bool
			}
			table := make([]value, 40*3600)
			var now value
			saved := start
			fill := func(from, to int64, v value) {
				for at := from; at < to && at-start < int64(len(table)); at++ {
					table[at-start] = v
				}
			}
			last := r.now.Unix()
			advance := func(d time.Duration) {
				for end := r.now.Add(d); r.now.Before(end); {
					r.now = r.now.Add(min(time.Minute, end.Sub(r.now)))
					r.Tick(r.now)
				}
				fill(last, r.now.Unix(), now)
				last = r.now.Unix()
			}
			r.Tick(r.now)
			for r.now.Unix()-start < 36*3600 {
				advance(time.Duration(5+random.IntN(3000)) * time.Second)
				switch n := random.IntN(20); {
				case n < 12:
					now = value{float64(random.IntN(50)) / 2, true}
					r.record("air.temperature", fmt.Sprint(now.v))
				case n < 14:
					now = value{}
					r.record("air.temperature", Unknown)
				case n < 17:
					r.save()
					saved = r.now.Unix()
				case n < 19:
					r.crash()
					fill(saved, last, value{})
					now = value{}
					r.now = r.now.Add(time.Duration(random.IntN(5000)) * time.Second)
					last = r.now.Unix()
					r.Tick(r.now)
					saved = last
				default:
					r.close()
					now = value{}
					r.Tick(r.now)
					saved = last
				}
			}
			check := func(when string) {
				t.Helper()
				var bounds []time.Time
				for at := start; at <= r.now.Unix(); at += 60 * int64(1+random.IntN(30)) {
					bounds = append(bounds, time.Unix(at, 0))
				}
				got, err := r.Pieces(Of{Things: []string{"air"}, Fact: "temperature"}, bounds, r.now)
				if err != nil {
					t.Fatal(err)
				}
				for i, p := range got {
					var known, total float64
					low, high := math.Inf(1), math.Inf(-1)
					for at := bounds[i].Unix(); at < min(bounds[i+1].Unix(), r.now.Unix()); at++ {
						if v := table[at-start]; v.known {
							known, total, low, high = known+1, total+v.v, min(low, v.v), max(high, v.v)
						}
					}
					if p.Known != known || known > 0 && (math.Abs(p.Mean-total/known) > 1e-9 || p.Low != low || p.High != high) {
						t.Fatalf("seed %d, %s, from %v to %v: got %+v, want known %v, mean %v, %v to %v", seed, when, bounds[i], bounds[i+1], p, known, total/known, low, high)
					}
				}
			}
			check("while it runs")
			r.save()
			check("after a save")
			r.crash()
			check("after a start")
		})
	}
}

func gzipped(t *testing.T, text string) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := member(&out, gzip.NewWriter(nil), []byte(text)); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
