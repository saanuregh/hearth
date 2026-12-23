package hub

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

// measure reports a power every 30 seconds for a time.
func measure(r *rig, s interface{ Report(home.State) }, w float64, d time.Duration) {
	for range int(d / (30 * time.Second)) {
		s.Report(watts(w))
		wait(30 * time.Second)
	}
	s.Report(watts(w))
	synctest.Wait()
}

func near(t *testing.T, what string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-6 {
		t.Errorf("%s is %v kWh, want %v", what, got, want)
	}
}

func TestEnergyFromTheFirstMoment(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		s := r.script("pc", plugCaps, watts(1000))
		setUp(s, func() { s.Mute = true })
		r.folder = t.TempDir()
		began := time.Now()
		r.start()
		if e := r.Snapshot().Energy; e.Today.Plugs != nil || e.Month.Plugs != nil {
			t.Errorf("a new home starts with %+v", e)
		}
		setUp(s, func() { s.Mute = false })
		measure(r, s, 1000, time.Hour)
		e := r.Snapshot().Energy
		near(t, "today", e.Today.Total(), 1)
		near(t, "the month", e.Month.Plugs["pc"], 1)
		if e.Today.Gap || e.Month.Gap {
			t.Error("a gap is marked")
		}
		r.end()
		r.start()
		e = r.Snapshot().Energy
		if !e.Since.Equal(began) {
			t.Errorf("after a restart it counts since %v", e.Since)
		}
		near(t, "after a restart", e.Today.Total(), 1)
		measure(r, s, 1000, time.Hour)
		near(t, "an hour later", r.Snapshot().Energy.Today.Total(), 2)
	})
}

func TestEnergyGapIsMarked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		s := r.script("pc", plugCaps, watts(1000))
		r.start()
		wait(longestGap)
		s.Report(watts(1000))
		synctest.Wait()
		near(t, "two minutes", r.Snapshot().Energy.Today.Total(), 1.0/30)
		if r.Snapshot().Energy.Today.Gap {
			t.Error("two minutes are a gap")
		}
		wait(longestGap + time.Second)
		s.Report(watts(1000))
		synctest.Wait()
		near(t, "after a gap", r.Snapshot().Energy.Today.Total(), 1.0/30)
		if e := r.Snapshot().Energy; !e.Today.Gap || !e.Month.Gap {
			t.Error("the gap is not marked")
		}
		wait(5 * time.Minute)
		if !r.Snapshot().Energy.Today.Gap {
			t.Error("a plug that is missing now is not marked")
		}
	})
}

func TestEnergyAfterACrash(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		s := r.script("pc", plugCaps, watts(1000))
		r.folder = t.TempDir()
		r.start()
		measure(r, s, 1000, 11*time.Minute)
		copied := t.TempDir() // what a power cut leaves: it was saved after ten minutes
		if err := os.CopyFS(copied, os.DirFS(r.folder)); err != nil {
			t.Fatal(err)
		}
		r.end()
		r.folder = copied
		r.start()
		if got := r.Snapshot().Energy.Today.Total(); got < 9.4/60 || got > 10.0/60 {
			t.Errorf("after the crash today is %v kWh", got)
		}
	})
}

func TestDayAndMonthOfEnergyAtHome(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		berlin, err := time.LoadLocation("Europe/Berlin")
		if err != nil {
			t.Fatal(err)
		}
		r.config.House.Zone = berlin
		r.folder = t.TempDir()
		s := r.script("pc", plugCaps, watts(1000))
		time.Sleep(time.Until(time.Date(2000, 1, 30, 22, 0, 0, 0, berlin)))
		r.start()
		measure(r, s, 1000, 26*time.Hour-time.Minute)
		e := r.Snapshot().Energy
		if math.Abs(e.Today.Total()-24) > 0.03 || math.Abs(e.Month.Total()-26) > 0.03 {
			t.Errorf("before midnight today is %v and January %v", e.Today.Total(), e.Month.Total())
		}
		measure(r, s, 1000, time.Hour+time.Minute)
		if e := r.Snapshot().Energy; math.Abs(e.Today.Total()-1) > 0.01 || math.Abs(e.Month.Total()-1) > 0.01 || e.Today.Gap {
			t.Errorf("in February today is %v and the month %v", e.Today.Total(), e.Month.Total())
		}

		// The day also ends while the hub is off.
		r.end()
		time.Sleep(24 * time.Hour)
		r.start()
		measure(r, s, 1000, time.Hour)
		if e := r.Snapshot().Energy; math.Abs(e.Today.Total()-1) > 0.01 || math.Abs(e.Month.Total()-2) > 0.01 || !e.Month.Gap {
			t.Errorf("a day later today is %v and the month %v, with a gap: %v", e.Today.Total(), e.Month.Total(), e.Month.Gap)
		}
	})
}

// chart asks for one span up to now.
func (r *rig) chart(name string, span home.Span) home.Chart {
	r.t.Helper()
	c, err := r.Chart(name, span, r.Hub.clock())
	if err != nil {
		r.t.Fatal(err)
	}
	return c
}

func TestEverythingReportedIsRecorded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.folder = t.TempDir()
		lamp := r.script("lamp", lampCaps, at(45))
		r.script("secret", lampCaps, at(45))
		r.config.Things[1].Private = true
		r.script("air", airCaps, home.State{
			Settings: home.Settings{On: new(true), Mode: new(home.Mode("quiet"))}, Fault: "filter\ndoor", Readings: map[home.Quantity]float64{home.PM25: 5.4},
		})
		r.script("sky", home.Caps{Class: home.Other, Forecast: true}, home.State{Forecast: &home.Forecast{Temperature: 21.26}})

		r.start()
		wait(time.Hour)
		setUp(lamp, func() { lamp.Reply = func(home.Change) error { return errors.New("no") } }) // what is only asked for is not recorded
		_ = r.Do(context.Background(), "lamp", level(80), false)
		wait(time.Hour)
		r.end()
		text, err := os.ReadFile(filepath.Join(r.folder, "history-1", "2000", "2000-01-01.log"))
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"lamp.on 1", "lamp.level 45", "air.mode quiet", "air.fault filter_door", "air.pm25 5", "sky.temperature 21.3", "lamp.fault none"} {
			if n := strings.Count(string(text), " "+want+"\n"); n != 1 {
				t.Errorf("%q is there %d times", want, n)
			}
		}
		if strings.Contains(string(text), "secret") || strings.Contains(string(text), "lamp.level 80") {
			t.Error("it recorded what it must not")
		}
	})
}

// The energy of a plug that the history leaves out would be lost each night, so it is not counted at all.
func TestPrivatePlug(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		s := r.script("pc", plugCaps, watts(1000))
		r.config.Things[0].Private = true
		r.start()
		measure(r, s, 1000, time.Hour)
		if e := r.Snapshot().Energy; e.Today.Plugs != nil || e.Month.Gap {
			t.Errorf("the energy is %+v", e)
		}
	})
}

func TestPlugWithANewID(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.folder = t.TempDir()
		s := r.script("old", plugCaps, watts(1000))
		r.start()
		measure(r, s, 1000, time.Hour)
		r.end()
		r.config.Things[0].ID, r.config.Things[0].Was = "new", []string{"old"}
		r.start()
		measure(r, s, 1000, time.Hour)
		if plugs := r.Snapshot().Energy.Today.Plugs; len(plugs) != 1 || math.Abs(plugs["new"]-2) > 0.01 {
			t.Errorf("today is %v", plugs)
		}
		if c := r.chart("power", home.SpanDay); len(c.Parts) != 1 || math.Abs(c.Parts["new"].Gain-2) > 0.01 {
			t.Errorf("the total has the parts %v", c.Parts)
		}
	})
}

func TestGraphsAfterAStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.folder = t.TempDir()
		s := r.script("pc", plugCaps, watts(400))
		r.config.Graphs = []home.Source{{Thing: "pc", Quantity: home.Power}, {Quantity: home.Power}}
		r.start()
		measure(r, s, 400, time.Hour)
		r.end()
		r.start()
		h := r.History()
		if n := len(h.Lines[0]); n < 59 || n > 61 || *h.Lines[0][n-1] != 400 || *h.Lines[1][0] != 400 {
			t.Errorf("after a start the graph has %d points until %v", n, h.Until)
		}
		measure(r, s, 500, 10*time.Minute)
		if h := r.History(); *h.Lines[0][len(h.Lines[0])-1] != 500 || len(h.Lines[0]) < 69 || h.Until.Sub(h.Since) != time.Duration(len(h.Lines[0])-1)*time.Minute {
			t.Errorf("%d points from %v to %v", len(h.Lines[0]), h.Since, h.Until)
		}
	})
}

func TestUnsavedIsShown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.folder = t.TempDir()
		r.script("lamp", lampCaps, at(45))
		r.start()
		blocked := filepath.Join(r.folder, "history-1", "2000")
		if err := os.WriteFile(blocked, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		wait(7 * time.Minute)
		if !r.Snapshot().Unsaved {
			t.Error("nobody hears that the history is not saved")
		}
		if err := os.Remove(blocked); err != nil {
			t.Fatal(err)
		}
		wait(7 * time.Minute)
		if r.Snapshot().Unsaved {
			t.Error("it still says so")
		}
	})
}
