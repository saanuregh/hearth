package hub

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

var errGone = errors.New("gone")

func TestSilentAfterTenSeconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		var log bytes.Buffer
		r.log = slog.New(slog.NewTextHandler(&log, nil))
		s := r.script("lamp", lampCaps, at(45))
		r.start()
		expect := func(want home.Condition, since time.Time) {
			t.Helper()
			if l := r.thing("lamp"); l.Condition != want || !l.Since.Equal(since) || !l.Known {
				t.Errorf("condition %v since %v, want %v since %v", l.Condition, l.Since, want, since)
			}
		}
		expect(home.Ready, time.Now())

		// A short drop does not say silent, and the lamp keeps its last state.
		s.Drop(errGone)
		synctest.Wait()
		expect(home.Connecting, time.Now())
		r.wantLevels([]int{45}, "lamp")
		wait(1100 * time.Millisecond)
		if r.thing("lamp").Condition != home.Ready {
			t.Error("it did not connect again after a second")
		}

		wait(time.Minute)
		setUp(s, func() { s.Mute = true })
		s.Drop(errGone)
		synctest.Wait()
		dropped := time.Now()
		wait(silentAfter - time.Millisecond)
		expect(home.Connecting, dropped)
		r.do("lamp", level(4))
		wait(time.Millisecond)
		expect(home.Silent, time.Now())
		r.refuses(ErrSilent, "lamp", level(4))
		wait(time.Hour)
		if lines := strings.Count(log.String(), "\n"); lines != 5 {
			t.Errorf("%d lines for five changes of condition:\n%s", lines, log.String())
		}
	})
}

func TestRetriesSlowDown(t *testing.T) {
	for _, c := range []struct {
		online       bool
		least, most  int
		reconnection time.Duration
	}{{false, 38, 42, lastRetry}, {true, 13, 16, lastOnline}} {
		synctest.Test(t, func(t *testing.T) {
			r := newRig(t)
			d := newRaw(lampCaps)
			r.add("lamp", d).Kind.Online = c.online
			runs := 0
			stop := make(chan struct{})
			defer close(stop)
			go func() {
				for {
					select {
					case <-d.sessions:
						runs++
						d.end <- errGone
					case <-stop:
						return
					}
				}
			}()
			r.start()
			wait(10 * time.Minute)
			if runs < c.least || runs > c.most {
				t.Errorf("online %v: %d connections in ten minutes", c.online, runs)
			}
		})
	}
}

func TestWrongKeyIsRetriedSlowly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		d := newRaw(lampCaps)
		c := r.add("lamp", d)
		c.Kind.Secret, c.Key = true, "secret-key"
		r.start()
		<-d.sessions
		d.end <- fmt.Errorf("handshake: %w", home.ErrWrongKey)
		synctest.Wait()
		if l := r.thing("lamp"); l.Problem != home.WrongKey || l.Condition != home.Silent {
			t.Errorf("%+v", l)
		}
		wait(wrongKeyRetry - time.Millisecond)
		if len(d.sessions) != 0 {
			t.Error("it was asked again too soon")
		}
		wait(wrongKeyRetry / 10)
		s := <-d.sessions
		if r.thing("lamp").Problem != home.WrongKey {
			t.Error("the problem was forgotten before the key worked")
		}
		s.Publish(at(45))
		synctest.Wait()
		if l := r.thing("lamp"); l.Problem != home.NoProblem || l.Condition != home.Ready {
			t.Errorf("%+v", l)
		}

		// The key is wrong again, and then the lamp loses its power.
		d.end <- fmt.Errorf("handshake: %w", home.ErrWrongKey)
		synctest.Wait()
		if l := r.thing("lamp"); l.Problem != home.WrongKey {
			t.Errorf("%+v", l)
		}
		wait(wrongKeyRetry + wrongKeyRetry/10)
		<-d.sessions
		d.end <- errGone
		synctest.Wait()
		if l := r.thing("lamp"); l.Problem != home.NoProblem || l.Condition != home.Silent {
			t.Errorf("without power: %+v", l)
		}
	})
}

// A lamp that is starting hangs up like one that has another key.
func TestHangUpIsAWrongKeyOnlyBeforeTheFirstAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		d := newRaw(lampCaps)
		c := r.add("lamp", d)
		c.Kind.Secret, c.Key = true, "secret-key"
		hangUp := fmt.Errorf("connect: %w", &home.UnprovenKey{Err: errGone})
		r.start()
		<-d.sessions
		d.end <- hangUp
		synctest.Wait()
		if l := r.thing("lamp"); l.Problem != home.WrongKey || l.Condition != home.Silent {
			t.Errorf("never reached: %+v", l)
		}
		wait(wrongKeyRetry + wrongKeyRetry/10)
		s := <-d.sessions
		s.Publish(at(45))
		wait(time.Minute)
		d.end <- errGone
		for range 2 {
			wait(firstRetry * 22 / 10)
			<-d.sessions
			d.end <- hangUp
			synctest.Wait()
			if l := r.thing("lamp"); l.Problem != home.NoProblem || l.Condition != home.Connecting {
				t.Errorf("reached before: %+v", l)
			}
		}
		wait(silentAfter)
		if l := r.thing("lamp"); l.Problem != home.NoProblem || l.Condition != home.Silent {
			t.Errorf("after a while: %+v", l)
		}
	})
}

func TestMissingKeyIsNotTried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		s := r.script("lamp", lampCaps, at(45))
		r.config.Thing("lamp").Kind.Secret = true
		r.start()
		wait(time.Hour)
		if l := r.thing("lamp"); l.Problem != home.NoKey || l.Condition != home.Silent || l.Known || s.Runs() != 0 {
			t.Errorf("%+v after %d runs", l, s.Runs())
		}
		r.refuses(ErrSilent, "lamp", on)
	})
}

func TestSignInRestartsItsThings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		caps := home.Caps{Class: home.Other, Tasks: true}
		tasks, agenda := r.script("tasks", caps, home.State{}), r.script("agenda", caps, home.State{})
		lamp := r.script("lamp", lampCaps, at(45))
		r.config.Thing("tasks").Kind.Account = "cloud"
		r.config.Thing("agenda").Kind.Account = "cloud"
		r.start()
		r.SetAccount(home.Account{ID: "cloud", Title: "Cloud", SignedIn: true, Ever: true})
		synctest.Wait()
		if a := r.Snapshot().Accounts; len(a) != 1 || !a[0].SignedIn {
			t.Errorf("accounts are %+v", a)
		}
		tasks.Drop(fmt.Errorf("refresh: %w", home.ErrSignIn))
		runs := [2]int{tasks.Runs(), agenda.Runs()}
		wait(time.Hour)
		if a := r.Snapshot().Accounts[0]; a.SignedIn || !a.Ever || a.Title != "Cloud" {
			t.Errorf("the account is %+v", a)
		}
		if now := [2]int{tasks.Runs(), agenda.Runs()}; now != runs {
			t.Errorf("signed out, but the runs went from %v to %v", runs, now)
		}
		if r.thing("agenda").Condition != home.Silent {
			t.Error("a thing without its account still looks connected")
		}
		r.SetAccount(home.Account{ID: "cloud", Title: "Cloud", SignedIn: true, Ever: true})
		synctest.Wait()
		for _, id := range []string{"tasks", "agenda"} {
			if r.thing(id).Condition != home.Ready {
				t.Errorf("%s did not start at once", id)
			}
		}
		if lamp.Runs() != 1 {
			t.Error("the lamp was restarted too")
		}
	})
}

func TestRetryAtIsHonoured(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		s := r.script("music", home.Caps{Class: home.Other, Media: true}, home.State{})
		r.start()
		s.Drop(fmt.Errorf("poll: %w", &home.RetryAt{At: time.Now().Add(5 * time.Minute), Err: errGone}))
		wait(5*time.Minute - time.Millisecond)
		if s.Runs() != 1 {
			t.Errorf("%d connections before the time", s.Runs())
		}
		wait(time.Millisecond)
		if s.Runs() != 2 {
			t.Errorf("%d connections at the time", s.Runs())
		}
	})
}
