package tuya

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/home/drivertest"
	"github.com/saanuregh/hearth/internal/look"
	"github.com/saanuregh/hearth/internal/tuya/tuyatest"
	"github.com/saanuregh/hearth/internal/tuya/wire"
)

const (
	testKey    = "0123456789abcdef"
	testDevice = "invented-device"
)

var (
	versions = []string{wire.V33, wire.V34, wire.V35}
	orange   = look.RGB{R: 0xff, G: 0x8a, B: 0x62}
)

func lampPoints() wire.Points {
	return wire.Points{20: wire.Of(false), 21: wire.Of("white"), 22: wire.Of(450), 23: wire.Of(120), 24: wire.Of("000003e803e8")}
}

func plugPoints() wire.Points {
	return wire.Points{1: wire.Of(true), 9: wire.Of(0), 18: wire.Of(2283), 19: wire.Of(5250), 20: wire.Of(2301)}
}

func options(version, key string, has ...string) home.Options {
	return home.Options{Key: key, Decode: func(into any) error {
		*into.(*settings) = settings{Address: "192.0.2.11", Device: testDevice, Version: version, Has: has}
		return nil
	}}
}

// driverFor makes a driver that reaches the fake in memory.
func driverFor(kind home.Kind, o home.Options, dial dialer) (home.Driver, error) {
	d, err := kind.New(o)
	if err != nil {
		return nil, err
	}
	d.(*driver).dial = dial
	return d, nil
}

func TestDriver(t *testing.T) {
	things := []struct {
		name    string
		kind    home.Kind
		has     []string
		points  func() wire.Points
		changes []drivertest.Step
	}{
		{"light", Light, []string{"dim", "white", "color"}, lampPoints, []drivertest.Step{
			{Change: home.Change{Settings: home.Settings{On: new(true)}}, Shows: func(s home.State) bool { return *s.On && *s.Level == 45 && s.Color.White && s.Color.Warmth == 0.12 }},
			{Change: home.Change{Settings: home.Settings{Level: new(1)}}, Shows: func(s home.State) bool { return *s.Level == 1 }},
			{Change: home.Change{Settings: home.Settings{Color: &home.Color{RGB: orange}}}, Shows: func(s home.State) bool { return *s.Level == 1 && *s.Color == home.Color{RGB: orange} }},
			{Change: home.Change{Settings: home.Settings{Level: new(100)}}, Shows: func(s home.State) bool { return *s.Level == 100 && *s.Color == home.Color{RGB: orange} }},
			{Change: home.Change{Settings: home.Settings{Level: new(30), Color: &home.Color{White: true, Warmth: 1}}}, Shows: func(s home.State) bool { return *s.Level == 30 && *s.Color == home.Color{White: true, Warmth: 1} }},
			{Change: home.Change{Settings: home.Settings{On: new(false)}}, Shows: func(s home.State) bool { return !*s.On }},
		}},
		{"plug", Plug, []string{"meter"}, plugPoints, []drivertest.Step{
			{Change: home.Change{Settings: home.Settings{On: new(false)}}, Shows: func(s home.State) bool { return !*s.On && s.Readings[home.Power] == 525 }},
			{Change: home.Change{Settings: home.Settings{On: new(true)}}, Shows: func(s home.State) bool { return *s.On }},
		}},
	}
	habits := map[string]tuyatest.Options{
		"plain":   {},
		"awkward": {Listed: true, Quiet: true, OnlyChanges: true, Bytewise: true, Delay: 200 * time.Millisecond},
	}
	for _, thing := range things {
		for _, version := range versions {
			for habit, o := range habits {
				t.Run(thing.name+" "+version+" "+habit, func(t *testing.T) {
					// The fake that Start makes is also the one New connects to, because a check uses one at a time.
					var fake *tuyatest.Fake
					drivertest.Run(t, drivertest.Case{
						Kind: thing.kind,
						New: func(o home.Options) (home.Driver, error) {
							return driverFor(thing.kind, o, func(ctx context.Context, n, a string) (net.Conn, error) { return fake.Dial(ctx, n, a) })
						},
						Start: func(testing.TB) drivertest.Fake {
							o := o
							o.Version, o.Key, o.Points = version, testKey, thing.points()
							fake = tuyatest.New(o)
							return drivertest.Fake{
								Options: options(version, testKey, thing.has...), Wrong: options(version, "fedcba9876543210", thing.has...),
								Contacted: fake.Contacted, Silence: fake.Silence,
							}
						},
						Refused: home.ErrWrongKey, Changes: thing.changes, Bubble: true, Patience: 30 * time.Second,
					})
				})
			}
		}
	}
}

// running is a driver on a fake, in a bubble.
type running struct {
	*testing.T
	fake     *tuyatest.Fake
	mu       sync.Mutex
	states   []home.State
	commands chan home.Command
	ended    chan error
}

func run(t *testing.T, kind home.Kind, o tuyatest.Options, has []string, check func(*running)) {
	synctest.Test(t, func(t *testing.T) {
		o.Key = testKey
		r := &running{T: t, fake: tuyatest.New(o), commands: make(chan home.Command), ended: make(chan error, 1)}
		d, err := driverFor(kind, options(o.Version, testKey, has...), r.fake.Dial)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			r.ended <- d.Run(ctx, home.Session{Publish: r.publish, Commands: r.commands})
		}()
		time.Sleep(time.Second)
		synctest.Wait()
		check(r)
		cancel()
		synctest.Wait()
	})
}

func (r *running) publish(s home.State) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.states = append(r.states, s)
}

func (r *running) last() home.State {
	r.Helper()
	synctest.Wait()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.states) == 0 {
		r.Fatal("no state was published")
	}
	return r.states[len(r.states)-1]
}

func (r *running) ask(s home.Settings) error {
	r.Helper()
	done := make(chan error, 1)
	select {
	case r.commands <- home.Command{Change: home.Change{Settings: s.Implied()}, Done: func(err error) { done <- err }}:
	case <-time.After(10 * time.Second):
		r.Fatal("the driver took no command")
	}
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		r.Fatal("the command was never done")
		return nil
	}
}

// sent lists the commands that change something.
func (r *running) sent() []tuyatest.Received {
	return slices.DeleteFunc(r.fake.Received(), func(f tuyatest.Received) bool {
		return f.Command != wire.Control && f.Command != wire.ControlNew || len(f.Points) == 0 || allNull(f.Points)
	})
}

func allNull(p wire.Points) bool {
	for _, v := range p {
		if v != "null" {
			return false
		}
	}
	return true
}

func eachVersion(t *testing.T, check func(t *testing.T, version string)) {
	for _, version := range versions {
		t.Run(version, func(t *testing.T) { check(t, version) })
	}
}

func TestLightAndPlugOnEveryVersion(t *testing.T) {
	eachVersion(t, func(t *testing.T, version string) {
		run(t, Light, tuyatest.Options{Version: version, Points: lampPoints()}, []string{"dim", "white", "color"}, func(r *running) {
			if s := r.last(); *s.On || *s.Level != 45 || *s.Color != (home.Color{White: true, Warmth: 0.12}) {
				t.Errorf("the lamp shows %+v", s.Settings)
			}
			r.fake.Set(wire.Points{22: wire.Of(1000)}) // a push names only what changed
			if s := r.last(); *s.Level != 100 || !s.Color.White || *s.On {
				t.Errorf("after a push the lamp shows %+v", s.Settings)
			}
			r.fake.Set(wire.Points{21: wire.Of("scene")})
			if s := r.last(); s.Level != nil || s.Color != nil {
				t.Errorf("in a scene of its own the lamp claims %+v", s.Settings)
			}
		})
		run(t, Plug, tuyatest.Options{Version: version, Points: plugPoints()}, []string{"meter"}, func(r *running) {
			s := r.last()
			if !*s.On || s.Readings[home.Power] != 525 || s.Readings[home.Current] != 2.283 || s.Readings[home.Voltage] != 230.1 {
				t.Errorf("the plug shows %+v", s)
			}
		})
		run(t, Plug, tuyatest.Options{Version: version, Points: plugPoints()}, nil, func(r *running) {
			if s := r.last(); s.Readings != nil {
				t.Errorf("a plug without a meter shows %v", s.Readings)
			}
		})
	})
}

func TestEveryLevelSurvives(t *testing.T) {
	for _, mode := range []string{"white", "colour"} {
		points := lampPoints()
		points[20], points[21] = wire.Of(true), wire.Of(mode)
		run(t, Light, tuyatest.Options{Version: wire.V35, Points: points}, []string{"dim", "white", "color"}, func(r *running) {
			for level := 1; level <= 100; level++ {
				if err := r.ask(home.Settings{Level: &level}); err != nil {
					t.Fatalf("%s: level %d: %v", mode, level, err)
				}
				if got := *r.last().Level; got != level {
					t.Errorf("%s: level %d came back as %d", mode, level, got)
				}
			}
			if got, _ := wire.As[int](r.fake.Get(), pointLevel); mode == "white" && got != 1000 {
				t.Errorf("level 100 is %d", got)
			}
		})
	}
}

func TestColorsDoNotJitter(t *testing.T) {
	points := lampPoints()
	points[20] = wire.Of(true)
	run(t, Light, tuyatest.Options{Version: wire.V35, Points: points}, []string{"dim", "color"}, func(r *running) {
		if s := r.last(); s.Color != nil {
			t.Errorf("a lamp without white reports %+v", *s.Color)
		}
		for _, c := range []look.RGB{{R: 0xa7, G: 0xa6, B: 0xff}, {R: 1, G: 2, B: 3}, {R: 200, G: 199, B: 201}, {R: 255}, {}, {R: 200, G: 198, B: 201}} {
			if err := r.ask(home.Settings{Color: &home.Color{RGB: c}}); err != nil {
				t.Errorf("%v: %v", c, err)
			}
			time.Sleep(2 * repairEvery)
			if got := r.last(); got.Color.RGB != c || *got.Level != 45 {
				t.Errorf("%v at 45 came back as %v at %d", c, got.Color.RGB, *got.Level)
			}
		}
		before, _ := wire.As[string](r.fake.Get(), pointColor)
		if err := r.ask(home.Settings{Level: new(80)}); err != nil {
			t.Error(err)
		}
		if after, _ := wire.As[string](r.fake.Get(), pointColor); after[:8] != before[:8] || after[8:] != "0320" {
			t.Errorf("dimming turned %s into %s", before, after)
		}
	})
}

func TestWrongKeyIsNamed(t *testing.T) {
	eachVersion(t, func(t *testing.T, version string) {
		synctest.Test(t, func(t *testing.T) {
			fake := tuyatest.New(tuyatest.Options{Version: version, Key: testKey, Points: lampPoints()})
			const wrong = "fedcba9876543210"
			d, err := driverFor(Light, options(version, wrong), fake.Dial)
			if err != nil {
				t.Fatal(err)
			}
			err = d.Run(t.Context(), home.Session{Publish: func(home.State) { t.Error("it published a state") }})
			if !errors.Is(err, home.ErrWrongKey) {
				t.Errorf("a wrong key gives %v", err)
			}
			if text := fmt.Sprint(err); strings.Contains(text, wrong) || strings.Contains(text, testDevice) {
				t.Errorf("the error gives a secret away: %s", text)
			}

			refused := errors.New("connection refused")
			d, _ = driverFor(Light, options(version, testKey), func(context.Context, string, string) (net.Conn, error) { return nil, refused })
			if err := d.Run(t.Context(), home.Session{}); !errors.Is(err, refused) || errors.Is(err, home.ErrWrongKey) {
				t.Errorf("a refused connection gives %v", err)
			}
			d, _ = driverFor(Light, options(version, testKey), func(ctx context.Context, _, _ string) (net.Conn, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			})
			start := time.Now()
			if err := d.Run(t.Context(), home.Session{}); !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, home.ErrWrongKey) || time.Since(start) != 5*time.Second {
				t.Errorf("a dial that hangs gives %v after %v", err, time.Since(start))
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			d, _ = driverFor(Light, options(version, wrong), fake.Dial)
			fake.Silence()
			if err := d.Run(ctx, home.Session{}); errors.Is(err, home.ErrWrongKey) {
				t.Errorf("cancelling while connecting gives %v", err)
			}
		})
	})
}

func TestDeadAfterSilence(t *testing.T) {
	eachVersion(t, func(t *testing.T, version string) {
		run(t, Plug, tuyatest.Options{Version: version, Points: plugPoints()}, nil, func(r *running) {
			time.Sleep(10 * time.Minute) // heartbeats alone keep it alive
			select {
			case err := <-r.ended:
				t.Fatalf("a healthy connection ended: %v", err)
			default:
			}
			beats := 0
			for _, f := range r.fake.Received() {
				if f.Command == wire.Heartbeat {
					beats++
				}
			}
			if beats < 59 || beats > 61 {
				t.Errorf("%d heartbeats in 10 minutes", beats)
			}
			r.fake.Silence()
			start := time.Now()
			err := <-r.ended
			if took := time.Since(start); err == nil || took < 15*time.Second || took > 25*time.Second {
				t.Errorf("silence was noticed after %v: %v", took, err)
			}
		})
	})
}

func TestOneFramePerMood(t *testing.T) {
	eachVersion(t, func(t *testing.T, version string) {
		run(t, Light, tuyatest.Options{Version: version, Points: lampPoints()}, []string{"dim", "white", "color"}, func(r *running) {
			for i, mood := range []struct {
				ask  home.Settings
				want []int
			}{
				{home.Settings{Level: new(60), Color: &home.Color{RGB: orange}}, []int{20, 21, 24}},
				{home.Settings{Level: new(30), Color: &home.Color{White: true, Warmth: 0.5}}, []int{21, 22, 23}},
				{home.Settings{Level: new(30), Color: &home.Color{White: true, Warmth: 0.7}}, []int{23}},
			} {
				if err := r.ask(mood.ask); err != nil {
					t.Fatal(err)
				}
				sent := r.sent()
				if len(sent) != i+1 {
					t.Fatalf("mood %d took %d frames in all", i+1, len(sent))
				}
				var named []int
				for id := range sent[i].Points {
					named = append(named, id)
				}
				slices.Sort(named)
				if !slices.Equal(named, mood.want) {
					t.Errorf("mood %d sent points %v, not %v", i+1, named, mood.want)
				}
			}
		})
	})
}

func TestNeverMoreThanOneCommandPer300ms(t *testing.T) {
	run(t, Light, tuyatest.Options{Version: wire.V34, Points: lampPoints()}, []string{"dim"}, func(r *running) {
		for level := 50; level < 60; level++ {
			if err := r.ask(home.Settings{Level: &level}); err != nil {
				t.Fatal(err)
			}
		}
		sent := r.sent()
		if len(sent) != 10 {
			t.Fatalf("%d frames for 10 changes", len(sent))
		}
		for i := 1; i < len(sent); i++ {
			if gap := sent[i].At.Sub(sent[i-1].At); gap < 300*time.Millisecond {
				t.Errorf("command %d came after %v", i+1, gap)
			}
		}
	})
}

func TestSettingTheSameValueSucceeds(t *testing.T) {
	points := lampPoints()
	points[20], points[22] = wire.Of(true), wire.Of(454) // 45, though Hearth itself would send 450
	run(t, Light, tuyatest.Options{Version: wire.V35, Points: points, OnlyChanges: true}, []string{"dim", "white", "color"}, func(r *running) {
		start := time.Now()
		if err := r.ask(home.Settings{Level: new(45), Color: &home.Color{White: true, Warmth: 0.12}}); err != nil {
			t.Error(err)
		}
		if len(r.sent()) != 0 || time.Since(start) != 0 {
			t.Errorf("setting what is set sent %d frames and took %v", len(r.sent()), time.Since(start))
		}
	})
}

func TestQuietDeviceIsAsked(t *testing.T) {
	eachVersion(t, func(t *testing.T, version string) {
		o := tuyatest.Options{Version: version, Points: lampPoints(), Quiet: true, Stuck: []int{pointLevel}}
		run(t, Light, o, []string{"dim"}, func(r *running) {
			start := time.Now()
			if err := r.ask(home.Settings{On: new(true)}); err != nil || !*r.last().On {
				t.Errorf("switching gave %v", err)
			}
			if took := time.Since(start); took < 500*time.Millisecond || took > time.Second {
				t.Errorf("confirming took %v", took)
			}
			err := r.ask(home.Settings{Level: new(60)})
			if err == nil || !strings.Contains(err.Error(), "level 45") {
				t.Errorf("a lamp that kept its level gave %v", err)
			}
			if *r.last().Level != 45 {
				t.Errorf("the lamp shows level %d", *r.last().Level)
			}
			r.fake.Silence()
			start = time.Now()
			if err := r.ask(home.Settings{On: new(false)}); err == nil || time.Since(start) > 5*time.Second {
				t.Errorf("a silent lamp gave %v after %v", err, time.Since(start))
			}
			if !*r.last().On {
				t.Error("the lamp shows what was asked, not what it reported")
			}
		})
	})
}

// Another report while the driver checks on a command is not the answer to its question.
func TestOtherReportsDoNotFailACommand(t *testing.T) {
	o := tuyatest.Options{Version: wire.V35, Points: lampPoints(), Quiet: true, Delay: 400 * time.Millisecond}
	run(t, Light, o, []string{"dim", "white"}, func(r *running) {
		// The lamp acknowledges after 0.4 s, is asked at 0.9 s and answers at 1.3 s.
		time.AfterFunc(1100*time.Millisecond, func() { r.fake.Set(wire.Points{23: wire.Of(900)}) })
		if err := r.ask(home.Settings{Level: new(60)}); err != nil {
			t.Error(err)
		}
		if s := r.last(); *s.Level != 60 || s.Color.Warmth != 0.9 {
			t.Errorf("the lamp shows %+v", s.Settings)
		}
	})
}

func TestBothKindsOfQuery(t *testing.T) {
	for _, version := range []string{wire.V33, wire.V34} {
		for _, listed := range []bool{false, true} {
			run(t, Plug, tuyatest.Options{Version: version, Points: plugPoints(), Listed: listed}, []string{"meter"}, func(r *running) {
				if s := r.last(); !*s.On || s.Readings[home.Voltage] != 230.1 {
					t.Errorf("%s, by list %v: the plug shows %+v", version, listed, s)
				}
				time.Sleep(5 * time.Minute)
				plain, lists, refreshes := 0, 0, 0
				for _, f := range r.fake.Received() {
					switch {
					case f.Command == wire.Refresh:
						refreshes++
					case f.Command == wire.Query || f.Command == wire.QueryNew:
						plain++
					case len(f.Points) > 0 && allNull(f.Points):
						lists++
					}
				}
				want := [2]int{6, 0}
				if listed {
					want = [2]int{1, 6} // it is refused once per connection
				}
				if got := [2]int{plain, lists}; got != want || refreshes != 10 {
					t.Errorf("%s, by list %v: %v queries and %d refreshes in 5 minutes, not %v and 10", version, listed, got, refreshes, want)
				}
			})
		}
	}
}

// A push may come between a query and its answer, and must not pass for it.
func TestFirstStateIsWhole(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := tuyatest.New(tuyatest.Options{Version: wire.V35, Key: testKey, Points: lampPoints(), Delay: time.Second})
		d, err := driverFor(Light, options(wire.V35, testKey, "dim"), fake.Dial)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		states := make(chan home.State, 10)
		ended := make(chan error, 1)
		go func() { ended <- d.Run(ctx, home.Session{Publish: func(s home.State) { states <- s }}) }()
		time.Sleep(500 * time.Millisecond)
		fake.Set(wire.Points{20: wire.Of(true)})
		synctest.Wait()
		if len(states) != 0 {
			t.Errorf("a push alone was published: %+v", <-states)
		}
		if s := <-states; !*s.On || *s.Level != 45 {
			t.Errorf("the first state is %+v", s)
		}
		cancel()
		<-ended
	})
}
