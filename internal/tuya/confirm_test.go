package tuya

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
	"github.com/saanuregh/hearth/internal/tuya/tuyatest"
	"github.com/saanuregh/hearth/internal/tuya/wire"
)

// A lamp may still answer with the old value, and round what it was sent.
func TestSlowAndRoundingLamp(t *testing.T) {
	sent, _ := toneOf(wire.Points{pointColor: wire.Of(paint(orange).String())})
	o := tuyatest.Options{Points: lampPoints(), Slow: 800 * time.Millisecond, Rounds: func(id int, v wire.Value) wire.Value {
		switch p := (wire.Points{id: v}); id {
		case pointWarmth:
			steps, _ := wire.As[int](p, id)
			return wire.Of(steps + 2)
		case pointColor:
			tone, _ := toneOf(p)
			tone.hue++
			return wire.Of(tone.String())
		}
		return v
	}}
	eachVersion(t, func(t *testing.T, version string) {
		for _, quiet := range []bool{false, true} {
			o := o
			o.Version, o.Quiet = version, quiet
			run(t, Light, o, []string{"dim", "white", "color"}, func(r *running) {
				for _, ask := range []home.Settings{
					{Level: new(60)},
					{Color: &home.Color{White: true, Warmth: 0.5}},
					{Color: &home.Color{RGB: orange}},
				} {
					start := time.Now()
					if err := r.ask(ask); err != nil {
						t.Errorf("quiet %v: %v", quiet, err)
					}
					if took := time.Since(start); took > 1500*time.Millisecond {
						t.Errorf("quiet %v: it took %v", quiet, took)
					}
					if got := r.last(); ask.Color != nil && *got.Color != *ask.Color || *got.Level != 60 {
						t.Errorf("quiet %v: asked for %+v, the lamp shows %+v at %d", quiet, ask.Color, got.Color, *got.Level)
					}
				}
				if tone, _ := toneOf(r.fake.Get()); tone.hue != sent.hue+1 {
					t.Errorf("the lamp has hue %d", tone.hue)
				}

				// A small change is still sent, and a colour that somebody else chose is shown as it is.
				before := len(r.sent())
				near := look.RGB{R: orange.R, G: orange.G - 3, B: orange.B}
				if err := r.ask(home.Settings{Color: &home.Color{RGB: near}}); err != nil || len(r.sent()) != before+1 {
					t.Errorf("a small change took %d frames, %v", len(r.sent())-before, err)
				}
				r.fake.Set(wire.Points{pointColor: wire.Of("00f003e80258")})
				if got := r.last(); got.Color.RGB != (look.RGB{B: 255}) {
					t.Errorf("a blue from elsewhere shows as %v", got.Color.RGB)
				}
				r.fake.Set(wire.Points{pointMode: wire.Of("white"), pointWarmth: wire.Of(515)})
				if got := r.last(); got.Color.Warmth != 0.515 {
					t.Errorf("a white from elsewhere shows as %v", got.Color.Warmth)
				}
			})
		}
	})
}

// lingering is a connection in memory that notes whether unsent data would be thrown away, as TCP does with SetLinger(0).
type lingering struct {
	net.Conn
	discards *atomic.Bool
}

func (l lingering) SetLinger(seconds int) error {
	l.discards.Store(seconds == 0)
	return nil
}

func TestUnansweredCommandIsNotDeliveredLater(t *testing.T) {
	eachVersion(t, func(t *testing.T, version string) {
		for name, c := range map[string]struct {
			silent time.Duration // before the command
			asks   bool
			want   bool
		}{"unanswered": {0, true, true}, "dead meanwhile": {17 * time.Second, true, true}, "idle": {0, false, false}} {
			synctest.Test(t, func(t *testing.T) {
				fake := tuyatest.New(tuyatest.Options{Version: version, Key: testKey, Points: plugPoints()})
				var discards atomic.Bool
				d, err := driverFor(Plug, options(version, testKey), func(ctx context.Context, n, a string) (net.Conn, error) {
					conn, err := fake.Dial(ctx, n, a)
					return lingering{conn, &discards}, err
				})
				if err != nil {
					t.Fatal(err)
				}
				commands, ended := make(chan home.Command, 1), make(chan error, 1)
				go func() { ended <- d.Run(t.Context(), home.Session{Publish: func(home.State) {}, Commands: commands}) }()
				time.Sleep(time.Second)
				fake.Silence()
				time.Sleep(c.silent)
				start, done := time.Now(), make(chan error, 2)
				if c.asks {
					commands <- home.Command{Change: home.Change{Settings: home.Settings{On: new(false)}}, Done: func(err error) { done <- err }}
				}
				if err := <-ended; err == nil {
					t.Errorf("%s: it ended without a reason", name)
				}
				if c.asks && (time.Since(start) > 4*time.Second || len(done) != 1 || <-done == nil) {
					t.Errorf("%s: after %v the command was not called failed once", name, time.Since(start))
				}
				if discards.Load() != c.want {
					t.Errorf("%s: unsent data is thrown away: %v", name, discards.Load())
				}
			})
		}
	})
}
