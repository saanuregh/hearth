package ui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
	"github.com/saanuregh/hearth/internal/view"
	"github.com/saanuregh/hearth/internal/view/viewtest"
)

// find gives the last control with a name; the lamps of a page come before the ones that never move.
func (s *screen) find(name string) ui.AccessInfo {
	s.t.Helper()
	var out *ui.AccessInfo
	for _, i := range s.AccessAll() {
		if i.Name == name && i.Role != ui.RoleText {
			out = &i
		}
	}
	if out == nil {
		s.t.Fatalf("no control is called %q; there are %q", name, s.names())
	}
	return *out
}

func (s *screen) names() (out []string) {
	for _, i := range s.AccessAll() {
		if i.Role != ui.RoleText && i.Name != "" {
			out = append(out, i.Name)
		}
	}
	return out
}

func (s *screen) says(name string) string { s.t.Helper(); return s.find(name).Value }

// at is a place in a control, as parts of its size.
func (s *screen) at(name string, x, y float32) ui.Point {
	s.t.Helper()
	b := s.find(name).Bounds
	return ui.Point{X: b.X + b.W*x, Y: b.Y + b.H*y}
}

func (s *screen) tap(p ui.Point) {
	s.FingerDown(p)
	s.FingerUp(p)
	s.sync()
}

func (s *screen) drag(p ui.Point, dx, dy float32) {
	s.FingerDown(p)
	for i := range 20 {
		part := float32(i+1) / 20
		s.FingerMove(ui.Point{X: p.X + dx*part, Y: p.Y + dy*part})
		s.push()
	}
	s.FingerUp(ui.Point{X: p.X + dx, Y: p.Y + dy})
	s.sync()
}

func (s *screen) press(name string) {
	s.t.Helper()
	s.tap(s.at(name, 0.5, 0.5))
}

// push sends what the home is now, as the hub does after every change.
func (s *screen) push() {
	v := view.Build(&s.host.world.Snapshot, &s.host.world.Screen, s.host.world.Now)
	s.app.Show(&v)
	s.Frame()
}

func (s *screen) sync() {
	s.Advance(200 * time.Millisecond) // the last value of a drag waits for its turn
	s.push()
	s.settle()
}

func (s *screen) want(text string) {
	s.t.Helper()
	if !s.HasText(text) {
		s.t.Errorf("the screen does not say %q; it says %q", text, s.Texts())
	}
}

func (s *screen) wantNot(text string) {
	s.t.Helper()
	if s.HasText(text) {
		s.t.Errorf("the screen says %q", text)
	}
}

func (s *screen) wantValue(name, value string) {
	s.t.Helper()
	if got := s.says(name); got != value {
		s.t.Errorf("%s says %q, want %q", name, got, value)
	}
}

func (s *screen) last() sent {
	s.t.Helper()
	if len(s.host.sent) == 0 {
		s.t.Fatal("nothing was sent")
	}
	return s.host.sent[len(s.host.sent)-1]
}

func levelOf(t *testing.T, s *screen, name string) int {
	t.Helper()
	n := 0
	for _, r := range strings.TrimSuffix(strings.SplitN(s.says(name), ",", 2)[0], "%") {
		if r < '0' || r > '9' {
			t.Fatalf("%s says %q, not a level", name, s.says(name))
		}
		n = n*10 + int(r-'0')
	}
	return n
}

func TestLamp(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.wantValue("Main", "45%")

	s.tap(s.at("Main", 0.5, 0.93))
	s.wantValue("Main", "Off")
	if c := s.last(); c.id != "light-main" || c.change.On == nil || *c.change.On {
		t.Errorf("a tap on the foot sent %+v", c)
	}
	s.tap(s.at("Main", 0.5, 0.93))
	s.wantValue("Main", "45%")

	s.drag(s.at("Main", 0.5, 0.6), 0, -30)
	if got := levelOf(t, s, "Main"); got < 55 || got > 65 {
		t.Errorf("a drag of 30 up from 45%% led to %d%%", got)
	}
	s.drag(s.at("Main", 0.5, 0.5), 0, 400)
	s.wantValue("Main", "1%")
	s.drag(s.at("Main", 0.5, 0.5), 0, -500)
	s.wantValue("Main", "100%")

	s.tap(s.at("Main", 0.5, 0.93))
	s.drag(s.at("Main", 0.5, 0.6), 0, -30)
	if got := levelOf(t, s, "Main"); got > 25 {
		t.Errorf("a drag from off starts dim, not at %d%%", got)
	}
	before := s.says("Main")
	s.drag(s.at("Main", 0.5, 0.5), 40, 0)
	s.wantValue("Main", before)
	s.tap(s.at("Main", 0.5, 0.45))
	if got := levelOf(t, s, "Main"); got < 40 || got > 75 {
		t.Errorf("a tap in the glass led to %d%%", got)
	}
}

// A drag sends one request at a time, and ends with the newest value.
func TestDragKeepsOneRequestInFlight(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.host.slow = true
	p := s.at("Main", 0.5, 0.6)
	s.FingerDown(p)
	for i := range 30 {
		s.FingerMove(ui.Point{X: p.X, Y: p.Y - float32(i)*2})
		if i == 15 {
			s.push() // a view of the past does not move the lamp under the finger
		}
	}
	shown, slow := strings.CutSuffix(s.says("Main"), ", setting")
	if !slow {
		t.Error("the hub takes its time, and nothing says so")
	}
	if len(s.host.sent) != 1 {
		t.Fatalf("%d requests were sent before the first answer", len(s.host.sent))
	}
	s.FingerUp(ui.Point{X: p.X, Y: p.Y - 58})
	s.Advance(time.Second)
	s.wantValue("Main", shown+", setting")
	s.host.sent[0].done(nil)
	s.Advance(time.Second)
	if len(s.host.sent) != 2 || percent(*s.host.sent[1].change.Level) != shown {
		t.Fatalf("after the answer it sent %+v, want %s", s.host.sent[1:], shown)
	}
	s.wantValue("Main", shown+", setting")
	s.host.sent[1].done(errors.New("no answer"))
	s.Frame()
	s.want("Not done, Main")
	s.settle()
	s.wantValue("Main", "45%") // the hub never agreed, so the truth returns
}

func TestMoods(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	marked := func() (out []string) {
		for _, i := range s.AccessAll() {
			if i.Role == ui.RoleToggleButton && i.Checked {
				out = append(out, i.Name)
			}
		}
		return out
	}
	if got := marked(); len(got) != 1 || got[0] != "Evening" {
		t.Errorf("marked %q", got)
	}
	s.press("Film")
	if c := s.last(); c.id != "film" || !*c.change.On {
		t.Errorf("Film sent %+v", c)
	}
	s.wantValue("Main", "Off")
	if got := marked(); len(got) != 1 || got[0] != "Film" {
		t.Errorf("marked %q", got)
	}
	s.press("Off")
	if got := marked(); s.last().id != "off" || len(got) != 0 {
		t.Errorf("Off sent %+v and marks %q", s.last(), got)
	}
}

func TestLightPage(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.press("Mood, more")
	s.wantValue("Bar", "60%")
	s.wantValue("Neon", "40%")

	pin := func(id string) view.Pin {
		v := view.Build(&s.host.world.Snapshot, &s.host.world.Screen, s.host.world.Now)
		for _, p := range v.Light["mood"].Pins {
			if p.ID == id {
				return p
			}
		}
		t.Fatalf("no letter for %s", id)
		return view.Pin{}
	}
	bar, neon := pin("light-mood-bar"), pin("light-mood-neon")
	s.drag(s.at("Colour", 0.85, float32(neon.Y)), -40, -60)
	if got := pin("light-mood-bar"); got != bar {
		t.Errorf("moving one letter moved the other: %+v", got)
	}
	if got := pin("light-mood-neon"); got == neon {
		t.Error("the letter did not move")
	}
	s.tap(s.at("White, warm to cool", 0.6, 0.5))
	if b, n := pin("light-mood-bar"), pin("light-mood-neon"); !b.White || !n.White || b.X != 0.6 {
		t.Errorf("a touch on the strip gives %+v and %+v", b, n)
	}
	s.picture("light-whites")

	s.press("30 min")
	if c := s.last(); c.id != "mood" || *c.change.FadeOut != 30 {
		t.Errorf("fade out sent %+v", c)
	}
	s.host.world.Fades["mood"] = home.Fade{Minutes: 30, Ends: viewtest.At(20, 12)}
	s.sync()
	s.want("Off 8:12")
	s.press("Stop")
	if c := s.last(); *c.change.FadeOut != 0 {
		t.Errorf("stop sent %+v", c)
	}
	s.press("Mood, more") // the same place closes the page
	s.want("Dinner")
}

func TestPower(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.press("Power 679 W")
	n := len(s.host.sent)
	s.press("PC")
	s.want("Cut power?")
	s.want("Unsaved work is lost")
	s.picture("power-asks")
	s.press("PC") // a double tap is harmless
	s.wantNot("Cut power?")
	if len(s.host.sent) != n {
		t.Errorf("asking sent %+v", s.last())
	}
	for _, i := range s.AccessAll() {
		if i.Role == ui.RoleSwitch && i.Name == "Accessories 1" {
			t.Error("the router's plug has a switch")
		}
	}
	s.press("PC, 0.44 today, 65.5 month")
	s.want("2.33 A") // beside its chart
	s.press("Back, PC power")
	s.press("PC")
	s.press("Cut")
	if c := s.last(); c.id != "power-pc" || *c.change.On || !c.confirmed {
		t.Errorf("cutting sent %+v", c)
	}
	s.want("Off")
}

func TestDay(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.press("8:30 PM Dinner")
	s.want("Year end party")
	s.press("Add task")
	s.Type("<b>Milk")
	s.press("Add")
	if c := s.last(); c.id != "tasks" || *c.change.Add != "<b>Milk" {
		t.Errorf("adding sent %+v", c)
	}
	s.want("<b>Milk")
	s.press("<b>Milk")
	if c := s.last(); c.change.Done == nil || c.change.Done.ID != "new" || !c.change.Done.Done {
		t.Errorf("ticking sent %+v", c)
	}
	s.want("Undo")

	s.press("24 December")
	s.want("Dentist")
	s.wantNot("Dinner")
	s.press("25 December")
	s.want("Nothing planned")
	s.press("Later month")
	s.want("January 2027")
	s.picture("day-january")
	s.press("Earlier month")
	s.press("Earlier month")
	s.want("November 2026")
	s.host.broken = errors.New("no answer")
	s.press("Earlier month")
	s.want("No answer")
}

func TestMusic(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.press("Pause")
	if c := s.last(); c.id != "spotify" || *c.change.Play {
		t.Errorf("pause sent %+v", c)
	}
	s.press("Play")
	s.press("Night Drive, Sample Artist")
	s.want("Sample Album")
	s.drag(s.at("Volume", 0.5, 0.5), 57, 0)
	if v := s.says("Volume"); v < "50%" || v > "68%" {
		t.Errorf("a drag of the volume from 40%% led to %s", v)
	}
	s.tap(s.at("Volume", 0.8, 0.5))
	s.wantValue("Volume", "80%")
	s.drag(s.at("Volume", 0.5, 0.5), 0, 40)
	s.wantValue("Volume", "80%")
	s.tap(s.at("Position", 0.5, 0.6))
	if c := s.last(); c.change.Seek == nil || *c.change.Seek != 121 {
		t.Errorf("a tap in the middle of the song sent %+v", c)
	}
	was := s.says("Position")
	s.Advance(5 * time.Second)
	if now := s.says("Position"); now == was {
		t.Errorf("the position stands still at %s", now)
	}
	s.press("PC")
	if c := s.last(); c.change.Device == nil || *c.change.Device != "b" {
		t.Errorf("another device sent %+v", c)
	}
}

func TestRoomPage(t *testing.T) {
	s := start(t, "fan-in-room", phoneW, phoneH)
	s.press("Clean air 5")
	s.press("Quiet")
	if c := s.last(); c.id != "purifier" || *c.change.Mode != "quiet" {
		t.Errorf("Quiet sent %+v", c)
	}
	s.press("Fan")
	if c := s.last(); c.id != "fan" || *c.change.On {
		t.Errorf("the fan's button sent %+v", c)
	}
	s.picture("room-with-fan")
}

func TestTroublePages(t *testing.T) {
	s := start(t, "two-troubles", phoneW, phoneH)
	s.press("Air is poor, and 1 more")
	s.want("fan at full speed")
	s.want("PC plug")
	s.press("PC plug, no answer")
	s.want("No answer")

	s = start(t, "silent-lamp", phoneW, phoneH)
	s.press("Main, more")
	s.want("No answer since 3:40 PM")
	s.picture("light-silent")

	s = start(t, "signed-out", phoneW, phoneH)
	s.wantNot("Dinner")
	s.press("Google signed out, sign in again")
	s.press("Sign in")
	if s.host.signIn != "spotify" && s.host.signIn != "google" {
		t.Errorf("Sign in opened %q", s.host.signIn)
	}
	s.picture("accounts-signed-out")

	s = start(t, "old-forecast", phoneW, phoneH)
	s.press("Wed 23 Dec No forecast")
	s.want("No forecast since 2:10 PM")
}

func TestNoConnection(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.open(place{page: "power"})
	s.app.SetLink(Lost)
	s.settle()
	s.want("No connection")
	s.want("is Tailscale on?")
	for _, old := range []string{"679", "26.5", "45%", "60%", "Dinner", "Night Drive", "21°"} {
		s.wantNot(old)
	}
	if !s.find("Main").Disabled || !s.find("Evening").Disabled {
		t.Error("lamps and moods still take touches")
	}
	s.picture("no-connection")
	n := len(s.host.sent)
	s.tap(ui.Point{X: 70, Y: 720})
	if len(s.host.sent) != n {
		t.Error("a lamp was switched without a connection")
	}
	s.show()
	s.want("Dinner")
}

func TestShortcutOfTheIcon(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.app.Mood("film")
	s.app.Mood("nonsense")
	s.settle()
	if len(s.host.sent) != 1 || s.last().id != "film" {
		t.Errorf("the shortcut sent %+v", s.host.sent)
	}
}

func TestBack(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.press("Wed 23 Dec No rain, low 17°")
	if s.host.opened != 1 {
		t.Error("an open page was not reported")
	}
	s.app.Back(0)
	s.settle()
	s.want("Dinner")
	if s.host.opened != 0 {
		t.Error("the closed page was not reported")
	}
}

func TestSidewaysOnWhitesAndColours(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.press("Main, more")
	color := func() home.Color { return *s.host.world.Get("light-main").State.Color }
	s.drag(s.at("White, warm to cool", 0.3, 0.5), 120, 0)
	if c := color(); !c.White || c.Warmth < 0.65 {
		t.Errorf("120 px sideways on the whites led to %+v", c)
	}
	s.drag(s.at("Colour", 0.3, 0.5), 120, 0)
	if c := color(); c.White {
		t.Errorf("sideways on the colours led to %+v", c)
	} else if x, _ := look.FieldPlace(c.RGB); x < 0.5 {
		t.Errorf("the finger stopped at %.2f", x)
	}
}

// A lamp that only dims is no part of the colours of its group.
func TestColourSkipsPlainLamp(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	neon := s.host.world.Get("light-mood-neon")
	neon.Caps.Color, neon.State.Color = false, nil
	s.push()
	s.press("Mood, more")
	s.host.sent = nil
	s.tap(s.at("Colour", 0.3, 0.5))
	for _, c := range s.host.sent {
		if c.id == "light-mood-neon" {
			t.Errorf("the plain lamp was asked for %+v", c.change)
		}
	}
	if len(s.host.sent) == 0 {
		t.Error("nothing was sent")
	}
}

// The control under a finger may go away. The truth returns then.
func TestFingerOnWhatGoesAway(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	p := s.at("Main", 0.5, 0.6)
	s.FingerDown(p)
	s.FingerMove(ui.Point{X: p.X, Y: p.Y - 20})
	s.FingerMove(ui.Point{X: p.X, Y: p.Y - 60})
	s.Resize(780, 360)
	s.settle()
	s.host.world.Get("light-main").State.Settings = home.Settings{On: new(false)}
	s.push()
	s.settle()
	s.wantValue("Main", "Off")
}

func TestQuestionGoesWithThePlug(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.open(place{page: "power"})
	s.press("PC")
	s.want("Cut power?")
	plug := s.host.world.Get("power-pc")
	for _, on := range []bool{false, true} {
		plug.State.On = &on
		s.push()
		s.settle()
	}
	s.wantNot("Cut power?")
}

func TestTaskThatIsNotTaken(t *testing.T) {
	s := start(t, "evening", 1180, 760)
	s.open(place{page: "day"})
	s.host.refuse = errors.New("no answer")
	s.press("Add task")
	s.Type("Water the plants")
	s.Key(0, ui.KeyEnter)
	s.settle()
	s.want("The task was not added")
	if got := s.app.pages.draft.Peek(); got != "Water the plants" {
		t.Errorf("the text became %q", got)
	}
	s.host.refuse = nil
	s.Click("Add a task")
	s.Key(0, ui.KeyEnter)
	s.sync()
	s.want("Water the plants")
	s.wantNot("The task was not added")
}

func TestDateOfAMonthThatDidNotCome(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.host.broken = errors.New("no answer")
	s.open(place{page: "day"})
	s.press("30 December")
	s.wantNot("Nothing planned")
}

func TestAddTaskWhileADateIsChosen(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.open(place{page: "day"})
	s.press("30 December")
	s.press("Add task")
	s.Type("Water the plants")
	s.Key(0, ui.KeyEnter)
	s.sync()
	if c := s.last(); c.change.Add == nil || *c.change.Add != "Water the plants" {
		t.Errorf("it sent %+v", c)
	}
}
