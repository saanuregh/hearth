package ui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/view/viewtest"
)

var windows = []struct {
	name string
	w, h float32
}{
	{"phone", 360, 780}, {"large phone", 412, 915}, {"short phone", 360, 640}, {"small phone", 320, 568},
	{"sideways", 844, 390}, {"low", 640, 360}, {"wide", 1180, 760}, {"tablet", 1280, 800}, {"upright tablet", 800, 1280}, {"large", 1920, 1080},
}

// overlap is how much two boxes share, in both directions.
func overlap(a, b ui.Rect) (x, y float32) {
	return min(a.X+a.W, b.X+b.W) - max(a.X, b.X), min(a.Y+a.H, b.Y+b.H) - max(a.Y, b.Y)
}

// layout finds what a finger would miss and what the eye would stumble over.
func (s *screen) layout(w, h float32) (faults []string) {
	add := func(format string, a ...any) { faults = append(faults, fmt.Sprintf(format, a...)) }
	zoom := s.app.size.Peek().Zoom // the design's sizes are drawn this much larger
	var texts, targets []ui.AccessInfo
	for _, i := range s.AccessAll() {
		b := i.UnclippedBounds
		switch i.Role {
		case ui.RoleText:
			if i.Bounds.W > 0 && i.Bounds.H > 0 && strings.TrimSpace(i.Name) != "" {
				texts = append(texts, i)
			}
			if b.X < -0.5 || b.X+b.W > w+0.5 {
				add("the text %q runs off the side: %.0f to %.0f", i.Name, b.X, b.X+b.W)
			}
		case ui.RoleButton, ui.RoleSlider, ui.RoleSwitch, ui.RoleToggleButton, ui.RoleCheckBox:
			if i.Disabled || b.W == 0 {
				continue
			}
			targets = append(targets, i)
			least := float32(44)
			if strings.Contains(i.Name, " January") || strings.Contains(i.Name, " May") {
				least = 36 // six weeks share the height of five
			}
			// A window too small for the design shrinks it; the rule is for what the design asks.
			if b.H/zoom < least-0.5 || b.W/zoom < 43.5 {
				add("%q is only %.0f by %.0f", i.Name, b.W/zoom, b.H/zoom)
			}
		}
	}
	for n, a := range texts {
		for _, b := range texts[n+1:] {
			if x, y := overlap(a.Bounds, b.Bounds); x > 1 && y > 4 && a.Name != b.Name {
				add("%q and %q overlap by %.0f by %.0f", a.Name, b.Name, x, y)
			}
		}
	}
	for n, a := range targets {
		for _, b := range targets[n+1:] {
			// The page button lies on its lamp on purpose.
			if x, y := overlap(a.Bounds, b.Bounds); x > 10.5 && y > 1 && !strings.HasPrefix(b.Name, a.Name) && !strings.HasPrefix(a.Name, b.Name) {
				add("the targets %q and %q overlap by %.0f by %.0f", a.Name, b.Name, x, y)
			}
		}
	}
	return faults
}

func TestTargetsAndText(t *testing.T) {
	for _, win := range windows {
		t.Run(win.name, func(t *testing.T) {
			check := func(s *screen, what string) {
				for _, f := range s.layout(win.w, win.h) {
					t.Errorf("%s: %s", what, f)
				}
			}
			for _, name := range viewtest.Names() {
				check(start(t, name, win.w, win.h), name)
			}
			for _, name := range []string{"evening", "many-watts", "two-troubles", "signed-out", "busy", "fan-in-room", "long-names", "rooms", "kiosk", "no-calendar", "bedroom-screen"} {
				s := start(t, name, win.w, win.h)
				for _, p := range pagesShown {
					s.open(p)
					check(s, name+", "+p.page+" "+p.row)
				}
			}
			for _, name := range []string{"power", "power-pc.power", "power-pc.on", "light-main.on", "purifier.temperature", "purifier.pm25"} {
				for _, span := range []home.Span{home.SpanDay, home.SpanWeek, home.SpanMonth, home.SpanYear} {
					s := start(t, "many-watts", win.w, win.h)
					s.app.openChart(name, "", span)
					s.settle()
					check(s, name+" over a "+string(span))
					for _, at := range []int{0, 9, 1000} {
						s.app.pages.chart.touch.Set(at)
						s.settle()
						check(s, fmt.Sprintf("%s over a %s, touched at %d", name, span, at))
					}
				}
			}
		})
	}
}

func TestPicturesOfWindows(t *testing.T) {
	for _, win := range windows {
		s := start(t, "kiosk", win.w, win.h)
		s.picture("kiosk-window-" + strings.ReplaceAll(win.name, " ", "-"))
	}
	for _, win := range windows {
		s := start(t, "evening", win.w, win.h)
		s.picture("window-" + strings.ReplaceAll(win.name, " ", "-"))
		s.open(place{page: "light", row: "mood"})
		s.picture("window-" + strings.ReplaceAll(win.name, " ", "-") + "-light")
	}
}

// In a wide window the month stands still, whatever happens above it, wherever the page needs not scroll.
func TestMonthStandsStill(t *testing.T) {
	for _, win := range [][2]float32{{1180, 760}, {1280, 800}, {1920, 1080}} {
		for _, name := range []string{"evening", "busy", "nothing-planned"} {
			s := start(t, name, win[0], win[1])
			s.open(place{page: "day"})
			at := func() ui.Rect { return s.find("31 December").UnclippedBounds }
			still := at()
			if still.Y+still.H > win[1] {
				t.Errorf("%s: the month ends at %.0f", name, still.Y+still.H)
			}
			check := func(after string) {
				t.Helper()
				if now := at(); now != still {
					t.Errorf("%s: %s moved the month from %v to %v", name, after, still, now)
				}
			}
			s.press("24 December")
			check("a date")
			s.press("24 December")
			s.host.refuse = errors.New("no answer")
			s.press("Add task")
			check("the field")
			s.Type("Water the plants")
			s.settle()
			check("typing")
			s.Key(0, ui.KeyEnter)
			s.settle()
			s.want("The task was not added")
			check("an error")
			for _, f := range s.layout(win[0], win[1]) {
				if !strings.Contains(f, "Not done") {
					t.Errorf("%s: %s", name, f)
				}
			}
		}
	}
}

func TestSixWeeksFit(t *testing.T) {
	s := start(t, "busy", 1280, 800)
	s.open(place{page: "day"})
	s.press("Later month")
	if b := s.find("31 January").UnclippedBounds; b.Y+b.H > 800 {
		t.Errorf("the last of January ends at %.0f", b.Y+b.H)
	}
	for _, f := range s.layout(1280, 800) {
		t.Error(f)
	}
}

// The shape of a window decides, and nothing else. The keyboard of an upright phone does not turn it.
func TestWhichWindowIsWide(t *testing.T) {
	for _, c := range []struct {
		w, h float64
		wide bool
	}{{360, 780, false}, {780, 360, true}, {800, 1280, false}, {1280, 800, true}, {900, 850, true}, {850, 900, false}, {412, 380, false}, {600, 600, false}} {
		if z := sizeOf(c.w, c.h, true); z.Wide != c.wide {
			t.Errorf("%.0f by %.0f is wide: %v", c.w, c.h, z.Wide)
		}
	}
}

// Even a window much too low keeps the parts apart, and a lamp that a finger can raise.
func TestLowestWindows(t *testing.T) {
	for _, h := range []float64{160, 240, 300} {
		for _, music := range []bool{true, false} {
			if z := sizeOf(1200, h, music); z.Two.Travel() <= 0 || z.Gap1 < 0 || z.Gap2 < 0 {
				t.Errorf("%.0f high: the lamps travel %.0f, with gaps of %.0f and %.0f", h, z.Two.Travel(), z.Gap1, z.Gap2)
			}
		}
	}
}

// The open page stays when the window turns, and the controls of a wide one stay when a page opens.
func TestTurningKeepsThePage(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.open(place{page: "power"})
	s.Resize(phoneH, phoneW)
	s.settle()
	s.want("kWh today")
	at := func() [2]ui.Rect { return [2]ui.Rect{s.find("Main").UnclippedBounds, s.find("Pause").UnclippedBounds} }
	beside := at()
	s.open(place{page: homePage})
	if now := at(); now != beside {
		t.Errorf("a page moves the controls from %v to %v", now, beside)
	}
	s.Resize(phoneW, phoneH)
	s.settle()
	s.want("Dinner")
}

// The music goes with the lamps: it folds and rises with them, and a lamp's page keeps it where it fits.
func TestMusicBelongsToWhatOneTouches(t *testing.T) {
	for _, c := range []struct {
		high float32
		fits bool
	}{{780, true}, {640, false}} {
		s := start(t, "evening", phoneW, c.high)
		s.open(place{page: "power"})
		if s.has("Pause") {
			t.Error("the music stands under a page")
		}
		s.press("Lamps")
		if !s.has("Pause") {
			t.Error("the music does not rise with the lamps")
		}
		s.open(place{page: "light", row: "mood"})
		if s.has("Pause") != c.fits {
			t.Errorf("%.0f high: the page of a lamp shows the music: %v", c.high, !c.fits)
		}
	}
	with, without := sizeOf(1280, 800, true), sizeOf(1280, 800, false)
	if without.Lamp != with.Touch || without.Lamp+without.Two.H != with.Lamp+with.Two.H {
		t.Error("without music the lamps do not take its place")
	}
}
