package ui

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/view/viewtest"
)

// wantTime finds the clock of the first screen, as a screen reader reads it.
func (s *screen) wantTime(time string) ui.Rect {
	s.t.Helper()
	for _, i := range s.AccessAll() {
		if i.Name == time && i.Role == ui.RoleText {
			return i.UnclippedBounds
		}
	}
	s.t.Errorf("the clock does not say %q; the screen says %q", time, s.Texts())
	return ui.Rect{}
}

func TestTheTimeStandsLarge(t *testing.T) {
	s := start(t, "kiosk", phoneW, phoneH) // at 7:42 PM
	s.wantTime("7:42 PM")
	s.want("21°")
	s.Advance(time.Minute)
	s.wantTime("7:43 PM")
	s.open(place{page: "power"})
	s.want("7:43")

	before := s.Stats().Frames
	s.Advance(20 * time.Second)
	if got := s.Stats().Frames - before; got > 0 {
		t.Errorf("a clock at rest painted %d frames in 20 seconds", got)
	}
	s.app.SetLink(Lost)
	s.settle()
	s.want("No connection")
	s.wantTime("7:43 PM") // it needs no hub for that
	s.Advance(time.Minute)
	s.wantTime("7:44 PM")

	s = start(t, "evening", phoneW, phoneH)
	s.wantNot("7:42 PM")
}

// The hub's clock counts, not the one of the tablet.
func TestClockFollowsTheHub(t *testing.T) {
	s := start(t, "kiosk", phoneW, phoneH)
	s.host.world.Now = viewtest.At(23, 59).Add(50 * time.Second)
	s.host.world.House.Clock24 = true
	s.show()
	s.wantTime("23:59")
	s.Advance(10 * time.Second)
	s.wantTime("00:00")
}

func TestKioskGoesHomeWhenItIsLeft(t *testing.T) {
	s := start(t, "kiosk", phoneW, phoneH)
	s.open(place{page: "power"})
	s.Advance(50 * time.Second)
	s.app.Touched()
	s.Advance(50 * time.Second)
	s.want("kWh today")
	if s.host.resting {
		t.Error("it rests while somebody uses it")
	}
	s.Advance(10 * time.Second)
	s.settle()
	s.wantNot("kWh today")
	s.want("Dinner")
	if !s.host.resting || s.host.opened != 0 {
		t.Errorf("left alone, resting is %v with %d layers", s.host.resting, s.host.opened)
	}
	s.app.Touched()
	s.settle()
	if s.host.resting {
		t.Error("it rests after a touch")
	}

	s.open(place{page: "day"})
	s.press("Add task")
	s.Type("Wat")
	s.Advance(time.Minute)
	s.settle()
	if !s.host.resting || s.app.pages.draft.Peek() != "" {
		t.Error("what someone began to type stays on a kiosk")
	}
	s.host.world.Screens = []home.Screen{{}, {ID: "hall", Name: "Hall", Kiosk: true}}
	s.show()
	s.open(place{page: "devices"})
	if s.has("This screen, Home") {
		t.Error("a kiosk offers other screens")
	}
}

// Another screen stays as it was left, and rests only on its first page, with nothing begun.
func TestOtherScreensStayWhereTheyAre(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.Advance(time.Minute)
	if !s.host.resting {
		t.Error("the first page does not rest")
	}
	s.open(place{page: "power"})
	s.Advance(5 * time.Minute)
	if s.want("kWh today"); s.host.resting {
		t.Error("it rests on a page")
	}
	s.app.SetLink(Lost) // which leads to the first page without a touch
	s.Advance(time.Minute)
	if !s.host.resting {
		t.Error("it does not rest after a lost connection")
	}
	s.show()
	s.open(place{page: "day"})
	s.press("Add task")
	s.Type("Wat")
	s.open(place{page: homePage})
	s.app.Touched()
	s.Advance(2 * time.Minute)
	if s.host.resting {
		t.Error("it rests with a task half typed")
	}
}

// The widest times leave the weather its place.
func TestClockFits(t *testing.T) {
	for _, win := range windows {
		for _, clock24 := range []bool{false, true} {
			s := start(t, "kiosk", win.w, win.h)
			s.host.world.Now = viewtest.At(22, 48)
			s.host.world.House.Clock24 = clock24
			f := s.host.world.Get("weather").State.Forecast
			f.At, f.Temperature = s.host.world.Now, -40
			s.show()
			s.picture(fmt.Sprintf("clock-%s-%t", win.name, clock24))
			time := "10:48 PM"
			if clock24 {
				time = "22:48"
			}
			clock, sun := s.wantTime(time), s.find("Clear, -40°").UnclippedBounds
			if clock.X+clock.W > sun.X {
				t.Errorf("%s: %s ends at %.0f, but the weather begins at %.0f", win.name, time, clock.X+clock.W, sun.X)
			}
			for _, f := range s.layout(win.w, win.h) {
				t.Errorf("%s: %s", win.name, f)
			}
		}
	}
}
