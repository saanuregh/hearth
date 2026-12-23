package ui

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func (s *screen) has(name string) bool { return slices.Contains(s.names(), name) }

func (s *screen) count(name string) (n int) {
	for _, found := range s.names() {
		if found == name {
			n++
		}
	}
	return n
}

func TestLampsFoldUnderAPage(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.press("Power 679 W")
	if s.has("Main") {
		t.Error("the lamps still stand under a page")
	}
	s.press("Film")
	if c := s.last(); c.id != "film" {
		t.Errorf("a mood of the bar sent %+v", c)
	}
	s.press("Off")
	if c := s.last(); c.id != "off" {
		t.Errorf("Off of the bar sent %+v", c)
	}

	s.press("Lamps")
	if s.host.opened != 2 {
		t.Errorf("Back has %d layers to close, want the lamps and the page", s.host.opened)
	}
	if s.has("PC") || s.has("Lamps") {
		t.Error("what lies under the raised lamps can still be reached")
	}
	s.press("Main")
	s.drag(s.at("Main", 0.5, 0.6), 0, -40)
	if c := s.last(); c.id != "light-main" || c.change.Level == nil {
		t.Errorf("a raised lamp sent %+v", c)
	}
	sent := len(s.host.sent)
	s.tap(ui.Point{X: 57, Y: 228}) // the switch of the PC, under the dimmed page
	if len(s.host.sent) != sent || !s.has("PC") || s.has("Main") {
		t.Errorf("a touch beside the lamps has to put them away and nothing else; it sent %+v", s.host.sent[sent:])
	}
	if s.host.opened != 1 {
		t.Errorf("then Back has %d layers to close", s.host.opened)
	}
}

func TestBackPutsTheLampsAwayFirst(t *testing.T) {
	for how, back := range map[string]func(*screen){
		"Back":   func(s *screen) { s.app.Back(s.host.opened - 1); s.settle() },
		"Escape": func(s *screen) { s.Key(0, ui.KeyEscape); s.settle() },
	} {
		s := start(t, "evening", phoneW, phoneH)
		s.press("8:30 PM Dinner")
		s.press("24 December")
		s.press("Lamps")
		back(s)
		if s.wantNot("Dinner"); !s.has("Lamps") || s.host.opened != 1 {
			t.Errorf("%s left the page or its date", how)
		}
		back(s)
		if s.want("Dinner"); !s.has("Main") || s.host.opened != 0 {
			t.Errorf("a second %s did not lead to the first screen", how)
		}
	}
}

// The page of a lamp has the lamps, whether it was opened from the first screen or from raised lamps.
func TestLampsStandOnTheirPages(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.press("Main, more")
	if !s.has("Mood") || s.has("Lamps") {
		t.Error("the page of a lamp has no lamps")
	}
	s.press("Main, more")
	s.press("Power 679 W")
	s.press("Lamps")
	s.press("Mood, more")
	if !s.has("Main") || s.host.opened != 2 {
		t.Errorf("a lamp's page over another has %d layers", s.host.opened)
	}
	s.press("Back, Mood")
	if s.want("kWh today"); !s.has("Lamps") {
		t.Error("its title does not lead back to the page under it, with the lamps away")
	}
}

// Nothing stays raised where there is nothing to fold.
func TestRaisedLampsDoNotStay(t *testing.T) {
	for how, change := range map[string]func(*screen){
		"a window turned sideways": func(s *screen) { s.Resize(phoneH, phoneW) },
		"a jump of Back":           func(s *screen) { s.app.Back(0) },
		"a lost connection":        func(s *screen) { s.app.SetLink(Lost) },
		"a wide window":            func(s *screen) { s.Resize(1180, 760) },
	} {
		s := start(t, "evening", phoneW, phoneH)
		s.press("Power 679 W")
		s.press("Lamps")
		change(s)
		s.settle()
		layers := 0
		if s.has("Back, Power") {
			layers = 1 // the page is still open, beside the lamps
		}
		if s.app.lamps.raised.Peek() || !s.has("Main") || s.has("Put the lamps away") || s.host.opened != layers {
			t.Errorf("%s: %q, %d layers", how, s.names(), s.host.opened)
		}
	}
}

func TestTheBarTellsOfTrouble(t *testing.T) {
	s := start(t, "silent-lamp", phoneW, phoneH)
	s.open(place{page: "day"})
	s.picture("fold-trouble")
	s.press("Lamps, one needs attention")
	s.want("Put the lamps away")
}

// The lamps slide in one movement, and at once for those who asked for less motion.
func TestLampsSlide(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.open(place{page: "day"})
	s.app.raise(true)
	before := float32(phoneH)
	for i := range 6 {
		s.Advance(50 * time.Millisecond)
		s.picture(fmt.Sprintf("fold-%d", i))
		at := s.find("Main").UnclippedBounds.Y
		if at > before {
			t.Errorf("after %d ms the lamps went down again, from %.0f to %.0f", 50*(i+1), before, at)
		}
		before = at
	}
	if want := float32(s.app.size.Peek().Lamp); before != want {
		t.Errorf("they came to rest at %.0f, not at %.0f", before, want)
	}
	for _, f := range s.layout(phoneW, phoneH) {
		t.Error(f)
	}
	s.SetReduceMotion(true)
	s.app.raise(false)
	s.Frame()
	if s.has("Main") {
		t.Error("with less motion the lamps still slide")
	}
}

// What a page is opened for is in sight on every phone.
func TestPagesHaveRoom(t *testing.T) {
	for _, win := range windows[:4] {
		for _, name := range []string{"evening", "busy", "rooms"} {
			s := start(t, name, win.w, win.h)
			s.open(place{page: "day"})
			bar := s.find("Work").UnclippedBounds.Y
			if last := s.find("31 December").UnclippedBounds; last.Y+last.H > bar {
				t.Errorf("%s, %s: the month ends at %.0f, under the bar at %.0f", win.name, name, last.Y+last.H, bar)
			}
			before := s.find("31 December").UnclippedBounds
			s.picture("fold-room-" + win.name + "-" + name)
			s.press("Add task")
			if now := s.find("31 December").UnclippedBounds; now != before {
				t.Errorf("%s, %s: the field for a task moves the month from %.0f to %.0f", win.name, name, before.Y, now.Y)
			}
		}
	}
}

// The month fits at every height of a phone, and what is said above it does not move it.
func TestMonthFitsAtEveryHeight(t *testing.T) {
	for high := float32(640); high <= 915; high += 11 {
		s := start(t, "busy", phoneW, high)
		s.open(place{page: "day"})
		still := s.find("31 December").UnclippedBounds
		if bar := s.find("Work").UnclippedBounds.Y; still.Y+still.H > bar {
			t.Errorf("at %.0f the month ends at %.0f, under the bar at %.0f", high, still.Y+still.H, bar)
		}
		s.app.pages.unsent.Set("The task was not added")
		s.settle()
		if now := s.find("31 December").UnclippedBounds; high >= 700 && now != still {
			t.Errorf("at %.0f an error moves the month from %.0f to %.0f", high, still.Y, now.Y)
		}
	}
}

// A lamp arrives under the finger that raised it. Neither a second touch nor a finger that stays may change it.
func TestSlidingLampsTakeNoTouch(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.open(place{page: "day"})
	at := s.at("Lamps", 0.5, 0.5)
	for range 2 {
		s.FingerDown(at)
		s.FingerUp(at)
		s.Advance(100 * time.Millisecond)
	}
	s.settle()
	if len(s.host.sent) != 0 {
		t.Errorf("a double touch of Lamps sent %+v", s.host.sent)
	}

	from := s.at("Main", 0.5, 0.5)
	s.FingerDown(from)
	s.FingerMove(ui.Point{X: from.X, Y: from.Y - 20})
	s.Advance(200 * time.Millisecond)
	sent := len(s.host.sent)
	s.app.Back(1)
	s.Advance(100 * time.Millisecond)
	s.FingerMove(ui.Point{X: from.X, Y: from.Y - 21})
	s.Advance(300 * time.Millisecond)
	s.FingerUp(ui.Point{X: from.X, Y: from.Y - 21})
	s.settle()
	for _, c := range s.host.sent[sent:] {
		if c.change.Level != nil && *c.change.Level > 65 {
			t.Errorf("the lamps went away under a finger, and that sent %+v", c)
		}
	}
}

// Names of moods that are too long for the bar end in dots, inside their own part of it.
func TestNamesOfTheBarKeepApart(t *testing.T) {
	for _, win := range windows[:4] {
		s := start(t, "long-names", win.w, win.h)
		s.open(place{page: "power"})
		s.picture("fold-long-names-" + win.name)
		img, zoom := s.Image(), s.app.size.Peek().Zoom
		for _, name := range []string{"Work", "Dinner time", "Sleeping", "Off"} {
			b := s.find(name).UnclippedBounds
			x, y := int(b.X+b.W-zoom), int(b.Y+b.H*0.75)
			_, _, back, _ := img.At(x, y).RGBA()
			for dy := range int(b.H / 5) {
				if _, _, c, _ := img.At(x, y+dy).RGBA(); c > back+0x1800 || back > 0x4000 {
					t.Errorf("%s: %q reaches the end of its part at %d, %d", win.name, name, x, y+dy)
					break
				}
			}
		}
	}
}
