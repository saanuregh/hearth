package drivertest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

var lamp = home.Caps{Class: home.Light, Switch: true, Dim: true, Readings: []home.Quantity{home.Power}}

// spoiled is a Script with one fault, to show that the checks see it.
type spoiled struct {
	*Script
	wrongKey bool
	silent   chan struct{}
	run      func(ctx context.Context, s home.Session, good func(context.Context, home.Session) error) error
	touched  *bool
	eager    bool
}

func (d spoiled) Caps() home.Caps {
	if d.eager {
		*d.touched = true
	}
	return d.Script.Caps()
}

func (d spoiled) Run(ctx context.Context, s home.Session) error {
	good := func(ctx context.Context, s home.Session) error {
		if d.wrongKey {
			return home.ErrWrongKey
		}
		ctx, cancel := context.WithCancelCause(ctx)
		defer cancel(nil)
		go func() {
			select {
			case <-d.silent:
				cancel(errors.New("it did not answer"))
			case <-ctx.Done():
			}
		}()
		if err := d.Script.Run(ctx, s); ctx.Err() == nil {
			return err
		}
		return context.Cause(ctx)
	}
	if d.run != nil {
		return d.run(ctx, s, good)
	}
	return good(ctx, s)
}

func caseFor(change func(*spoiled)) Case {
	return Case{
		Kind:     home.Kind{Name: "script"},
		Refused:  home.ErrWrongKey,
		Patience: 50 * time.Millisecond,
		New: func(o home.Options) (home.Driver, error) {
			var d *spoiled
			if err := o.Decode(&d); err != nil {
				return nil, err
			}
			return *d, nil
		},
		Start: func(testing.TB) Fake {
			made := func(wrong bool, silent chan struct{}, touched *bool) home.Options {
				d := &spoiled{
					Script:   &Script{Can: lamp, Start: home.State{Settings: home.Settings{On: new(true), Level: new(45)}, Readings: map[home.Quantity]float64{home.Power: 5}}},
					wrongKey: wrong, silent: silent, touched: touched,
				}
				if change != nil {
					change(d)
				}
				return home.Options{Decode: func(into any) error { *into.(**spoiled) = d; return nil }}
			}
			silent, touched := make(chan struct{}), new(bool)
			return Fake{
				Options: made(false, silent, touched), Wrong: made(true, silent, touched),
				Contacted: func() bool { return *touched }, Silence: func() { close(silent) },
			}
		},
		Changes: []Step{{
			Change: home.Change{Settings: home.Settings{Level: new(60)}},
			Shows:  func(s home.State) bool { return *s.On && *s.Level == 60 },
		}},
	}
}

func TestGoodDriverPasses(t *testing.T) {
	c := caseFor(nil)
	Run(t, c)
	c.Bubble = true
	c.Patience = time.Minute
	Run(t, c)
}

func TestBrokenDriversFail(t *testing.T) {
	for check, spoil := range map[string]func(*spoiled){
		"new contacts nothing": func(d *spoiled) { d.eager = true },
		"publishes only what it declares": func(d *spoiled) {
			d.Start.Readings = map[home.Quantity]float64{home.Humidity: 50}
		},
		"names a refused credential": func(d *spoiled) {
			d.run = func(ctx context.Context, s home.Session, good func(context.Context, home.Session) error) error {
				if err := good(ctx, s); err != nil {
					return errors.New("something went wrong")
				}
				return nil
			}
		},
		"notices silence": func(d *spoiled) { d.silent = make(chan struct{}) },
		"ends when cancelled": func(d *spoiled) {
			d.run = func(ctx context.Context, s home.Session, good func(context.Context, home.Session) error) error {
				return good(context.WithoutCancel(ctx), s)
			}
		},
		"confirms after publishing": func(d *spoiled) {
			d.run = func(ctx context.Context, s home.Session, good func(context.Context, home.Session) error) error {
				published := 0
				publish := s.Publish
				s.Publish = func(state home.State) {
					if published++; published == 1 {
						publish(state)
					}
				}
				return good(ctx, s)
			}
		},
		"setting the same succeeds": func(d *spoiled) {
			d.Reply = func(c home.Change) error {
				if c.Level != nil && *c.Level == 45 {
					return errors.New("no answer")
				}
				return nil
			}
		},
	} {
		if err := checks[check](t, caseFor(spoil)); err == nil {
			t.Errorf("%q passes for a driver that breaks it", check)
		}
	}
	if len(checks) != 7 {
		t.Errorf("there are %d checks, and this test breaks 7", len(checks))
	}
}
