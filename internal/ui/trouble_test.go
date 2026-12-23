package ui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/view"
	"github.com/saanuregh/hearth/internal/view/viewtest"
)

// What the hub refuses is said for a while, by name: in the third line at home, over the foot of a page.
func TestRefusedCommandsAreSaid(t *testing.T) {
	for _, win := range windows {
		for _, c := range []struct{ page, touch, name string }{
			{"", "Film", "Film"}, {"", "Pause", "Spotify"}, {"", "Off", "Off"}, {"power", "Accessories 2", ""}, {"music", "Next song", "Spotify"}, {"light", "15 min", "Main"},
		} {
			s := start(t, "evening", win.w, win.h)
			if c.page != "" {
				s.open(place{page: c.page, row: map[bool]string{true: "light-main"}[c.page == "light"]})
			}
			s.host.refuse = errors.New("no")
			s.press(c.touch)
			if c.name == "" { // it asks first
				s.wantNot("Not done")
				s.press("Cut")
				c.name = "Accessories 2"
			}
			s.want("Not done, " + c.name)
			if c.page == "music" && win.name == "phone" {
				s.picture("trouble-not-done")
			}
			for _, f := range s.layout(win.w, win.h) {
				if !strings.Contains(f, "Not done") { // it lies over the page on purpose
					t.Errorf("%s, %s: %s", win.name, c.touch, f)
				}
			}
			s.Advance(11 * time.Second)
			s.wantNot("Not done, " + c.name)
		}
	}
}

func TestLostHubIsNotARefusal(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.host.slow = true
	s.press("Main")
	s.app.SetLink(Lost) // as the client does when a request did not arrive
	s.host.sent[0].done(errors.New("no way"))
	s.settle()
	s.want("No connection, is Tailscale on?")
	s.wantNot("Not done, Main")
}

// When the app comes back and the hub is slow, the old values go, and the page stays.
func TestSlowReturnKeepsThePage(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.press("Power 679 W")
	s.app.SetLink(Starting)
	s.settle()
	s.wantNot("525 W")
	s.want("Back, Power")
	s.show()
	s.want("525 W")
}

func TestMusicThatFails(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.host.world.Get("spotify").FailedAt = s.host.world.Now
	s.show()
	s.want("Spotify did not take it")
	s.press("Night Drive, Spotify did not take it")
	s.want("Spotify did not take it")
	s.want("Sample Album")
}

func TestIdleMusicOpens(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	media := s.host.world.Get("spotify").State.Media
	media.Title = ""
	s.show()
	s.press("Nothing playing, choose where to play")
	s.want("Start Spotify on a device, or choose one here.")
	s.press("PC")
	if c := s.last(); c.change.Device == nil || *c.change.Device != "b" {
		t.Errorf("choosing sent %+v", c)
	}
	media.Devices = nil
	s.show()
	s.want("Start Spotify on a device.")
	s.app.Back(0)
	s.settle()
	if s.has("Nothing playing, choose where to play") {
		t.Error("it offers players that there are not")
	}
}

// Every player can be reached, also when there are many with long names.
func TestManyPlayers(t *testing.T) {
	for _, win := range windows {
		s := start(t, "evening", win.w, win.h)
		names := []string{"Web Player (Chrome)", "Pixel 9", "Living Room TV", "Desktop", "A speaker with a name that is far too long for any row"}
		media := s.host.world.Get("spotify").State.Media
		media.Devices = nil
		for i, n := range names {
			media.Devices = append(media.Devices, home.MediaDevice{ID: string(rune('a' + i)), Name: n, Active: i == 0})
		}
		s.show()
		s.open(place{page: "music"})
		s.picture("trouble-players-" + win.name)
		for _, n := range names {
			if b := s.find(n).UnclippedBounds; b.X < 0 || b.X+b.W > win.w {
				t.Errorf("%s: %q lies from %.0f to %.0f", win.name, n, b.X, b.X+b.W)
			}
		}
		for _, f := range s.layout(win.w, win.h) {
			t.Errorf("%s: %s", win.name, f)
		}
	}
}

func TestVolumeIsAsWideAsItIsLoud(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	for _, v := range []int{0, 10, 40, 80, 100} {
		s.host.world.Get("spotify").State.Media.Volume = new(v)
		s.show()
		s.open(place{page: "music"})
		s.picture("trouble-volume-" + percent(v))
		img, b := s.Image(), s.find("Volume").Bounds
		y, edge := int(b.Y+5), 0
		for x := range int(b.W) {
			if r, _, _, _ := img.At(int(b.X)+x, y).RGBA(); r > 0xb000 {
				edge = x + 1
			}
		}
		if want := int(b.W) * v / 100; v > 0 && (edge < want-16 || edge > want+1) { // its ends are round
			t.Errorf("at %d%% the bar ends at %d of %.0f", v, edge, b.W)
		}
	}
}

func TestDayOffersTheSignIn(t *testing.T) {
	s := start(t, "signed-out", phoneW, phoneH)
	s.open(place{page: "day"})
	s.press("Sign in")
	if s.host.signIn != "google" {
		t.Errorf("it signs in to %q", s.host.signIn)
	}
}

func TestUnsavedHistoryIsExplained(t *testing.T) {
	s := start(t, "unsaved", phoneW, phoneH)
	s.press("History, is not being saved")
	s.want("Hearth keeps the last day in memory and tries again every few minutes. Is the disk of the server full?")
	if !s.find("History, is not being saved").Disabled {
		t.Error("the line leads to the page that it stands on")
	}
}

func TestNoFadeOfADarkLamp(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.open(place{page: "light", row: "light-main"})
	if s.find("15 min").Disabled {
		t.Error("a lit lamp cannot fade")
	}
	before := s.find("30 min").Bounds
	s.host.world.Fades = map[string]home.Fade{"light-main": {Ends: s.host.world.Now.Add(15 * time.Minute), Minutes: 15}}
	s.show()
	if now := s.find("30 min").Bounds; now != before || !s.has("Stop") {
		t.Errorf("a fade moves the buttons from %v to %v", before, now)
	}
	s.host.world.Fades = nil
	s.press("Off")
	if !s.find("15 min").Disabled {
		t.Error("a dark lamp offers to fade")
	}
}

// Labels are never cut: they take two lines where one is too narrow, and only there.
func TestLabelsFit(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	for _, c := range []struct {
		wide float64
		text string
		two  bool
	}{
		{74, "No answer", true}, {74, "Wrong key", true}, {74, "Still 100%", true}, {68, "1 of 2", false}, {98, "No answer", false}, {98, "Still 100%", false},
	} {
		l := &lantern{a: s.app}
		l.size.W = c.wide
		if got := strings.Contains(l.breaks(c.text), "\n"); got != c.two {
			t.Errorf("%q on a lamp %v wide has two lines: %v", c.text, c.wide, got)
		}
	}
	w := s.host.world
	w.Get("light-mood-bar").FailedAt, w.Get("light-mood-bar").State.Level = w.Now, new(100)
	w.Get("light-mood-neon").Condition, w.Get("light-mood-neon").Since = home.Silent, w.Now.Add(-time.Hour)
	s.show()
	s.open(place{page: "light", row: "mood"})
	s.picture("trouble-labels")
}

// Back goes to the page before, as the title does, on a phone.
func TestBackGoesOnePageBack(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.press("Power 679 W")
	s.press("PC, 0.44 today, 65.5 month")
	s.press("On and off, On, chart")
	s.want("Back, PC on and off")
	if s.host.opened != 2 { // from one chart to the next the way back stays
		t.Errorf("%d layers are open", s.host.opened)
	}
	s.app.Back(s.host.opened - 1)
	s.settle()
	s.want("Back, Power")
	s.app.Back(s.host.opened - 1)
	s.settle()
	if !s.has("Main") || s.host.opened != 0 {
		t.Errorf("Back ends with %d layers", s.host.opened)
	}
}

func TestSlowAndFailedCharts(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	var answer func(*view.Chart, error)
	s.host.hold = func(done func(*view.Chart, error)) { answer = done }
	s.open(place{page: "power"})
	s.app.follow("chart/power-pc.power", "PC")
	s.Advance(100 * time.Millisecond)
	s.wantNot("Loading")
	s.Advance(400 * time.Millisecond)
	s.want("Loading")
	s.want("Back, PC")
	s.picture("trouble-loading")
	answer(nil, errors.New("no answer"))
	s.settle()
	s.wantNot("Loading")
	s.host.hold = nil
	s.press("Try again")
	s.want("Back, PC power")

	s = start(t, "evening", phoneW, phoneH)
	s.host.noGraphs = errors.New("no answer")
	s.press("Room, 62% 26.5°")
	s.want("No answer")
	s.picture("trouble-no-graphs")
	s.host.noGraphs = nil
	s.Advance(time.Minute)
	s.settle()
	s.wantNot("No answer")
}

// A small change in a room does not look like a storm.
func TestGraphsHaveHonestEnds(t *testing.T) {
	w := viewtest.Evening()
	line := make([]*float64, 1440)
	for i := range line {
		line[i] = new(26.6 + 0.8*float64(i%2))
	}
	h := view.BuildHistory(&w.Snapshot, &w.Screen, home.History{Until: w.Now, Since: w.Now.Add(-24 * time.Hour), Lines: [][]*float64{line}})
	if l := h.Lines[0]; l.Low == l.High || l.Low != "26°" || l.High != "28°" {
		t.Errorf("the ends are %s and %s", l.Low, l.High)
	}
}

func TestMonthStaysInAWideWindow(t *testing.T) {
	s := start(t, "busy", 1180, 760)
	s.open(place{page: "day"})
	still := s.find("30 December").UnclippedBounds
	s.press("6 more")
	s.picture("trouble-all-wide")
	if now := s.find("30 December").UnclippedBounds; now != still {
		t.Errorf("all events move the month from %v to %v", still, now)
	}
	s.press("Later month")
	s.want("January 2027")
	s.press("Back to this month")
	s.want("December 2026")
}

// A page of a wide window covers the line that tells of trouble, so the trouble stands at its foot, over nothing.
func TestTroubleStaysInSight(t *testing.T) {
	s := start(t, "two-troubles", 1180, 760)
	if n := s.count("Air is poor, and 1 more"); n != 1 {
		t.Errorf("the first page says it %d times", n)
	}
	s.open(place{page: "day"})
	if n := s.count("Air is poor, and 1 more"); n != 1 {
		t.Fatalf("beside a page it stands %d times", n)
	}
	for _, f := range s.layout(1180, 760) {
		t.Error(f)
	}
	s.press("Air is poor, and 1 more")
	s.want("Needs attention")
	if s.has("Air is poor, and 1 more") {
		t.Error("the page of all troubles repeats them at its foot")
	}
	s.open(place{page: "day"})
	s.app.SetLink(Starting)
	s.settle()
	if s.has("Air is poor, and 1 more") {
		t.Error("without a connection it still tells of trouble")
	}

	for name, page := range map[string]place{"silent-neon": {page: "light", row: "mood"}, "trouble": {page: "room"}} {
		s := start(t, name, 1180, 760)
		s.open(page)
		if told := s.app.told(true); told.Trouble {
			t.Errorf("%s: the page about it says it again: %+v", name, told)
		}
	}
}

// The keys move every lamp from its own colour.
func TestKeysKeepTwoColours(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.open(place{page: "light", row: "mood"})
	before := s.says("Colour")
	s.Focus("Colour")
	s.Key(0, ui.KeyRight)
	s.sync()
	after := s.says("Colour")
	bar, neon, two := strings.Cut(after, ", ")
	if before == after || !two || bar[2:] == neon[2:] {
		t.Errorf("a key changed the colours from %q to %q", before, after)
	}
}

func TestMouseIsAnswered(t *testing.T) {
	s := start(t, "evening", 1180, 760)
	s.open(place{page: "music"})
	for _, name := range []string{"Work", "PC", "Next song"} {
		s.MoveTo(ui.Point{X: 2, Y: 2})
		s.settle()
		before := s.Image()
		b := s.find(name).Bounds
		s.MoveTo(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
		s.settle()
		after, changed := s.Image(), 0
		for y := int(b.Y); y < int(b.Y+b.H); y++ {
			for x := int(b.X); x < int(b.X+b.W); x++ {
				if before.At(x, y) != after.At(x, y) {
					changed++
				}
			}
		}
		if changed < 10 && name != "Next song" { // which is bright already
			t.Errorf("under the mouse %q changes %d pixels", name, changed)
		}
	}
}

// A chosen date stays readable under the mouse that chose it, and trouble stays yellow.
func TestMouseKeepsColours(t *testing.T) {
	s := start(t, "evening", 1180, 760)
	s.open(place{page: "day"})
	b := s.find("24 December").Bounds
	at := ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2}
	s.MoveTo(at)
	s.ClickAt(at)
	s.settle()
	darkest := uint32(0xffff)
	img := s.Image()
	for y := int(b.Y + 8); y < int(b.Y+b.H-14); y++ {
		for x := int(b.X + 14); x < int(b.X+b.W-14); x++ {
			r, _, _, _ := img.At(x, y).RGBA()
			darkest = min(darkest, r)
		}
	}
	if darkest > 0x6000 {
		t.Errorf("the darkest of the chosen date is %x, so its number is not seen", darkest)
	}
}

func TestRefusalGoesWithASuccess(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.host.refuse = errors.New("no")
	s.press("Film")
	s.want("Not done, Film")
	s.host.refuse = nil
	s.press("Film")
	s.wantNot("Not done, Film")

	s.open(place{page: "day"})
	s.host.refuse = errors.New("no")
	s.press("Buy a purifier filter")
	s.want("Not done, Tasks")
}

func TestIdleMusicThatFails(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.host.world.Get("spotify").State.Media.Title = ""
	s.host.world.Get("spotify").FailedAt = s.host.world.Now
	s.show()
	s.want("Spotify did not take it")
	s.open(place{page: "music"})
	s.want("Spotify did not take it")
}

// A fade can be stopped, also when no lamp of it answers as lit.
func TestStopStaysPossible(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	w := s.host.world
	w.Fades = map[string]home.Fade{"mood": {Ends: w.Now.Add(15 * time.Minute), Minutes: 15}}
	w.Get("light-mood-neon").Condition = home.Silent
	w.Get("light-mood-bar").State.On = new(false)
	s.show()
	s.open(place{page: "light", row: "mood"})
	if s.find("Stop").Disabled || !s.find("30 min").Disabled {
		t.Error("a fade of dark lamps cannot be stopped, or another one can begin")
	}
}

// What was unfolded can be folded again, also when there is room for all of it by then.
func TestShowLess(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.open(place{page: "day"})
	s.press("Add task")
	s.press("2 more")
	s.press("Add task")
	s.press("Show less")
	if !s.has("31 December") {
		t.Errorf("the month does not come back; there are %q", s.names())
	}
}

func TestLoadingSaysSoEachTime(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	var answer func(*view.Chart, error)
	s.host.hold = func(done func(*view.Chart, error)) { answer = done }
	s.open(place{page: "power"})
	s.app.follow("chart/power-pc.power", "PC")
	s.Advance(100 * time.Millisecond)
	s.app.Back(1)
	s.Advance(100 * time.Millisecond)
	s.app.follow("chart/power-pc.power", "PC")
	s.Advance(200 * time.Millisecond) // the first one's 300 ms are over
	s.wantNot("Loading")
	s.Advance(200 * time.Millisecond)
	s.want("Loading")
	answer(nil, errors.New("no"))
	s.settle()
	s.press("Try again")
	s.settle()
	s.want("Loading")
	s.wantNot("Try again")
}
