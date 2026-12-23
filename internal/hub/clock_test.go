package hub

import (
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"

	"github.com/saanuregh/hearth/internal/home"
)

// stepper is a clock that can be set while time goes on, as a time service does it. The clock of a bubble cannot, and its
// moments have no monotonic reading, which is what makes the difference here.
type stepper struct {
	began, origin time.Time
	ahead         atomic.Int64 // seconds
}

var processStart = time.Now()

func newStepper() *stepper {
	return &stepper{began: time.Now(), origin: processStart.Add(-time.Duration(processStart.Nanosecond()))}
}

func (s *stepper) now() time.Time {
	t := s.origin.Add(time.Since(s.began))
	// The first word of a time with a monotonic reading holds the seconds of the wall clock above 30 bits of nanoseconds.
	*(*uint64)(unsafe.Pointer(&t)) += uint64(s.began.Unix()-s.origin.Unix()+s.ahead.Load()) << 30
	return t
}

func (s *stepper) step(d time.Duration) { s.ahead.Add(int64(d / time.Second)) }

func TestStepperStepsOnlyTheWallClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newStepper()
		before := c.now()
		c.step(72 * time.Hour)
		time.Sleep(30 * time.Second)
		if after := c.now(); after.Sub(before) != 30*time.Second || !after.Equal(time.Now().Add(72*time.Hour)) {
			t.Errorf("from %v to %v", before, after)
		}
	})
}

// stepping is a rig with one plug, a graph of it, a history on the disk, and a clock that can be set.
func stepping(t *testing.T) (*rig, *stepper, func(time.Duration)) {
	r, c := newRig(t), newStepper()
	r.clock = c.now
	r.folder = t.TempDir()
	s := r.script("pc", plugCaps, watts(1000))
	r.config.Graphs = []home.Source{{Thing: "pc", Quantity: home.Power}}
	return r, c, func(d time.Duration) { measure(r, s, 1000, d) }
}

func TestClockSetForwardIsAGap(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, c, run := stepping(t)
		r.start()
		run(time.Hour)
		c.step(40 * 24 * time.Hour)
		run(time.Hour)
		e := r.Snapshot().Energy
		near(t, "today", math.Round(e.Today.Total()*100)/100, 1)
		near(t, "the month", math.Round(e.Month.Total()*100)/100, 1)
		if !e.Today.Gap || !e.Month.Gap {
			t.Error("the step is not marked")
		}
		if year := r.chart("pc.energy", home.SpanYear); math.Abs(year.Pieces[0].Gain-1) > 0.01 || math.Abs(year.Pieces[1].Gain-1) > 0.01 {
			t.Errorf("January has %v and February %v", year.Pieces[0].Gain, year.Pieces[1].Gain)
		}
	})
}

func TestClockSetBackGoesOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, c, run := stepping(t)
		const ahead = 40 * 24 * time.Hour
		r.start()
		run(time.Hour)
		c.step(ahead)
		run(time.Hour)
		c.step(-ahead)
		run(time.Hour)
		e := r.Snapshot().Energy
		// The hour with the wrong clock was used too. It is found again as a rise of the count.
		if got := e.Today.Total(); math.Abs(got-3) > 0.05 || !e.Today.Gap {
			t.Errorf("today is %v kWh, with a gap: %v", got, e.Today.Gap)
		}
		if h := r.History(); !h.Until.Equal(time.Now().Truncate(time.Minute)) || h.Lines[0][len(h.Lines[0])-1] == nil {
			t.Errorf("the graph ends at %v, not %v", h.Until, time.Now())
		}
		r.end()
		r.start()
		if got := r.Snapshot().Energy.Today.Total(); math.Abs(got-3) > 0.05 {
			t.Errorf("after a start today is %v kWh", got)
		}
	})
}

// A computer without a clock of its own learns the time a little after its start. What it saw until then moves along.
func TestClockIsSetSoonAfterTheStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, c, run := stepping(t)
		c.step(-40 * 24 * time.Hour)
		r.start()
		run(2 * time.Minute)
		c.step(40 * 24 * time.Hour)
		run(time.Hour)
		day := r.chart("pc.power", home.SpanDay)
		if day.Whole.Gap || math.Abs(day.Whole.Known-3720) > 30 || !day.Began.Equal(day.From) {
			t.Errorf("it knows %v seconds since %v", day.Whole.Known, day.Began)
		}
		if years, err := os.ReadDir(filepath.Join(r.folder, "history-1")); err != nil || len(years) != 2 { // and the lock
			t.Errorf("the files are of %v, %v", years, err)
		}
	})
}

func TestShortStepsKeepTheGraph(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, c, run := stepping(t)
		r.start()
		run(time.Hour)
		early := r.History()
		c.step(3 * time.Hour)
		run(10 * time.Minute)
		c.step(-3 * time.Hour)
		run(time.Hour)
		h := r.History()
		if !h.Since.Equal(early.Since) || !h.Until.Equal(time.Now().Truncate(time.Minute)) || len(h.Lines[0]) != 130 {
			t.Errorf("%d points from %v to %v", len(h.Lines[0]), h.Since, h.Until)
		}
		if len(early.Lines[0]) != 60 || early.Lines[0][59] == nil {
			t.Error("a history that was handed out has changed")
		}
	})
}

// A correction by a second is no gap, and the energy goes on.
func TestClockIsCorrectedByASecond(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, c, run := stepping(t)
		r.start()
		run(time.Hour)
		c.step(-time.Second)
		run(time.Hour)
		if e := r.Snapshot().Energy; e.Today.Gap || e.Today.Total() < 1.99 {
			t.Errorf("after a second: %+v", e.Today)
		}
		if day := r.chart("pc.power", home.SpanDay); day.Whole.Gap {
			t.Error("the chart has a gap")
		}
	})
}
