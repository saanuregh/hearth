package hub

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/saanuregh/hearth/internal/config"
	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/home/drivertest"
)

var (
	lampCaps  = home.Caps{Class: home.Light, Switch: true, Dim: true, White: true}
	stripCaps = home.Caps{Class: home.Light, Switch: true, Dim: true, Color: true}
	plugCaps  = home.Caps{Class: home.Plug, Switch: true, Readings: []home.Quantity{home.Power}}
	airCaps   = home.Caps{Class: home.Other, Switch: true, Modes: []home.Mode{"quiet", "auto"}, Readings: []home.Quantity{home.PM25}}
)

func at(level int) home.State {
	return home.State{Settings: home.Settings{On: new(level > 0), Level: new(max(1, level))}}
}

func watts(w float64) home.State {
	return home.State{Settings: home.Settings{On: new(true)}, Readings: map[home.Quantity]float64{home.Power: w}}
}

var (
	on  = home.Change{Settings: home.Settings{On: new(true)}}
	off = home.Change{Settings: home.Settings{On: new(false)}}
)

func level(n int) home.Change { return home.Change{Settings: home.Settings{Level: &n}} }

// rig is a home of scripted things. Things are added first, then it runs.
type rig struct {
	*Hub
	t      *testing.T
	config *config.Config
	folder string // of the history
	log    *slog.Logger
	clock  func() time.Time
	end    func()
}

func newRig(t *testing.T) *rig {
	return &rig{t: t, config: &config.Config{House: home.House{Place: home.Place{Zone: time.UTC}}, Groups: map[string]config.Group{}}}
}

func (r *rig) add(id string, d home.Driver) *config.Thing {
	kind := home.Kind{Name: "script", Title: "Script", New: func(home.Options) (home.Driver, error) { return d, nil }}
	r.config.Things = append(r.config.Things, config.Thing{ID: id, Name: id, Kind: kind, Caps: d.Caps()})
	return &r.config.Things[len(r.config.Things)-1]
}

func (r *rig) script(id string, caps home.Caps, start home.State) *drivertest.Script {
	s := &drivertest.Script{Can: caps, Start: start}
	r.add(id, s)
	return s
}

func (r *rig) group(id string, lamps ...string) {
	r.config.Groups[id] = config.Group{Name: id, Lamps: lamps}
}

func (r *rig) mood(id string, sets map[string]home.Settings) {
	r.config.Moods = append(r.config.Moods, home.Mood{ID: id, Name: id, Sets: sets})
}

func (r *rig) start() *rig {
	r.t.Helper()
	plain := &http.Client{}
	h, err := New(Options{Config: r.config, Clients: map[string]*http.Client{"": plain, "cloud": plain}, Folder: r.folder, Log: r.log, clock: r.clock})
	if err != nil {
		r.t.Fatal(err)
	}
	r.Hub = h
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- h.Run(ctx) }()
	ended := false
	r.end = func() {
		if ended {
			return
		}
		ended = true
		cancel()
		if err := <-done; err != nil {
			r.t.Error(err)
		}
	}
	r.t.Cleanup(r.end)
	synctest.Wait()
	return r
}

func (r *rig) do(id string, c home.Change) {
	r.t.Helper()
	if err := r.Do(context.Background(), id, c, false); err != nil {
		r.t.Fatalf("%s: %v", id, err)
	}
}

func (r *rig) refuses(want error, id string, c home.Change) {
	r.t.Helper()
	if err := r.Do(context.Background(), id, c, false); !errors.Is(err, want) {
		r.t.Errorf("%s: got %v, want %v", id, err, want)
	}
}

func (r *rig) thing(id string) *home.Thing { return r.Snapshot().Thing(id) }

// levels are the confirmed levels, 0 for off.
func (r *rig) levels(ids ...string) (out []int) {
	for _, id := range ids {
		s := r.thing(id).State
		if s.On == nil || !*s.On {
			out = append(out, 0)
		} else {
			out = append(out, *s.Level)
		}
	}
	return out
}

func (r *rig) wantLevels(want []int, ids ...string) {
	r.t.Helper()
	if got := r.levels(ids...); !slices.Equal(got, want) {
		r.t.Errorf("%v are at %v, want %v", ids, got, want)
	}
}

// setUp changes a script that runs. Its lock, taken by Runs, passes the change on to the driver's goroutine.
func setUp(s *drivertest.Script, change func()) {
	change()
	s.Runs()
}

func wait(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func TestSnapshotAtEachMinuteAndLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		s := r.script("lamp", lampCaps, at(45))
		r.script("mute", lampCaps, home.State{}).Mute = true
		r.start()
		start := time.Now()
		changed, stop := r.Watch()
		defer stop()
		var moments []time.Duration
		quit := make(chan struct{})
		defer close(quit)
		go func() {
			for {
				select {
				case <-changed:
					moments = append(moments, time.Since(start))
				case <-quit:
					return
				}
			}
		}()
		expect := func(want ...time.Duration) {
			t.Helper()
			for _, w := range want {
				if !slices.Contains(moments, w) {
					t.Errorf("no snapshot at %v, only at %v", w, moments)
				}
			}
		}
		wait(20 * time.Second)
		expect(10 * time.Second) // silent
		setUp(s, func() { s.Mute = true })
		r.do("lamp", level(50))
		rev := r.Snapshot().Rev
		wait(3 * time.Minute)
		expect(20*time.Second, 20300*time.Millisecond, 25*time.Second, 35*time.Second, time.Minute, 2*time.Minute, 3*time.Minute)
		if len(moments) > 12 || r.Snapshot().Rev <= rev {
			t.Errorf("snapshots at %v", moments)
		}
	})
}

func TestUnknownIsNotZero(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.script("a", plugCaps, watts(40))
		b := r.script("b", plugCaps, home.State{})
		setUp(b, func() { b.Mute = true })
		r.script("switch", home.Caps{Class: home.Plug, Switch: true}, home.State{Settings: home.Settings{On: new(true)}})
		lamp := r.script("lamp", lampCaps, home.State{})
		setUp(lamp, func() { lamp.Mute = true })
		r.config.Graphs = []home.Source{{Quantity: home.Power}, {Thing: "a", Quantity: home.Power}}
		r.start()
		if l := r.thing("lamp"); l.Known || l.Condition != home.Connecting || l.State.On != nil {
			t.Errorf("before the first answer: %+v", l)
		}
		if h := r.History(); len(h.Lines) != 2 || len(h.Lines[0]) != 0 {
			t.Errorf("graphs before the first minute: %v", h.Lines)
		}
		if _, ok := r.Snapshot().Energy.Today.Plugs["b"]; ok {
			t.Error("a plug that said nothing has used nothing")
		}

		// A command waits for the first state, and fails without one.
		r.do("lamp", level(30))
		wait(4 * time.Second)
		if l := r.thing("lamp"); *l.Shown().Level != 30 || !l.FailedAt.IsZero() {
			t.Errorf("while waiting: %+v", l)
		}
		wait(time.Second)
		if l := r.thing("lamp"); !l.Asked.Empty() || l.FailedAt.IsZero() || l.Known {
			t.Errorf("after 5 s: %+v", l)
		}

		wait(time.Minute)
		if h := r.History(); h.Lines[0][0] != nil || *h.Lines[1][0] != 40 {
			t.Error("a sum without one of its plugs has a value")
		}
		setUp(b, func() { b.Mute = false })
		b.Start = watts(2)
		b.Drop(errors.New("gone"))
		wait(time.Minute)
		h := r.History()
		if len(h.Lines[0]) != 2 || h.Lines[0][1] == nil || *h.Lines[0][1] != 42 {
			t.Errorf("the sum is %v", h.Lines[0])
		}
		if !h.Until.Equal(time.Now().Truncate(time.Minute)) || h.Until.Sub(h.Since) != time.Minute {
			t.Errorf("the history runs from %v to %v", h.Since, h.Until)
		}
	})
}

func TestHistoryIsADayLong(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		s := r.script("a", plugCaps, watts(1))
		r.config.Graphs = []home.Source{{Thing: "a", Quantity: home.Power}}
		r.start()
		wait(time.Hour)
		early := r.History()
		s.Report(watts(5))
		wait(24 * time.Hour)
		h := r.History()
		if len(h.Lines[0]) != 24*60 || h.Until.Sub(h.Since) != 24*time.Hour-time.Minute || *h.Lines[0][0] != 5 {
			t.Errorf("%d points from %v to %v, the first %v", len(h.Lines[0]), h.Since, h.Until, *h.Lines[0][0])
		}
		if len(early.Lines[0]) != 60 || *early.Lines[0][0] != 1 {
			t.Error("a history that was handed out has changed")
		}
	})
}

func TestAlarmHoldsBetweenItsLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		s := r.script("air", airCaps, home.State{})
		r.start()
		for _, c := range []struct {
			dust float64
			want bool
		}{{33, false}, {35, false}, {36, true}, {33, true}, {30, true}, {29, false}, {33, false}} {
			s.Report(home.State{Readings: map[home.Quantity]float64{home.PM25: c.dust}})
			synctest.Wait()
			if got := slices.Contains(r.thing("air").Alarms, home.PM25); got != c.want {
				t.Errorf("at %v the alarm is %v", c.dust, got)
			}
		}
	})
}

func TestMusicPollKeepsTheCount(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		s := r.script("music", home.Caps{Class: home.Other, Media: true}, home.State{})
		r.start()
		start := time.Now()
		play := func(position int) *home.Media {
			s.Report(home.State{Media: &home.Media{Playing: true, Title: "A song", Position: position, At: time.Now()}})
			synctest.Wait()
			return r.thing("music").State.Media
		}
		play(10)
		wait(5 * time.Second)
		if m := play(16); m.Position != 10 || !m.At.Equal(start) {
			t.Errorf("a poll near the count moved it to %d", m.Position)
		}
		wait(5 * time.Second)
		if m := play(60); m.Position != 60 || !m.At.Equal(time.Now()) {
			t.Errorf("after a jump the place is %d", m.Position)
		}
	})
}

func TestSlowWatcherDoesNotHoldTheHub(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		s := r.script("lamp", lampCaps, at(1))
		r.start()
		changed, stop := r.Watch()
		for i := range 50 {
			s.Report(at(i + 1))
		}
		synctest.Wait()
		<-changed
		r.wantLevels([]int{50}, "lamp")
		stop()
		s.Report(at(9))
		synctest.Wait()
		select {
		case <-changed:
			t.Error("a signal after stop")
		default:
		}
	})
}

type calendar struct {
	*raw
	events []home.Event
	err    error
}

func (c calendar) Events(context.Context, time.Time, time.Time) ([]home.Event, error) {
	return c.events, c.err
}

func TestEventsAreMerged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		day := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
		event := func(title string, hour int) home.Event {
			return home.Event{Title: title, Start: day.Add(time.Duration(hour) * time.Hour)}
		}
		gone := errors.New("gone")
		caps := home.Caps{Class: home.Other, Agenda: true}
		r.add("a", calendar{newRaw(caps), []home.Event{event("one", 1), event("three", 3)}, nil})
		r.add("b", calendar{newRaw(caps), []home.Event{event("two", 2)}, nil})
		r.add("c", calendar{newRaw(caps), nil, gone})
		r.start()
		got, err := r.Events(context.Background(), day, day.AddDate(0, 1, 0))
		if !errors.Is(err, gone) || len(got) != 3 || got[0].Title != "one" || got[1].Title != "two" || got[2].Title != "three" {
			t.Errorf("got %v, %v", got, err)
		}
	})
}

func TestAccountBeforeRunAndCommandAfter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &drivertest.Script{Can: home.Caps{Class: home.Other, Tasks: true}}
		kind := s.Kind("tasks")
		kind.Account = "cloud"
		o := Options{Config: &config.Config{
			House:  home.House{Place: home.Place{Zone: time.UTC}},
			Things: []config.Thing{{ID: "tasks", Kind: kind, Caps: s.Can}},
		}}
		if _, err := New(o); err == nil {
			t.Error("a missing client is not noticed")
		}
		o.Clients = map[string]*http.Client{"cloud": {}}
		h, err := New(o)
		if err != nil {
			t.Fatal(err)
		}
		h.SetAccount(home.Account{ID: "cloud"})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- h.Run(ctx) }()
		wait(time.Minute)
		if s.Runs() != 0 {
			t.Error("a driver ran although its account is signed out")
		}
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
		if err := h.Do(context.Background(), "tasks", home.Change{Add: new("Milk")}, false); err == nil {
			t.Error("a stopped hub accepted a command")
		}
	})
}
