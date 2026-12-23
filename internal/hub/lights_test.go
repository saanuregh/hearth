package hub

import (
	"testing"
	"testing/synctest"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/home/drivertest"
	"github.com/saanuregh/hearth/internal/look"
)

func pair(t *testing.T, a, b int) (*rig, *drivertest.Script, *drivertest.Script) {
	r := newRig(t)
	first, second := r.script("a", lampCaps, at(a)), r.script("b", lampCaps, at(b))
	r.group("both", "a", "b")
	return r, first, second
}

func (r *rig) set(id string, c home.Change) {
	r.t.Helper()
	r.do(id, c)
	synctest.Wait()
}

func TestGroupKeepsBalanceThroughOnePercent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _, _ := pair(t, 80, 40)
		r.start()
		for _, c := range []struct{ level, a, b int }{{50, 50, 25}, {1, 1, 1}, {100, 100, 50}, {3, 3, 2}, {60, 60, 30}} {
			r.set("both", level(c.level))
			r.wantLevels([]int{c.a, c.b}, "a", "b")
		}
		r.set("both", level(1))
		r.set("both", off)
		r.wantLevels([]int{0, 0}, "a", "b")
		r.set("both", level(40)) // all are off: all go on, in balance
		r.wantLevels([]int{40, 20}, "a", "b")

		r.set("b", level(40)) // a single lamp makes a new balance
		r.set("both", level(1))
		r.set("both", level(90))
		r.wantLevels([]int{90, 90}, "a", "b")

		r.mood("dusk", nil)
		r.config.Moods[0].Sets = map[string]home.Settings{"a": {Level: new(20)}, "b": {Level: new(80)}}
		r.set("dusk", on) // and so does a mood
		r.set("both", level(40))
		r.wantLevels([]int{10, 40}, "a", "b")
	})
}

func TestGroupSwitching(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, a, b := pair(t, 80, 0)
		r.start()
		r.set("both", level(30)) // a lamp that is off is left alone
		r.wantLevels([]int{30, 0}, "a", "b")
		if len(b.Seen()) != 0 {
			t.Errorf("the lamp that is off saw %+v", b.Seen())
		}
		r.set("both", off)
		r.set("both", on)
		r.wantLevels([]int{30, 1}, "a", "b") // each its own last level
		if seen := a.Seen(); seen[len(seen)-1].Level != nil {
			t.Error("switching on names a level")
		}
	})
}

func TestGroupWithSilentMember(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, a, b := pair(t, 80, 40)
		r.start()
		setUp(b, func() { b.Mute = true })
		b.Drop(errGone)
		wait(silentAfter)
		r.set("both", level(20))
		r.wantLevels([]int{20}, "a")
		r.set("both", off)
		r.wantLevels([]int{0}, "a")
		if !r.thing("b").FailedAt.IsZero() || !r.thing("b").Asked.Empty() {
			t.Error("the silent lamp was asked")
		}
		setUp(a, func() { a.Mute = true })
		a.Drop(errGone)
		wait(silentAfter)
		r.refuses(ErrSilent, "both", on)
		r.refuses(ErrSilent, "off", on)
	})
}

func TestGroupTakesWhatAnyMemberCan(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		r.script("strip", stripCaps, at(50))
		lamp := r.script("lamp", lampCaps, at(50))
		r.group("both", "lamp", "strip")
		r.start()
		red := home.Color{RGB: look.RGB{R: 255}}
		r.set("both", home.Change{Settings: home.Settings{Color: &red}})
		if *r.thing("strip").State.Color != red || len(lamp.Seen()) != 0 {
			t.Errorf("the lamp without colours saw %+v", lamp.Seen())
		}
		r.refuses(ErrInvalid, "both", home.Change{Settings: home.Settings{Mode: new(home.Mode("quiet"))}})
	})
}

func moods(t *testing.T) (*rig, map[string]*drivertest.Script) {
	r := newRig(t)
	scripts := map[string]*drivertest.Script{
		"a":    r.script("a", lampCaps, at(80)),
		"b":    r.script("b", lampCaps, at(40)),
		"air":  r.script("air", airCaps, home.State{Settings: home.Settings{On: new(true), Mode: new(home.Mode("auto"))}}),
		"plug": r.script("plug", plugCaps, watts(5)),
	}
	r.group("both", "a", "b")
	r.mood("work", map[string]home.Settings{"a": {Level: new(90)}, "air": {Mode: new(home.Mode("quiet"))}})
	return r, scripts
}

func TestMoodSetsAnyThing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _ := moods(t)
		r.start()
		r.set("work", on)
		r.wantLevels([]int{90, 0}, "a", "b")
		if m := r.thing("air").State.Mode; *m != "quiet" {
			t.Errorf("the purifier is %q", *m)
		}
		for _, c := range []home.Change{off, level(4), {}, {Settings: home.Settings{On: new(true), Level: new(4)}}, {Play: new(true)}} {
			r.refuses(ErrInvalid, "work", c)
		}
	})
}

func TestUnnamedThingIsLeftAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, scripts := moods(t)
		r.start()
		r.set("work", on)
		if len(scripts["plug"].Seen()) != 0 {
			t.Error("a mood touched a plug it does not name")
		}
		r.set("off", on)
		r.wantLevels([]int{0, 0}, "a", "b")
		if len(scripts["plug"].Seen()) != 0 || len(scripts["air"].Seen()) != 1 {
			t.Error("off touched more than the lights")
		}
	})
}

func TestMoodOfOneRoom(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, _ := moods(t)
		r.config.Things[0].Room, r.config.Things[1].Room = "living", "living"
		bed := r.script("bed", lampCaps, at(30))
		r.config.Things[len(r.config.Things)-1].Room = "bedroom"
		r.config.Moods[0].Room = "living"
		r.group("bedroom", "bed")
		r.start()
		r.set("work", on)
		r.wantLevels([]int{90, 0, 30}, "a", "b", "bed")
		if len(bed.Seen()) != 0 {
			t.Error("a mood for the living room reached the bedroom")
		}
		r.set("bedroom", off)
		r.wantLevels([]int{90, 0}, "a", "bed")
		r.set("off", on)
		r.wantLevels([]int{0, 0, 0}, "a", "b", "bed")
	})
}

func TestMoodSkipsSilentThing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, scripts := moods(t)
		r.start()
		setUp(scripts["a"], func() { scripts["a"].Mute = true })
		scripts["a"].Drop(errGone)
		wait(silentAfter)
		r.set("work", on)
		r.wantLevels([]int{0}, "b")
		if a := r.thing("a"); !a.Asked.Empty() || !a.FailedAt.IsZero() {
			t.Errorf("the silent lamp was asked: %+v", a)
		}
	})
}

// The view leaves a mood unmarked while a thing it counts is not known, so the hub must say so, also after a command.
func TestMoodUnmarkedBeforeFirstAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, scripts := moods(t)
		setUp(scripts["a"], func() { scripts["a"].Mute = true })
		r.start()
		r.set("work", on)
		if a := r.thing("a"); a.Known || a.Condition != home.Connecting || a.State.Level != nil || *a.Asked.Level != 90 {
			t.Errorf("%+v", a)
		}
		wait(answerWithin)
		if a := r.thing("a"); a.Known || a.FailedAt.IsZero() || a.State.Level != nil {
			t.Errorf("%+v", a)
		}
	})
}

func TestWhiteOnColourLamp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig(t)
		strip := r.script("strip", stripCaps, at(50))
		lamp := r.script("lamp", lampCaps, at(50))
		r.start()
		for _, warmth := range []float64{0, 0.123, 0.5, 0.876, 1} {
			white := home.Change{Settings: home.Settings{Color: &home.Color{White: true, Warmth: warmth}}}
			r.set("strip", white)
			r.set("lamp", white)
			seen := strip.Seen()
			if c := seen[len(seen)-1].Color; c.White || c.RGB != look.White(warmth) {
				t.Errorf("the strip saw %+v", c)
			}
			if c := lamp.Seen()[len(lamp.Seen())-1].Color; !c.White || c.Warmth != warmth {
				t.Errorf("the lamp with white saw %+v", c)
			}
			// The strip rounds the colour in its own way.
			rough := look.White(warmth)
			rough.G, rough.B = rough.G&^1, rough.B&^1
			strip.Report(home.State{Settings: home.Settings{On: new(true), Level: new(50), Color: &home.Color{RGB: rough}}})
			synctest.Wait()
			if c := r.thing("strip").State.Color; !c.White || c.Warmth != warmth {
				t.Errorf("white %v came back as %+v", warmth, c)
			}
		}
		// Without a question before it, as after a restart, a white is still found.
		report := func(c look.RGB) *home.Color {
			strip.Report(home.State{Settings: home.Settings{Color: &home.Color{RGB: c}}})
			synctest.Wait()
			return r.thing("strip").State.Color
		}
		if c := report(look.White(0.3)); !c.White || c.Warmth < 0.27 || c.Warmth > 0.33 {
			t.Errorf("white 0.3 came back as %+v", c)
		}
		if c := report(look.RGB{G: 255}); c.White {
			t.Error("green is shown as white")
		}
	})
}
