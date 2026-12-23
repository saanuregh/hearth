package ui

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/view"
)

func TestChartOfASensor(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.press("Room, 62% 26.5°")
	s.press("Temperature, 26.5°")
	for _, text := range []string{"Purifier temperature", "26.5°", "now", "Today", "noon", "Yesterday"} {
		s.want(text)
	}
	// A finger reads a moment, and lets go of it.
	at := s.at("Chart", 0.55, 0.5)
	s.FingerDown(at)
	s.Advance(100 * time.Millisecond)
	s.want("1:10 PM")
	s.wantNot("now")
	s.FingerMove(ui.Point{X: at.X + 1000, Y: at.Y})
	s.Advance(100 * time.Millisecond)
	s.want("7:40 PM") // nothing comes after now
	s.FingerUp(at)
	s.settle()
	s.want("now")

	s.press("Earlier")
	s.want("Yesterday")
	s.want("average")
	s.press("Month")
	s.want("December 2026")
	s.wantNot("average on")
	s.press("Earlier")
	s.want("November 2026")
	s.press("Later")
	s.want("December 2026")
	if c := s.app.pages.chart; c.from != "" {
		t.Errorf("back at the present it stays on %s", c.from)
	}
	s.press("Year")
	s.want("2026")

	// From one reading to the next the span stays, and the title leads back past both.
	s.press("Humidity, 62%, chart")
	s.want("Purifier humidity")
	if c := s.app.pages.chart; c.span != home.SpanYear {
		t.Errorf("the span became %s", c.span)
	}
	s.press("Back, Purifier humidity")
	s.want("Room")
	s.press("Back, Room")
	s.want("Dinner")
}

func TestChartOfAllPower(t *testing.T) {
	s := start(t, "evening", phoneW, 1200)
	s.press("Power 679 W")
	s.press("Energy by month")
	s.want("so far")
	s.want("2026")
	s.tap(s.at("Chart", 0.375, 0.5)) // a tap reads only while it lasts
	s.want("so far")
	s.press("PC, " + s.rowRight("PC") + ", chart")
	s.want("PC")
	s.press("Day")
	s.want("525 W now")
	s.press("Back, PC power")
	s.want("679 W")
}

// rowRight is what a row of the open chart says.
func (s *screen) rowRight(left string) string {
	s.t.Helper()
	for _, r := range s.app.pages.chart.shown.Peek().Rows {
		if r.Left == left {
			return r.Right
		}
	}
	s.t.Fatalf("there is no row %q", left)
	return ""
}

func TestChartOfALamp(t *testing.T) {
	s := start(t, "evening", phoneW, 1200)
	s.open(place{page: "light", row: "light-main"})
	s.press("History")
	s.want("Main")
	s.want("on today")
	s.want("on since 6:10 PM")
	s.press("Back, Main on and off")
	s.want("Fade out")
}

func TestChartWithKeysAndMouse(t *testing.T) {
	s := start(t, "evening", 1180, 760)
	s.app.openChart("purifier.temperature", "", home.SpanDay)
	s.settle()
	s.MoveTo(s.at("Chart", 0.55, 0.5))
	s.Advance(100 * time.Millisecond)
	s.want("1:10 PM")
	s.MoveTo(ui.Point{X: 5, Y: 5})
	s.Advance(100 * time.Millisecond)
	s.wantNot("1:10 PM")
	for range 60 {
		if s.find("Chart").Focused {
			break
		}
		s.Key(0, ui.KeyTab)
	}
	s.Key(0, ui.KeyLeft)
	s.Key(0, ui.KeyLeft)
	s.want("7:35 PM")
	s.Key(0, ui.KeyEscape)
	s.settle()
	s.want("Dinner")
}

// While the hub does not answer the last chart stays, and says so. A late answer to an old question is dropped.
func TestChartThatDoesNotCome(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.host.broken = errors.New("no answer")
	s.app.openChart("purifier.temperature", "", home.SpanDay)
	s.settle()
	s.want("The chart did not come. Hearth asks again in a minute.")
	s.host.broken = nil
	s.Advance(time.Minute)
	s.settle()
	s.want("26.5°")
	s.host.broken = errors.New("no answer")
	s.press("Month")
	s.want("No answer")
	s.want("26.5°")
	s.press("Back, Purifier temperature")
	s.host.broken = nil
	s.host.hold = func(func(*view.Chart, error)) {}
	s.app.openChart("purifier.temperature", "", home.SpanDay)
	s.settle()
	s.wantNot("The chart did not come. Hearth asks again in a minute.") // that was another time
	s.host.hold = nil
	s.Advance(time.Minute)
	s.settle()

	var late func(*view.Chart, error)
	s.host.hold = func(done func(*view.Chart, error)) { late = done }
	s.press("Week")
	s.host.hold = nil
	s.press("Year")
	s.want("2026")
	old := view.BuildChart(&s.host.world.Snapshot, "purifier.temperature", s.host.world.Chart("purifier.temperature", home.SpanWeek, s.host.world.Now))
	late(&old, nil)
	s.settle()
	s.wantNot("This week")
}

func TestChartIsLoadedEachMinute(t *testing.T) {
	s := start(t, "evening", phoneW, phoneH)
	s.app.openChart("purifier.temperature", "", home.SpanDay)
	s.settle()
	s.host.charts = 0
	s.Advance(3*time.Minute + time.Second)
	if n := s.host.charts; n != 3 {
		t.Errorf("in three minutes it was asked for %d times", n)
	}
	s.press("Back, Purifier temperature")
	s.host.charts = 0
	s.Advance(3 * time.Minute)
	if n := s.host.charts; n != 0 {
		t.Errorf("a closed chart was asked for %d times", n)
	}
}

func TestChartPictures(t *testing.T) {
	charts := map[string]struct {
		name string
		span home.Span
	}{
		"sensor-day": {"purifier.temperature", home.SpanDay}, "sensor-week": {"purifier.humidity", home.SpanWeek}, "sensor-month": {"purifier.temperature", home.SpanMonth},
		"sensor-year": {"purifier.pm25", home.SpanYear}, "plug-day": {"power-pc.power", home.SpanDay}, "plug-week": {"power-pc.power", home.SpanWeek},
		"plug-month": {"power-pc.power", home.SpanMonth}, "power-year": {"power", home.SpanYear}, "power-day": {"power", home.SpanDay},
		"lamp-day": {"light-main.on", home.SpanDay}, "lamp-week": {"light-main.on", home.SpanWeek}, "switch-day": {"power-pc.on", home.SpanDay},
	}
	for picture, c := range charts {
		s := start(t, "evening", phoneW, phoneH)
		s.app.openChart(c.name, "", c.span)
		s.settle()
		s.picture("chart-" + picture)
		if picture == "sensor-day" || picture == "power-year" {
			s.FingerDown(s.at("Chart", 0.4, 0.5))
			s.Advance(200 * time.Millisecond)
			s.picture("chart-" + picture + "-touched")
		}
	}
	s := start(t, "evening", 1180, 760)
	s.app.openChart("purifier.temperature", "", home.SpanMonth)
	s.settle()
	s.picture("chart-wide")
}
