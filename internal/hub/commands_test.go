package hub

import (
	"context"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/home/drivertest"
	"github.com/saanuregh/hearth/internal/look"
)

func TestFailedCommandRestoresTrueValue(t *testing.T) {
	for name, fail := range map[string]func(*drivertest.Script) time.Duration{
		"refused": func(s *drivertest.Script) time.Duration {
			setUp(s, func() { s.Reply = func(home.Change) error { return errors.New("no") } })
			return 0
		},
		"no answer": func(s *drivertest.Script) time.Duration { setUp(s, func() { s.Mute = true }); return answerWithin },
		"dropped": func(s *drivertest.Script) time.Duration {
			setUp(s, func() { s.Mute = true })
			time.AfterFunc(time.Second, func() { s.Drop(errors.New("gone")) })
			return time.Second
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRig(t)
				s := r.script("lamp", lampCaps, at(45))
				r.start()
				after := fail(s)
				r.do("lamp", level(60))
				if after > 0 {
					if l := r.thing("lamp"); *l.Shown().Level != 60 || *l.State.Level != 45 || !l.AskedAt.Equal(time.Now()) {
						t.Errorf("right after asking: %+v", l)
					}
				}
				wait(after)
				l := r.thing("lamp")
				if !l.Asked.Empty() || *l.Shown().Level != 45 || !l.FailedAt.Equal(time.Now()) {
					t.Errorf("after the failure: %+v", l)
				}
				wait(failedFor - time.Millisecond)
				if r.thing("lamp").FailedAt.IsZero() {
					t.Error("the failure was forgotten too early")
				}
				wait(time.Millisecond)
				if !r.thing("lamp").FailedAt.IsZero() {
					t.Error("the failure is still shown")
				}
			})
		})
	}
}

func TestNewestDragWins(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		s := r.script("lamp", stripCaps, at(10))
		setUp(s, func() { s.Delay = 200 * time.Millisecond })
		r.start()
		red := home.Color{RGB: look.RGB{R: 255}}
		for _, c := range []home.Change{level(20), level(30), {Settings: home.Settings{Color: &red}}, level(40)} {
			r.do("lamp", c)
		}
		if got := r.thing("lamp").Shown(); *got.Level != 40 || *got.Color != red {
			t.Errorf("shown is %+v", got)
		}
		wait(time.Second)
		seen := s.Seen()
		if len(seen) != 2 || *seen[0].Level != 20 || *seen[1].Level != 40 || *seen[1].Color != red || !*seen[0].On {
			t.Errorf("the driver saw %+v", seen)
		}

		// Off leaves nothing of what waited.
		r.do("lamp", level(50))
		r.do("lamp", level(60))
		r.do("lamp", off)
		if a := r.thing("lamp").Asked; *a.On || a.Level != nil {
			t.Errorf("asked is %+v", a)
		}
		wait(time.Second)
		if seen = s.Seen(); len(seen) != 4 || *seen[3].On || seen[3].Level != nil || seen[3].Color != nil {
			t.Errorf("the driver saw %+v", seen)
		}
	})
}

func TestPressesKeepTheirTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		s := r.script("music", home.Caps{Class: home.Other, Media: true}, home.State{Media: &home.Media{}})
		setUp(s, func() { s.Delay = 2 * time.Second })
		r.start()
		next := home.Change{Skip: new(home.Next)}
		for _, c := range []home.Change{next, next, {Volume: new(10)}, {Volume: new(20)}, next, {Seek: new(5)}, next, {Seek: new(9)}} {
			r.do("music", c)
		}
		wait(20 * time.Second)
		var got []string
		for _, c := range s.Seen() {
			switch {
			case c.Skip != nil:
				got = append(got, "skip")
			case c.Volume != nil && *c.Volume == 20:
				got = append(got, "volume 20")
			case c.Seek != nil:
				got = append(got, "seek")
			default:
				got = append(got, "?")
			}
		}
		if want := []string{"skip", "skip", "volume 20", "skip", "seek", "skip", "seek"}; !slices.Equal(got, want) {
			t.Errorf("the driver saw %v, want %v", got, want)
		}
		if !r.thing("music").FailedAt.IsZero() {
			t.Error("a press that only waited for its turn counts as failed")
		}
	})
}

func TestCommandNobodyTookIsWithdrawn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		s := r.script("lamp", lampCaps, at(45))
		setUp(s, func() { s.Delay = 7 * time.Second })
		r.start()
		r.do("lamp", level(50))
		wait(time.Second)
		r.do("lamp", level(60)) // is sent when the first one times out, and times out itself while the driver is busy
		wait(20 * time.Second)
		if seen := s.Seen(); len(seen) != 1 {
			t.Errorf("the driver saw %d commands", len(seen))
		}
		r.wantLevels([]int{50}, "lamp")
	})
}

// raw lets a test answer by hand.
type raw struct {
	caps     home.Caps
	sessions chan home.Session
	end      chan error
}

func newRaw(caps home.Caps) *raw {
	return &raw{caps, make(chan home.Session, 9), make(chan error, 9)}
}

func (d *raw) Caps() home.Caps { return d.caps }

func (d *raw) Run(ctx context.Context, s home.Session) error {
	d.sessions <- s
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-d.end:
		return err
	}
}

func TestLateRepliesDoNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		d := newRaw(lampCaps)
		r.add("lamp", d)
		r.start()
		first := <-d.sessions
		first.Publish(at(45))
		synctest.Wait()

		r.do("lamp", level(50))
		timedOut := <-first.Commands
		wait(answerWithin)
		r.do("lamp", level(60))
		open := <-first.Commands
		timedOut.Done(nil)
		timedOut.Done(errors.New("late"))
		synctest.Wait()
		if l := r.thing("lamp"); *l.Shown().Level != 60 || !l.FailedAt.IsZero() {
			t.Errorf("a late answer ended the next command: %+v", l)
		}

		d.end <- errors.New("gone")
		synctest.Wait()
		if r.thing("lamp").FailedAt.IsZero() {
			t.Error("the open command did not fail with its connection")
		}
		wait(1200 * time.Millisecond)
		second := <-d.sessions
		second.Publish(at(45))
		r.do("lamp", level(70))
		<-second.Commands
		open.Done(errors.New("late"))
		first.Publish(at(99))
		synctest.Wait()
		if l := r.thing("lamp"); *l.Shown().Level != 70 || *l.State.Level != 45 || !l.FailedAt.IsZero() {
			t.Errorf("an ended connection still changes things: %+v", l)
		}
	})
}

func TestLockedAndConfirm(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.script("router", plugCaps, watts(9))
		r.script("pc", plugCaps, watts(100))
		r.config.Thing("router").Locked = "always on"
		r.config.Thing("pc").Confirm = "work is lost"
		r.start()
		r.refuses(ErrLocked, "router", off)
		r.refuses(ErrLocked, "router", on)
		r.refuses(ErrConfirm, "pc", off)
		r.do("pc", on)
		r.refuses(ErrInvalid, "pc", level(4))
		r.refuses(ErrUnknown, "nothing", on)
		if err := r.Do(context.Background(), "pc", off, true); err != nil {
			t.Error(err)
		}
		synctest.Wait()
		if *r.thing("pc").State.On || !*r.thing("router").State.On {
			t.Error("the wrong plug is off")
		}
	})
}

func TestCommandWaitsForFirstState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		d := newRaw(lampCaps)
		r.add("lamp", d)
		r.start()
		r.do("lamp", level(30))
		s := <-d.sessions
		wait(4 * time.Second)
		s.Publish(at(10))
		c := <-s.Commands
		s.Publish(at(30))
		c.Done(nil)
		synctest.Wait()
		if l := r.thing("lamp"); *l.State.Level != 30 || !l.Asked.Empty() || !l.FailedAt.IsZero() {
			t.Errorf("%+v", l)
		}
	})
}
