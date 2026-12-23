package ui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/view"
)

func TestDevicesPage(t *testing.T) {
	s := start(t, "rooms", phoneW, phoneH)
	s.press("Living room 26.5°")
	s.want("Sensors")
	s.press("All devices")
	for _, text := range []string{"Bedroom", "Kitchen", "19.5°, 48%", "Counter"} {
		s.want(text)
	}
	s.press("Kettle")
	if c := s.last(); c.id != "kettle" || c.change.On == nil || !*c.change.On || c.confirmed {
		t.Errorf("the kettle got %+v", c)
	}

	s.press("Counter, 80%, more")
	if p := s.app.place.Peek(); p.row != "counter" {
		t.Fatalf("a lamp in no row opens %+v", p)
	}
	s.press("Back, Counter")
	s.want("Devices")
	s.press("Back, Devices")
	s.want("Filter 82% left") // each title leads to where one came from
}

func TestDevicesAskBeforeCutting(t *testing.T) {
	s := start(t, "rooms", phoneW, 1600)
	s.open(place{page: "devices"})
	n := len(s.host.sent)
	s.press("PC")
	s.want("Cut power?")
	s.want("Unsaved work is lost")
	s.press("PC")
	s.wantNot("Cut power?")
	s.press("PC")
	if len(s.host.sent) != n {
		t.Errorf("the question alone sent %+v", s.host.sent[n:])
	}
	s.press("Cut")
	if c := s.last(); c.id != "power-pc" || !c.confirmed || *c.change.On {
		t.Errorf("Cut sent %+v", c)
	}

	s.press("PC") // on again
	s.press("PC")
	s.want("Cut power?")
	s.host.world.Get("power-pc").State.On = new(false)
	s.show()
	s.host.world.Get("power-pc").State.On = new(true)
	s.show()
	s.wantNot("Cut power?")
}

func TestScreenWithoutNumbersLeadsToDevices(t *testing.T) {
	s := start(t, "bedroom-screen", phoneW, 1600)
	s.press("Devices 13")
	s.want("Reading")
	s.press("This screen, Bedroom")
	s.press("Whole home")
	if s.host.chosen == nil || *s.host.chosen != "" {
		t.Errorf("chosen %v", s.host.chosen)
	}
}

func TestOffIsForItsRoom(t *testing.T) {
	s := start(t, "bedroom-screen", 1180, 760)
	for name, act := range map[string]func(){"touch": func() { s.press("Off") }, "key 0": func() { s.Key(0, ui.Key0); s.sync() }} {
		act()
		if c := s.last(); c.id != "bedroom" || c.change.On == nil || *c.change.On {
			t.Errorf("%s sent %+v", name, c)
		}
	}
	s = start(t, "evening", phoneW, phoneH)
	s.press("Off")
	if c := s.last(); c.id != "off" || !*c.change.On {
		t.Errorf("Off for the whole home sent %+v", c)
	}
}

func TestUnknownScreenShowsNoLamps(t *testing.T) {
	for _, wide := range []float32{phoneW, 1180} {
		s := unanswered(t, "bedroom-screen", wide, 780)
		v := view.Choose(&s.host.world.Snapshot, s.host.world.Now)
		s.app.Show(&v)
		s.Advance(time.Second)
		s.want("Which screen?")
		s.wantNot("Main")
		s.wantNot("Off")
		s.press("Bedroom")
		if s.host.chosen == nil || *s.host.chosen != "bedroom" {
			t.Errorf("chosen %v", s.host.chosen)
		}
	}
}

func TestLampOfNoRowHasItsOwnLantern(t *testing.T) {
	s := start(t, "bedroom-screen", phoneW, phoneH)
	s.open(place{page: "light", row: "counter"})
	s.want("Counter")
	s.drag(s.at("Counter", 0.5, 0.5), 0, -40)
	if c := s.last(); c.id != "counter" || c.change.Level == nil || *c.change.Level <= 80 {
		t.Errorf("a drag on it sent %+v", c)
	}
	if lantern, palette := lampKey("counter", 0), s.app.lampOnPage("counter", s.app.view.Peek().Light["counter"], "counter"); lantern != palette {
		t.Errorf("its lantern and its palette hold %q and %q", lantern, palette)
	}
}

func TestIconsStayWithoutConnection(t *testing.T) {
	s := start(t, "rooms", phoneW, phoneH)
	s.app.SetLink(Lost)
	s.settle()
	if rows := s.app.rows(); len(rows) != 3 || rows[0].Icon != "sofa" || !rows[0].Dead {
		t.Errorf("without a connection the lamps are %+v", rows)
	}
}
