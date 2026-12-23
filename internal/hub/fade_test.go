package hub

import (
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

func fadeOut(minutes int) home.Change { return home.Change{FadeOut: &minutes} }

func TestFadeGoesToOffAndBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, a, _ := pair(t, 80, 40)
		r.start()
		start := time.Now()
		r.set("both", fadeOut(15))
		if f := r.Snapshot().Fades["both"]; f.Minutes != 15 || !f.Ends.Equal(start.Add(15*time.Minute)) {
			t.Errorf("the fade is %+v", f)
		}
		wait(7*time.Minute + 30*time.Second)
		r.wantLevels([]int{40, 20}, "a", "b")
		wait(7*time.Minute + 29*time.Second)
		r.wantLevels([]int{1, 1}, "a", "b")
		if l := r.thing("a"); !l.Asked.Empty() {
			t.Error("a step shows as asked")
		}
		wait(time.Second)
		r.wantLevels([]int{0, 0}, "a", "b")
		if len(r.Snapshot().Fades) != 0 {
			t.Error("the fade did not end")
		}
		var levels []int
		for _, c := range a.Seen() {
			if c.Level != nil {
				levels = append(levels, *c.Level)
			}
		}
		if len(levels) != 79 || !slices.IsSortedFunc(levels, func(a, b int) int { return b - a }) {
			t.Errorf("the steps are %v", levels)
		}
		wait(time.Hour)
		r.set("both", on)
		r.wantLevels([]int{80, 40}, "a", "b")
		// The level from before returns once.
		r.set("a", level(30))
		r.set("a", off)
		r.set("a", on)
		r.wantLevels([]int{30}, "a")
	})
}

func TestFadeStopsOnlyForItsOwnLamps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _, _ := pair(t, 80, 40)
		r.script("other", lampCaps, at(60))
		r.mood("dusk", map[string]home.Settings{"a": {Level: new(20)}})
		r.start()
		fades := func(want ...string) {
			t.Helper()
			for _, id := range []string{"both", "other", "a"} {
				if _, ok := r.Snapshot().Fades[id]; ok != slices.Contains(want, id) {
					t.Errorf("fades are %v, want %v", r.Snapshot().Fades, want)
				}
			}
		}
		begin := func() {
			r.set("both", fadeOut(15))
			r.set("other", fadeOut(15))
			wait(time.Minute)
			fades("both", "other")
		}

		begin()
		r.set("other", level(50))
		fades("both")
		begin()
		r.set("b", level(33)) // one lamp of the row
		fades("other")
		wait(time.Minute)
		if got := r.levels("b"); got[0] != 33 {
			t.Errorf("the fade went on to %v", got)
		}
		begin()
		r.set("both", fadeOut(0))
		fades("other")
		begin()
		r.set("a", fadeOut(30)) // another row with the same lamp
		fades("a", "other")
		begin()
		r.set("dusk", on)
		fades()
		r.refuses(ErrInvalid, "other", fadeOut(15)) // it is off
		r.do("other", fadeOut(0))
	})
}

func TestFadeStoppedByOffReturnsToItsLevel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _, _ := pair(t, 80, 40)
		r.start()
		r.set("both", fadeOut(15))
		wait(10 * time.Minute)
		r.set("both", off)
		r.set("both", on)
		r.wantLevels([]int{80, 40}, "a", "b")

		// Stopped without off, the lamps stay where they are, and that is their level from then on.
		r.set("both", fadeOut(15))
		wait(7*time.Minute + 30*time.Second)
		r.set("both", fadeOut(0))
		r.set("both", off)
		r.set("both", on)
		r.wantLevels([]int{40, 20}, "a", "b")
	})
}

func TestFadeLeavesAloneWhatWentOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, a, b := pair(t, 80, 40)
		r.start()
		r.set("both", fadeOut(15))
		wait(time.Minute)
		a.Report(at(0)) // at the wall
		wait(time.Minute)
		if got := r.levels("a", "b"); got[0] != 0 || got[1] >= 40 {
			t.Errorf("levels are %v", got)
		}
		b.Report(at(0))
		synctest.Wait()
		if len(r.Snapshot().Fades) != 0 {
			t.Error("a fade without a lit lamp goes on")
		}
	})
}

func TestFadeStepFailureIsQuiet(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		s := r.script("lamp", lampCaps, at(50))
		r.start()
		var broken atomic.Bool
		setUp(s, func() {
			s.Reply = func(home.Change) error {
				if broken.Load() {
					return errGone
				}
				return nil
			}
		})
		quiet := func() {
			t.Helper()
			if l := r.thing("lamp"); !l.Asked.Empty() || !l.FailedAt.IsZero() {
				t.Errorf("a step shows: %+v", l)
			}
		}
		r.set("lamp", fadeOut(15))
		wait(3 * time.Minute)
		r.wantLevels([]int{40}, "lamp")
		broken.Store(true)
		for range 12 {
			wait(5 * time.Second)
			quiet()
		}
		r.wantLevels([]int{40}, "lamp")
		broken.Store(false)
		wait(longestStep) // the next step repeats it
		if got := r.levels("lamp"); got[0] > 37 {
			t.Errorf("the lamp stays at %v", got)
		}
		wait(10 * time.Minute)
		broken.Store(true)
		wait(5 * time.Minute)
		quiet()
		if len(r.Snapshot().Fades) != 1 || r.levels("lamp")[0] == 0 {
			t.Error("the fade ended although the lamp is on")
		}
		broken.Store(false)
		wait(longestStep)
		r.wantLevels([]int{0}, "lamp")
		if len(r.Snapshot().Fades) != 0 {
			t.Error("the fade did not end")
		}
	})
}

func TestFadeIsDroppedWhenItsLampStaysAway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, a, b := pair(t, 80, 40)
		r.start()
		r.set("both", fadeOut(30))
		wait(10 * time.Minute)
		b.Report(at(0)) // off, but it still answers
		setUp(a, func() { a.Mute = true })
		a.Drop(errGone)
		wait(20*time.Minute + longestAway - time.Second)
		if len(r.Snapshot().Fades) != 1 {
			t.Error("the fade was dropped too soon")
		}
		wait(longestStep + time.Second)
		if len(r.Snapshot().Fades) != 0 {
			t.Error("the fade waits for a lamp that is away")
		}
		wait(20 * time.Hour)
		seen := len(a.Seen())
		setUp(a, func() { a.Mute, a.Start = false, at(80) })
		a.Drop(errGone)
		wait(time.Minute)
		r.wantLevels([]int{80, 0}, "a", "b")
		if got := a.Seen()[seen:]; len(got) != 0 {
			t.Errorf("the lamp was sent %+v", got)
		}
	})
}

func TestFadeEndsForALampThatComesBackSoon(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, a, _ := pair(t, 80, 40)
		r.start()
		r.set("a", fadeOut(30))
		wait(10 * time.Minute)
		setUp(a, func() { a.Mute = true })
		a.Drop(errGone)
		wait(20*time.Minute + longestAway - time.Minute)
		setUp(a, func() { a.Mute, a.Start = false, at(80) })
		a.Drop(errGone)
		wait(30 * time.Second)
		r.wantLevels([]int{0}, "a")
	})
}
