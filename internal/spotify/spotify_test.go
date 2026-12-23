package spotify

import (
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/saanuregh/hearth/internal/fake"
	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/home/drivertest"
	"github.com/saanuregh/hearth/internal/login/logintest"
)

func options(t testing.TB, services *fake.Services) home.Options {
	return home.Options{
		Decode: func(any) error { return nil }, Log: slog.New(slog.DiscardHandler),
		HTTP: logintest.SignIn(t, SignIn, services, services.Approve),
	}
}

func TestDriver(t *testing.T) {
	playing := func(is bool) func(home.State) bool {
		return func(s home.State) bool { return s.Media.Playing == is && s.Media.Title != "" }
	}
	title := func(want string) func(home.State) bool {
		return func(s home.State) bool { return s.Media.Title == want }
	}
	drivertest.Run(t, drivertest.Case{
		Kind: Player, Refused: home.ErrSignIn, Bubble: true, Patience: time.Minute,
		Start: func(t testing.TB) drivertest.Fake {
			services := fake.New(time.Now)
			services.SetLag(700 * time.Millisecond)
			o := options(t, services)
			wrong := o
			wrong.HTTP = logintest.New(t, SignIn, services).Client(SignIn.ID)
			before := len(services.Requests())
			return drivertest.Fake{
				Options: o, Wrong: wrong, Contacted: func() bool { return len(services.Requests()) > before },
				Silence: func() { services.Silence(fake.Spotify, true) },
			}
		},
		Changes: []drivertest.Step{
			{Change: home.Change{Play: new(false)}, Shows: playing(false)},
			{Change: home.Change{Play: new(false)}, Shows: playing(false)}, // as when two people press
			{Change: home.Change{Play: new(true)}, Shows: playing(true)},
			{Change: home.Change{Skip: new(home.Next)}, Shows: title("Slow Morning")},
			{Change: home.Change{Skip: new(home.Previous)}, Shows: title("Night Drive")},
			{Change: home.Change{Seek: new(120)}, Shows: func(s home.State) bool { return s.Media.Position >= 119 && s.Media.Position < 125 }},
			{Change: home.Change{Volume: new(0)}, Shows: func(s home.State) bool { return *s.Media.Volume == 0 }},
			{Change: home.Change{Device: new("device-pc")}, Shows: func(s home.State) bool { return s.Media.Devices[0].Active && *s.Media.Volume == 65 }},
		},
	})
}

// player is a running driver.
type player struct {
	*testing.T
	services *fake.Services
	states   chan home.State
	commands chan home.Command
	ended    chan error
}

func run(t *testing.T, services *fake.Services) *player {
	t.Helper()
	d, err := Player.New(options(t, services))
	if err != nil {
		t.Fatal(err)
	}
	p := &player{t, services, make(chan home.State, 1000), make(chan home.Command), make(chan error, 1)}
	go func() {
		p.ended <- d.Run(t.Context(), home.Session{Publish: func(s home.State) { p.states <- s }, Commands: p.commands})
	}()
	return p
}

// last waits until nothing moves and gives the newest state.
func (p *player) last() *home.Media {
	p.Helper()
	synctest.Wait()
	var m *home.Media
	for len(p.states) > 0 {
		m = (<-p.states).Media
	}
	if m == nil {
		p.Fatal("no new state")
	}
	return m
}

func (p *player) ask(c home.Change) error {
	done := make(chan error, 1)
	p.commands <- home.Command{Change: c, Done: func(err error) { done <- err }}
	return <-done
}

func TestWhatPlays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		services := fake.New(time.Now)
		p := run(t, services)
		m := p.last()
		if !m.Playing || m.Title != "Night Drive" || m.Artist != "Sample Artist" || m.Album != "Sample Album" || m.Length != 242 || m.Position != 72 || !m.At.Equal(time.Now()) || m.Fixed {
			t.Errorf("%+v", m)
		}
		if *m.Volume != 40 || !slices.Equal(m.Devices, []home.MediaDevice{{ID: "device-pc", Name: "PC"}, {ID: "device-speaker", Name: "Speaker", Active: true}}) {
			t.Errorf("%+v", m)
		}
		if !strings.HasSuffix(m.Art, "-300") {
			t.Errorf("the art is %s", m.Art)
		}

		services.SetMusic(true, 0, fake.Track{Title: "Episode 12", Show: "Sample Show", Length: time.Hour})
		time.Sleep(5 * time.Second)
		if m := p.last(); m.Title != "Episode 12" || m.Artist != "" || m.Album != "Sample Show" || m.Art == "" || m.Length != 3600 {
			t.Errorf("a podcast: %+v", m)
		}
		services.SetMusic(true, 0)
		time.Sleep(5 * time.Second)
		if m := p.last(); m.Title != "" || m.Playing || m.Volume == nil {
			t.Errorf("a device without a track: %+v", m)
		}
	})
}

func TestNothingPlaying(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		services := fake.New(time.Now)
		speaker, pc := fake.Device{ID: "speaker", Name: "Speaker"}, fake.Device{ID: "pc", Name: "PC"}
		services.SetDevices(speaker, pc)
		p := run(t, services)
		if m := p.last(); m.Title != "" || m.Playing || m.Volume != nil || len(m.Devices) != 2 || m.Devices[0].Active || m.Devices[1].Active {
			t.Errorf("%+v", m)
		}
		if err := p.ask(home.Change{Play: new(true)}); err == nil || err.Error() != "start Spotify on a device" {
			t.Errorf("play without a known device gives %v", err)
		}
		if err := p.ask(home.Change{Play: new(false)}); !errors.Is(err, errNoDevice) {
			t.Errorf("pause without a device gives %v", err)
		}

		services.SetDevices(speaker, fake.Device{ID: "tv", Name: "TV", Restricted: true})
		if err := p.ask(home.Change{Play: new(true)}); err != nil {
			t.Error(err)
		}
		if m := p.last(); !m.Playing || len(m.Devices) != 1 || m.Devices[0] != (home.MediaDevice{ID: "speaker", Name: "Speaker", Active: true}) {
			t.Errorf("on the only device: %+v", m)
		}

		services.SetDevices(pc, speaker) // the speaker fell asleep, and it is not the only one now
		time.Sleep(6 * time.Second)
		if m := p.last(); m.Title != "" {
			t.Errorf("%+v", m)
		}
		if err := p.ask(home.Change{Play: new(true)}); err != nil {
			t.Error(err)
		}
		if m := p.last(); !m.Playing || !m.Devices[1].Active {
			t.Errorf("on the last device: %+v", m)
		}
	})
}

func TestDeviceWithoutVolume(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		services := fake.New(time.Now)
		services.SetDevices(fake.Device{ID: "phone", Name: "Phone", Active: true, NoVolume: true, Volume: 100})
		p := run(t, services)
		if m := p.last(); m.Volume != nil || m.Fixed || !m.Playing {
			t.Errorf("%+v", m)
		}
		if err := p.ask(home.Change{Volume: new(20)}); err == nil || !strings.Contains(err.Error(), "Cannot control device volume") {
			t.Errorf("setting it gives %v", err)
		}
		services.SetDevices(fake.Device{Name: "Car", Active: true, Restricted: true}) // it has no id either
		time.Sleep(5 * time.Second)
		if m := p.last(); !m.Fixed || len(m.Devices) != 0 || m.Title == "" {
			t.Errorf("a restricted device: %+v", m)
		}
	})
}

func TestRetryAfterIsHonoured(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		services := fake.New(time.Now)
		p := run(t, services)
		p.last()
		services.RateLimit(fake.Spotify, 8*time.Second) // 3 seconds are left at the next poll
		time.Sleep(9 * time.Second)
		if m := p.last(); !m.Playing || len(p.ended) != 0 {
			t.Errorf("a short pause ended the connection: %+v", m)
		}
		services.ExceedQuota(fake.Spotify, time.Hour)
		until := time.Now().Add(time.Hour)
		later, ok := errors.AsType[*home.RetryAt](<-p.ended)
		if !ok || !later.At.Equal(until) {
			t.Errorf("%+v, not %v", later, until)
		}
	})
}

func TestHowOftenItAsks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		services := fake.New(time.Now)
		p := run(t, services)
		p.last()
		count := func(d time.Duration) (n, devices int) {
			time.Sleep(time.Second) // away from the moment of a poll
			before := len(services.Requests())
			time.Sleep(d)
			for _, r := range services.Requests()[before:] {
				if strings.HasSuffix(r, "/devices") {
					devices++
				} else {
					n++
				}
			}
			return n, devices
		}
		if n, devices := count(time.Minute); n != 12 || devices != 2 {
			t.Errorf("while playing: %d and %d", n, devices)
		}
		if err := p.ask(home.Change{Play: new(false)}); err != nil {
			t.Fatal(err)
		}
		if n, _ := count(time.Minute); n != 2 {
			t.Errorf("while paused: %d", n)
		}
		if err := p.ask(home.Change{Play: new(true)}); err != nil {
			t.Fatal(err)
		}
		plays := slices.DeleteFunc(services.Requests(), func(r string) bool { return !strings.HasSuffix(r, "/player/play") })
		if len(plays) != 1 {
			t.Errorf("play was sent %d times", len(plays))
		}
	})
}

func TestCommandThatIsNeverShown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		services := fake.New(time.Now)
		services.SetLag(time.Hour)
		p := run(t, services)
		p.last()
		asked := time.Now()
		if err := p.ask(home.Change{Skip: new(home.Next)}); err == nil || time.Since(asked) > 5*time.Second {
			t.Errorf("%v after %v", err, time.Since(asked))
		}
		if m := p.last(); m.Title != "Night Drive" {
			t.Errorf("%+v", m)
		}
	})
}

// Only the token address knows that a sign-in ended. The hub would not try again after home.ErrSignIn.
func TestRefusedTokenIsNotSignedOut(t *testing.T) {
	d, _ := Player.New(home.Options{Decode: func(any) error { return nil }, HTTP: &http.Client{Transport: fake.New(time.Now)}})
	if err := d.Run(t.Context(), home.Session{}); err == nil || errors.Is(err, home.ErrSignIn) || !strings.Contains(err.Error(), "401") {
		t.Error(err)
	}
}

func TestArt(t *testing.T) {
	of := func(widths ...int) (all []picture) {
		for _, w := range widths {
			p := picture{URL: "unknown"}
			if w > 0 {
				p = picture{URL: strings.Repeat("x", w/10), Width: &w}
			}
			all = append(all, p)
		}
		return all
	}
	for want, all := range map[int][]picture{30: of(640, 300, 64), 64: of(64, 640), 20: of(64, 200, 100), 0: nil, 7: of(0)} {
		if got := len(art(all)); got != want {
			t.Errorf("%d, not %d", got, want)
		}
	}
}
