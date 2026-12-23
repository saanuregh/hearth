package miio

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/home/drivertest"
	"github.com/saanuregh/hearth/internal/miio/miiotest"
)

const (
	address    = "192.0.2.5"
	wrongToken = "ffeeddccbbaa99887766554433221100"
)

// bench is a fake purifier in memory, and what is needed to reach it.
type bench struct {
	*miiotest.Device
	dial dialer
}

func start(t testing.TB) bench {
	device, network := miiotest.New(miiotest.Options{}), miiotest.NewNetwork()
	go device.Serve(t.Context(), network)
	return bench{device, func(context.Context, string) (net.Conn, error) { return network.Dial(), nil }}
}

func options(token string) home.Options {
	return home.Options{Key: token, Decode: func(into any) error { into.(*settings).Address = address; return nil }}
}

func (b bench) driver(o home.Options) (home.Driver, error) {
	d, err := newPurifier(o)
	if err != nil {
		return nil, err
	}
	d.(*driver).dial = b.dial
	return d, nil
}

// session is a driver that runs.
type session struct {
	t        *testing.T
	commands chan home.Command
	states   chan home.State
	ended    chan error
}

func (b bench) run(t *testing.T, token string) *session {
	t.Helper()
	d, err := b.driver(options(token))
	if err != nil {
		t.Fatal(err)
	}
	s := &session{t, make(chan home.Command), make(chan home.State, 1000), make(chan error, 1)}
	go func() {
		s.ended <- d.Run(t.Context(), home.Session{Publish: func(state home.State) { s.states <- state }, Commands: s.commands})
	}()
	return s
}

// next is the state of the next poll.
func (s *session) next() home.State {
	s.t.Helper()
	select {
	case state := <-s.states:
		return state
	case err := <-s.ended:
		s.t.Fatalf("Run ended: %v", err)
	case <-time.After(time.Minute):
		s.t.Fatal("no state for a minute")
	}
	return home.State{}
}

func (s *session) end() error {
	s.t.Helper()
	select {
	case err := <-s.ended:
		return err
	case <-time.After(time.Minute):
		s.t.Fatal("Run did not end within a minute")
	}
	return nil
}

func (s *session) ask(want home.Settings) error {
	done := make(chan error, 1)
	s.commands <- home.Command{Change: home.Change{Settings: want}, Done: func(err error) { done <- err }}
	return <-done
}

func shows(on bool, mode home.Mode) func(home.State) bool {
	return func(s home.State) bool { return *s.On == on && *s.Mode == mode }
}

func TestDriver(t *testing.T) {
	var b bench
	drivertest.Run(t, drivertest.Case{
		Kind: Purifier,
		New:  func(o home.Options) (home.Driver, error) { return b.driver(o) },
		Start: func(t testing.TB) drivertest.Fake {
			b = start(t)
			return drivertest.Fake{
				Options: options(miiotest.Token), Wrong: options(wrongToken), Contacted: b.Contacted, Silence: b.Silence,
			}
		},
		Refused: home.ErrWrongKey,
		Changes: []drivertest.Step{
			{Change: home.Change{Settings: home.Settings{Mode: new(quiet)}}, Shows: shows(true, quiet)},
			{Change: home.Change{Settings: home.Settings{On: new(false)}}, Shows: shows(false, quiet)},
			{Change: home.Change{Settings: home.Settings{Mode: new(fast)}}, Shows: shows(true, fast)},
			{Change: home.Change{Settings: home.Settings{Mode: new(auto)}}, Shows: shows(true, auto)},
			{Change: home.Change{Settings: home.Settings{On: new(false)}}, Shows: shows(false, auto)},
			{Change: home.Change{Settings: home.Settings{On: new(true)}}, Shows: shows(true, auto)},
		},
		Bubble: true, Patience: time.Minute,
	})
}

func TestPurifierModes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := start(t)
		s := b.run(t, miiotest.Token)
		s.next()
		for _, c := range []struct {
			mode        home.Mode
			number, fan int
		}{{quiet, 1, 1}, {fast, 3, 3}, {auto, 0, 3}} {
			b.Set(miiotest.Power, false)
			if err := s.ask(home.Settings{Mode: &c.mode}); err != nil {
				t.Errorf("%s: %v", c.mode, err)
			}
			if state := s.next(); !shows(true, c.mode)(state) {
				t.Errorf("%s: published on %v, mode %q", c.mode, *state.On, *state.Mode)
			}
			if b.Get(miiotest.Power) != true || b.Get(miiotest.Mode) != c.number || b.Get(miiotest.FanLevel) != c.fan {
				t.Errorf("%s: the device has power %v, mode %v, fan level %v", c.mode, b.Get(miiotest.Power), b.Get(miiotest.Mode), b.Get(miiotest.FanLevel))
			}
		}
		// Set at the device itself, the modes that are none of ours are "".
		for _, c := range []struct {
			number, fan int
			mode        home.Mode
		}{{2, 1, ""}, {3, 1, ""}, {3, 2, ""}, {3, 3, fast}, {1, 3, quiet}, {0, 3, auto}} {
			b.Set(miiotest.Mode, c.number)
			b.Set(miiotest.FanLevel, c.fan)
			if state := s.next(); !shows(true, c.mode)(state) {
				t.Errorf("mode %d at level %d shows as %q, not %q", c.number, c.fan, *state.Mode, c.mode)
			}
		}
	})
}

func TestChangeThatIsNotTaken(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := start(t)
		s := b.run(t, miiotest.Token)
		s.next()
		b.Stick(miiotest.Mode)
		if err := s.ask(home.Settings{Mode: new(quiet)}); err == nil {
			t.Error("a change the device ignored was called done")
		}
		if state := s.next(); !shows(true, auto)(state) {
			t.Errorf("published mode %q, which the device does not have", *state.Mode)
		}
		if err := s.ask(home.Settings{On: new(false)}); err != nil {
			t.Errorf("the next change failed too: %v", err)
		}
	})
}

func TestChangeThatShowsLate(t *testing.T) {
	for stale, taken := range map[int]bool{0: true, 1: true, 2: true, 3: false} {
		synctest.Test(t, func(t *testing.T) {
			b := start(t)
			s := b.run(t, miiotest.Token)
			s.next()
			b.Lag(stale)
			began := time.Now()
			if err := s.ask(home.Settings{Mode: new(quiet)}); (err == nil) != taken {
				t.Errorf("after %d old answers: %v", stale, err)
			}
			if took, want := time.Since(began), time.Duration(min(stale, 2))*500*time.Millisecond; took != want {
				t.Errorf("after %d old answers it took %v, not %v", stale, took, want)
			}
			var last home.State
			for len(s.states) > 0 {
				last = <-s.states
			}
			if shows(true, quiet)(last) != taken {
				t.Errorf("after %d old answers it shows %q", stale, *last.Mode)
			}
		})
	}
}

// A purifier that answers slowly is not read again, or the hub would give up first.
func TestLateChangeIsAnsweredInTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := start(t)
		s := b.run(t, miiotest.Token)
		s.next()
		b.Stick(miiotest.Mode)
		b.Drop(2) // the request to set, which takes 3 seconds
		began := time.Now()
		if err := s.ask(home.Settings{Mode: new(quiet)}); err == nil {
			t.Error("a change the device ignored was called done")
		}
		if took := time.Since(began); took >= 5*time.Second {
			t.Errorf("it took %v", took)
		}
	})
}

func TestReadings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := start(t)
		b.Set(miiotest.MotorSpeed, 1150)
		s := b.run(t, miiotest.Token)
		want := map[home.Quantity]float64{home.Temperature: 23.5, home.Humidity: 48, home.PM25: 7, home.Filter: 82, home.FanSpeed: 50}
		if got := s.next().Readings; !maps.Equal(got, want) {
			t.Errorf("readings are %v, not %v", got, want)
		}
		b.Set(miiotest.MotorSpeed, 2400)
		b.Fail(miiotest.Humidity, miiotest.CodeNotReadable)
		delete(want, home.Humidity)
		want[home.FanSpeed] = 100
		if got := s.next().Readings; !maps.Equal(got, want) {
			t.Errorf("without humidity the readings are %v, not %v", got, want)
		}
		b.Fail(miiotest.Mode, miiotest.CodeNotReadable)
		if err := s.end(); err == nil {
			t.Error("Run ended without a reason when the mode was missing")
		}
	})
}

func TestFaultAndDoor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := start(t)
		s := b.run(t, miiotest.Token)
		s.next()
		for _, c := range []struct {
			fault int
			open  bool
			want  string
		}{
			{0, false, ""},
			{1, false, "sensor fault"},
			{2, false, "sensor fault"},
			{3, false, "sensor fault"},
			{4, false, "no filter"},
			{4, true, "filter door is open"},
			{0, true, "filter door is open"},
			{9, false, ""},
		} {
			b.Set(miiotest.Fault, c.fault)
			b.Set(miiotest.FilterDoor, c.open)
			if got := s.next().Fault; got != c.want {
				t.Errorf("fault %d with door open %v shows as %q, not %q", c.fault, c.open, got, c.want)
			}
		}
	})
}

func TestLostPacketsAreRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := start(t)
		b.Stray()
		b.Drop(2) // hellos
		s := b.run(t, miiotest.Token)
		s.next()
		before := len(b.Requests())
		b.Set(miiotest.Humidity, 61)
		b.Drop(2)
		if got := s.next().Readings[home.Humidity]; got != 61 {
			t.Errorf("humidity is %v after two lost packets", got)
		}
		tries := b.Requests()[before:]
		if len(tries) != 3 {
			t.Fatalf("it sent %d requests, not 3", len(tries))
		}
		for i, r := range tries[1:] {
			if r.ID != tries[0].ID {
				t.Error("a retry has another id")
			}
			if waited, want := r.At.Sub(tries[i].At), wait(i); waited != want {
				t.Errorf("try %d came after %v, not %v", i+2, waited, want)
			}
		}
		b.Silence()
		if err := s.end(); !errors.Is(err, errSilent) || errors.Is(err, home.ErrWrongKey) {
			t.Errorf("Run ended with: %v", err)
		}
	})
}

func TestDeviceRestartResetsStamp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := start(t)
		s := b.run(t, miiotest.Token)
		for range 30 {
			s.next()
		}
		if b.Hellos() != 1 {
			t.Errorf("a steady connection said hello %d times", b.Hellos())
		}
		b.Restart()
		b.Set(miiotest.Humidity, 61)
		if got := s.next().Readings[home.Humidity]; got != 61 {
			t.Errorf("humidity is %v after the restart", got)
		}
		if b.Hellos() != 2 {
			t.Errorf("it said hello %d times, not once more", b.Hellos())
		}
	})
}

// silencer makes the device fall silent before the second packet, which is the first request.
type silencer struct {
	net.Conn
	silence func()
	sent    int
}

func (s *silencer) Write(p []byte) (int, error) {
	if s.sent++; s.sent == 2 {
		s.silence()
	}
	return s.Conn.Write(p)
}

func TestWhyItCannotConnect(t *testing.T) {
	for name, c := range map[string]struct {
		token    string
		prepare  func(*bench)
		wrongKey bool
	}{
		"another token": {wrongToken, func(*bench) {}, true},
		"no token":      {"", func(*bench) {}, true},
		"short token":   {"0011", func(*bench) {}, true},
		"not hex":       {strings.Repeat("xy", 16), func(*bench) {}, true},
		"never there":   {miiotest.Token, func(b *bench) { b.Silence() }, false},
		"gone after hello": {miiotest.Token, func(b *bench) {
			dial := b.dial
			b.dial = func(ctx context.Context, a string) (net.Conn, error) {
				raw, err := dial(ctx, a)
				return &silencer{Conn: raw, silence: b.Silence}, err
			}
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b := start(t)
				c.prepare(&b)
				err := b.run(t, c.token).end()
				if err == nil || errors.Is(err, home.ErrWrongKey) != c.wrongKey {
					t.Fatalf("Run ended with: %v", err)
				}
				for _, secret := range []string{c.token, fmt.Sprint(miiotest.DeviceID), fmt.Sprintf("%08x", miiotest.DeviceID)} {
					if secret != "" && strings.Contains(err.Error(), secret) {
						t.Errorf("the error tells a secret: %v", err)
					}
				}
			})
		})
	}
}

func TestProbe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := start(t)
		b.Fail(miiotest.Favorite, miiotest.CodeNotReadable)
		r, err := probe(t.Context(), b.dial, address, miiotest.Token)
		if err != nil {
			t.Fatal(err)
		}
		if r.Model != "zhimi.airp.mb5" || r.Firmware != "2.1.4" {
			t.Errorf("model %q, firmware %q", r.Model, r.Firmware)
		}
		if len(r.Properties) != len(named)-1 || r.Properties[0] != (Property{"power", 2, 1, true}) {
			t.Errorf("properties are %+v", r.Properties)
		}
		if strings.Contains(fmt.Sprintf("%+v", r), miiotest.Token) {
			t.Error("the report holds the token")
		}
		for _, q := range b.Requests() {
			if q.Method != "miIO.info" && q.Method != "get_properties" {
				t.Errorf("a probe sent %s", q.Method)
			}
		}
		want := "[things.purifier]\ndriver = \"xiaomi-purifier\"\nname = \"Purifier\"\naddress = \"192.0.2.5\"\n"
		if got := r.Block("purifier"); got != want {
			t.Errorf("the block is\n%s", got)
		}
		if _, err := probe(t.Context(), b.dial, address, wrongToken); !errors.Is(err, home.ErrWrongKey) {
			t.Errorf("with another token: %v", err)
		}
	})
}

func TestTooManyPropertiesAreRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := start(t)
		c, err := connect(t.Context(), b.dial, address, miiotest.Token)
		if err != nil {
			t.Fatal(err)
		}
		var refused *refusal
		if _, err := c.get(t.Context(), make([]property, 16)); !errors.As(err, &refused) {
			t.Errorf("16 properties in one request: %v", err)
		}
	})
}
