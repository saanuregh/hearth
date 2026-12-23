package ui

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
	"github.com/saanuregh/hearth/internal/view"
	"github.com/saanuregh/hearth/internal/view/viewtest"
)

type sent struct {
	id        string
	change    home.Change
	confirmed bool
	done      func(error)
}

// outside is the Host of the tests. It answers at once, but keeps the replies to changes when slow is set.
type outside struct {
	histories int // times the graphs were asked for
	charts    int
	hold      func(done func(*view.Chart, error)) // keeps the answer to a chart back
	world     *viewtest.World
	sent      []sent
	slow      bool
	signIn    string
	chosen    *string
	opened    int
	resting   bool
	top       look.RGB
	broken    error // for months
	refuse    error // for changes
	noGraphs  error
}

func (o *outside) Send(id string, c home.Change, confirmed bool, done func(error)) {
	o.sent = append(o.sent, sent{id, c, confirmed, done})
	if o.refuse != nil {
		done(o.refuse)
		return
	}
	if !o.slow {
		o.apply(id, c)
		done(nil)
	}
}

// apply does to the sample home what the hub would do.
func (o *outside) apply(id string, c home.Change) {
	w := o.world
	set := func(id string, s home.Settings) {
		t := w.Get(id)
		t.State.Settings = t.Caps.Keep(s).Over(t.State.Settings)
	}
	for _, m := range w.Screen.Moods {
		if m.ID == id || id == "off" {
			for _, lamp := range []string{"light-main", "light-mood-bar", "light-mood-neon"} {
				s, named := m.Sets[lamp]
				if !named || id == "off" {
					s = home.Settings{On: new(false)}
				}
				set(lamp, s)
			}
			return
		}
	}
	for _, r := range w.Screen.Rows {
		if r.ID == id && r.Group {
			for _, t := range r.Things {
				set(t, c.Settings.Implied())
			}
			return
		}
	}
	for _, r := range w.Rooms {
		if r.ID == id {
			for i := range w.Things {
				if t := &w.Things[i]; t.Room == id && t.Caps.Class == home.Light {
					set(t.ID, c.Settings.Implied())
				}
			}
			return
		}
	}
	t := w.Get(id)
	if !c.Settings.Empty() {
		set(id, c.Settings.Implied())
	}
	if m := t.State.Media; m != nil {
		m.At = w.Now
		if c.Play != nil {
			m.Playing = *c.Play
		}
		if c.Volume != nil {
			m.Volume = c.Volume
		}
		if c.Seek != nil {
			m.Position = *c.Seek
		}
	}
	if c.Done != nil {
		for i := range t.State.Tasks {
			if t.State.Tasks[i].ID == c.Done.ID {
				t.State.Tasks[i].Done = c.Done.Done
			}
		}
	}
	if c.Add != nil {
		t.State.Tasks = append([]home.Task{{ID: "new", Title: *c.Add}}, t.State.Tasks...)
	}
}

func (o *outside) Month(month string, done func(*view.MonthDays, error)) {
	at, _ := time.Parse(monthForm, month)
	m := view.BuildMonth(&o.world.Snapshot, o.world.Thing("calendar").State.Agenda, at, o.world.Now)
	done(&m, o.broken)
}

func (o *outside) History(done func(*view.History, error)) {
	o.histories++
	h := home.History{Until: o.world.Now, Since: o.world.Now.Add(-24 * time.Hour)}
	for i := range 3 {
		line := make([]*float64, 1440)
		for j := range line {
			line[j] = new(20 + 3*math.Sin(float64(j)/90+float64(i)) + math.Sin(float64(j)/25))
		}
		h.Lines = append(h.Lines, line)
	}
	v := view.BuildHistory(&o.world.Snapshot, &o.world.Screen, h)
	if o.noGraphs != nil {
		done(nil, o.noGraphs)
		return
	}
	done(&v, nil)
}

func (o *outside) Chart(name string, span home.Span, from string, done func(*view.Chart, error)) {
	o.charts++
	if o.hold != nil {
		o.hold(done)
		return
	}
	at := o.world.Now
	if from != "" {
		at, _ = time.ParseInLocation(time.DateOnly+" 15", from+" 12", at.Location())
	}
	v := view.BuildChart(&o.world.Snapshot, name, o.world.Chart(name, span, at))
	done(&v, o.broken)
}

func (o *outside) Art(id string, done func(image.Image, error)) {
	img := image.NewRGBA(image.Rect(0, 0, 96, 96))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	for y := range 96 {
		for x := range 96 {
			c := color.RGBA{38, 54, 90, 255}
			if y > 56 {
				c = color.RGBA{16, 28, 48, 255}
			}
			if math.Hypot(float64(x)-65, float64(y)-31) < 16 {
				c = color.RGBA{239, 182, 124, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	done(img, nil)
}

func (o *outside) SignIn(account string) { o.signIn = account }
func (o *outside) Choose(screen string)  { o.chosen = &screen }
func (o *outside) Opened(layers int)     { o.opened = layers }
func (o *outside) Tint(top look.RGB)     { o.top = top }
func (o *outside) Resting(is bool)       { o.resting = is }

// screen is the app under test in a window without a display.
type screen struct {
	*ui.Tester
	t    *testing.T
	app  *App
	host *outside
}

const phoneW, phoneH = 360, 780

func start(t *testing.T, situation string, w, h float32) *screen {
	t.Helper()
	s := unanswered(t, situation, w, h)
	s.show()
	return s
}

// unanswered is the app before the hub's first word.
func unanswered(t *testing.T, situation string, w, h float32) *screen {
	t.Helper()
	if err := Fonts(); err != nil {
		t.Fatal(err)
	}
	host := &outside{world: viewtest.Situation(situation)}
	app := New(host, nil)
	s := &screen{t: t, app: app, host: host}
	s.Tester = ui.NewTesterWith(app.View, w, h, ui.TesterOptions{Now: host.world.Now, Dark: true})
	return s
}

// show sends the present world to the screens and lets them come to rest.
func (s *screen) show() {
	v := view.Build(&s.host.world.Snapshot, &s.host.world.Screen, s.host.world.Now)
	s.app.Show(&v)
	s.settle()
}

func (s *screen) settle() {
	for range 3 {
		s.Advance(400 * time.Millisecond)
	}
}

func (s *screen) open(p place) {
	s.t.Helper()
	s.app.open(p)
	s.settle()
}

// picture keeps an image of the screen when HEARTH_PICTURES names a folder.
func (s *screen) picture(name string) {
	s.t.Helper()
	dir := os.Getenv("HEARTH_PICTURES")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		s.t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, s.Image()); err != nil {
		s.t.Fatal(err)
	}
}

var pagesShown = []place{{page: "light", row: "mood"}, {page: "light", row: "light-main"}, {page: "room"}, {page: "power"}, {page: "day"}, {page: "weather"}, {page: "music"}, {page: "accounts"}, {page: "trouble"}, {page: "devices"}, {page: "screens"}}

func TestPictures(t *testing.T) {
	for _, name := range viewtest.Names() {
		s := start(t, name, phoneW, phoneH)
		s.picture("home-" + name)
	}
	s := start(t, "evening", phoneW, phoneH)
	for _, p := range pagesShown {
		s.open(p)
		s.picture("page-" + p.page + p.row)
	}
	for _, name := range []string{"rooms", "bedroom-screen"} {
		s = start(t, name, phoneW, phoneH)
		for _, p := range []place{{page: "devices"}, {page: "screens"}, {page: "room"}, {page: "light", row: "bed-main"}, {page: "light", row: "bedroom"}} {
			s.open(p)
			s.picture(name + "-" + p.page + p.row)
		}
	}
	s = start(t, "kiosk", phoneW, phoneH)
	for _, p := range pagesShown {
		s.open(p)
		s.picture("kiosk-" + p.page + p.row)
	}
	s = start(t, "rooms", 1180, 760)
	s.open(place{page: "devices"})
	s.picture("wide-rooms")
	s = start(t, "evening", 1180, 760)
	s.picture("wide")
	s.open(place{page: "room"})
	s.picture("wide-room")
}

// The sky comes with the first view and not a moment later, also after the connection was lost.
func TestSkyComesWithTheView(t *testing.T) {
	s := unanswered(t, "evening", phoneW, phoneH)
	top := func() color.Color {
		s.Advance(20 * time.Millisecond)
		return s.Image().At(2, 2)
	}
	if got, want := top(), color.Color(color.RGBA{look.Night.R, look.Night.G, look.Night.B, 255}); got != want {
		t.Errorf("before the first view the sky is %v, not the page's own %v", got, want)
	}
	v := view.Build(&s.host.world.Snapshot, &s.host.world.Screen, s.host.world.Now)
	s.app.Show(&v)
	first := top()
	s.settle()
	sky := top()
	if first != sky {
		t.Errorf("the sky begins as %v and becomes %v", first, sky)
	}
	s.app.SetLink(Lost)
	if got := top(); got == sky {
		t.Error("without a connection the sky stays")
	}
	s.app.Show(&v)
	if got := top(); got != sky {
		t.Errorf("the sky returns as %v, not %v", got, sky)
	}
}

// A quick start goes from dark to the home. Only a slow one says that it is connecting.
func TestQuickStartSaysNothing(t *testing.T) {
	empty := func(s *screen) bool {
		img := s.Image()
		for y := range img.Bounds().Dy() {
			for x := range img.Bounds().Dx() {
				if img.At(x, y) != img.At(0, 0) {
					return false
				}
			}
		}
		return true
	}
	for _, wide := range []float32{phoneW, 1180} {
		s := unanswered(t, "evening", wide, 780)
		for range 4 {
			s.Advance(100 * time.Millisecond)
			if !empty(s) {
				t.Fatalf("%.0f wide: something shows before the home", wide)
			}
		}
		v := view.Build(&s.host.world.Snapshot, &s.host.world.Screen, s.host.world.Now)
		s.app.Show(&v)
		s.Advance(20 * time.Millisecond)
		s.want("26.5°")

		s = unanswered(t, "evening", wide, 780)
		s.settle()
		s.want("Connecting")
		s = unanswered(t, "evening", wide, 780)
		s.app.SetLink(Lost)
		s.Advance(20 * time.Millisecond)
		s.want("No connection")
	}
}
