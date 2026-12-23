package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The keys are the same in both layouts, and a text field keeps those that type.
func TestKeys(t *testing.T) {
	for _, win := range [][2]float32{{phoneW, phoneH}, {1180, 760}} {
		s := start(t, "evening", win[0], win[1])
		s.Key(0, ui.Key3)
		s.sync()
		if len(s.host.sent) != 1 || s.last().id != "film" {
			t.Errorf("3 sent %+v", s.host.sent)
		}
		s.Key(0, ui.KeySpace)
		s.sync()
		if c := s.last(); c.change.Play == nil {
			t.Errorf("space sent %+v", c)
		}
		s.Focus("Main")
		s.Key(0, ui.KeySpace)
		s.sync()
		if c := s.last(); len(s.host.sent) != 3 || c.id != "light-main" {
			t.Errorf("space on a lamp sent %+v", s.host.sent[2:])
		}

		s.open(place{page: "day"})
		s.press("Add task")
		n := len(s.host.sent)
		s.Type("10 eggs")
		s.Key(0, ui.Key0)
		s.KeyRepeat(0, ui.Key1)
		s.Key(ui.Ctrl, ui.Key1)
		s.settle()
		if len(s.host.sent) != n {
			t.Errorf("typing sent %+v", s.host.sent[n:])
		}
		s.Key(0, ui.KeyEnter)
		s.sync()
		if c := s.last(); c.change.Add == nil || !strings.Contains(*c.change.Add, "10 eggs") {
			t.Errorf("enter sent %+v", c)
		}
		s.Key(0, ui.KeyEscape)
		s.settle()
		if s.want("Dinner"); s.host.opened != 0 {
			t.Errorf("Escape leaves %d layers", s.host.opened)
		}
	}
}

func TestKeyboard(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.Focus("Main")
	s.Key(0, ui.KeyUp)
	s.sync()
	s.wantValue("Main", "50%")
	s.Key(0, ui.KeySpace)
	s.sync()
	s.wantValue("Main", "Off")
	s.Focus("Power 679 W")
	s.Key(0, ui.KeyEnter)
	s.settle()
	s.want("kWh today")
	s.Key(0, ui.KeyEscape)
	s.settle()
	s.want("Dinner")

	// Everything one can touch is reached with Tab.
	seen := map[string]bool{}
	for range 40 {
		s.Key(0, ui.KeyTab)
		for _, i := range s.AccessAll() {
			if i.Focused {
				seen[i.Name] = true
			}
		}
	}
	for _, i := range s.AccessAll() {
		if (i.Role == ui.RoleButton || i.Role == ui.RoleSlider || i.Role == ui.RoleToggleButton) && !i.Disabled && !seen[i.Name] {
			t.Errorf("Tab never reaches %q", i.Name)
		}
	}
}

// At rest nothing is painted, so the phone's battery lasts.
func TestRestIsStill(t *testing.T) {
	for _, name := range []string{"evening", "morning", "trouble"} {
		s := start(t, name, phoneW, phoneH)
		s.host.world.Get("spotify").State.Media.Playing = false
		s.show()
		before := s.Stats().Frames
		s.Advance(20 * time.Second)
		if got := s.Stats().Frames - before; got > 0 || s.Animating() {
			t.Errorf("%s painted %d frames in 20 seconds of rest", name, got)
		}
		s.show() // the same view again
		if got := s.Stats().Frames - before; got > 0 {
			t.Errorf("%s painted %d frames for a view that says nothing new", name, got)
		}
	}
}

func TestNoUntrackedReads(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	for _, p := range pagesShown {
		s.open(p)
	}
	for what, found := range map[string][]string{"untracked reads": s.Untracked(), "writes while making": s.OwnedWrites(), "memos used too long": s.DisposedMemos()} {
		if len(found) > 0 {
			t.Errorf("%s: %s", what, strings.Join(found, "\n"))
		}
	}
}

func TestGraphsLoadOnceAMinute(t *testing.T) {
	s := start(t, "evening", 360, 780)
	for range 4 {
		s.open(place{page: "room"})
		s.open(place{page: homePage})
	}
	s.open(place{page: "room"})
	s.host.histories = 0
	s.Advance(3*time.Minute + time.Second)
	if n := s.host.histories; n != 3 {
		t.Errorf("the graphs were asked for %d times in three minutes", n)
	}
}
