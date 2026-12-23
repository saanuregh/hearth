package view_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/view"
	"github.com/saanuregh/hearth/internal/view/viewtest"
)

func rowsOf(c view.Chart) (out []string) {
	for _, r := range c.Rows {
		out = append(out, strings.TrimSpace(r.Left+": "+r.Right+" "+string(r.Opens)))
	}
	return out
}

func wantText(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s is %q, want %q", what, got, want)
	}
}

func TestChartWords(t *testing.T) {
	w := viewtest.Evening()
	chart := func(name string, span home.Span, at time.Time) view.Chart {
		return view.BuildChart(&w.Snapshot, name, w.Chart(name, span, at))
	}
	for _, c := range []struct {
		name                         string
		span                         home.Span
		at                           time.Time
		title, of, period, row, when string
		shape                        view.Shape
		earlier, later               string
	}{
		{"purifier.temperature", home.SpanDay, w.Now, "Purifier temperature", "now", "Today", "Average", "7:40 PM", view.ShapeLine, "2026-12-22", ""},
		{"purifier.pm25", home.SpanDay, midnight(22), "Purifier dust", "average, µg/m³", "Yesterday", "Day before", "11:55 PM", view.ShapeLine, "2026-12-21", "2026-12-23"},
		{"purifier.humidity", home.SpanWeek, midnight(15), "Purifier humidity", "average", "13 to 19 Dec", "Week before", "Sat 19, 11 PM", view.ShapeLine, "2026-12-12", "2026-12-20"},
		{"weather.temperature", home.SpanMonth, w.Now, "Outside temperature", "average", "December 2026", "1 to 23 Nov", "Wed 23 Dec", view.ShapeLine, "2026-11-30", ""},
		{"power", home.SpanDay, w.Now, "Power history", "today", "Today", "Yesterday", "7:40 PM", view.ShapeLine, "2026-12-22", ""},
		{"power-pc.power", home.SpanMonth, w.Now, "PC power", "so far", "December 2026", "1 to 23 Nov", "Wed 23 Dec", view.ShapeBars, "2026-11-30", ""},
		{"power", home.SpanYear, w.Now, "Power history", "so far", "2026", "PC", "December", view.ShapeBars, "2025-12-31", ""},
		{"power", home.SpanYear, midnight(-400), "Power history", "in all", "2025", "Outlet", "December", view.ShapeBars, "", "2026-01-01"},
		{"light-main.on", home.SpanDay, w.Now, "Main on and off", "on today", "Today", "Yesterday", "7:40 PM", view.ShapeLamp, "2026-12-22", ""},
		{"power-pc.on", home.SpanDay, w.Now, "PC on and off", "on today", "Today", "Yesterday", "7:40 PM", view.ShapeStrip, "2026-12-22", ""},
		{"light-main.on", home.SpanWeek, w.Now, "Main on and off", "on so far", "This week", "Last week, to Wed", "Wed 23 Dec", view.ShapeBars, "2026-12-19", ""},
	} {
		got := chart(c.name, c.span, c.at)
		at := fmt.Sprintf("%s over the %s of %s: ", c.name, c.span, c.at.Format("2 Jan"))
		wantText(t, at+"the title", got.Title, c.title)
		wantText(t, at+"the figure's name", got.Of, c.of)
		wantText(t, at+"the period", got.Period, c.period)
		wantText(t, at+"the shape", string(got.Shape), string(c.shape))
		wantText(t, at+"the time before", got.Earlier, c.earlier)
		wantText(t, at+"the time after", got.Later, c.later)
		if c.row != "Outlet" {
			wantText(t, at+"the first row", got.Rows[0].Left, c.row)
		}
		wantText(t, at+"the last moment", got.Moments[len(got.Moments)-1].When, c.when)
		if len(got.Moments) > got.Parts || got.Parts == 0 || len(got.Marks) < 3 {
			t.Errorf("%s%d moments, %d parts, %d marks", at, len(got.Moments), got.Parts, len(got.Marks))
		}
		for _, line := range [][]*float64{got.Values, got.Lows, got.Highs, got.Before} {
			for _, v := range line {
				if v != nil && (*v < 0 || *v > 1) {
					t.Fatalf("%sthe point %v is outside", at, *v)
				}
			}
		}
	}
}

func TestChartOfALamp(t *testing.T) {
	w := viewtest.Evening()
	c := view.BuildChart(&w.Snapshot, "light-main.on", w.Chart("light-main.on", home.SpanDay, w.Now))
	wantText(t, "the figure", c.Figure, "2 h 32")
	wantText(t, "since when", c.More, "on since 6:10 PM")
	want := "[Yesterday: 6 h 24 on 6:10 PM: 45% 1:30 PM: Off 12:00 PM: No answer 8:00 AM: Off 7:00 AM: 60%]"
	if got := fmt.Sprint(rowsOf(c)); got != want {
		t.Errorf("the rows are %s, want %s", got, want)
	}
	last := c.Blocks[len(c.Blocks)-1]
	if last.Level != 0.45 || last.Color != viewtest.Warm.Seen().String() || last.To > 0.83 || last.To < 0.82 {
		t.Errorf("now it is %+v", last)
	}
	for _, m := range c.Moments {
		switch {
		case m.When == "12:45 PM" && m.Figure != "–", m.When == "7:30 AM" && m.Figure != "60%", m.When == "3:00 AM" && m.Figure != "Off":
			t.Errorf("at %s it says %q", m.When, m.Figure)
		}
	}
}

func TestChartSplitsThePower(t *testing.T) {
	w := viewtest.Evening()
	c := view.BuildChart(&w.Snapshot, "power", w.Chart("power", home.SpanYear, w.Now))
	rows := rowsOf(c)
	if len(rows) != 4 || !strings.HasPrefix(rows[0], "PC: ") || !strings.HasSuffix(rows[0], " chart/power-pc.power") {
		t.Errorf("the plugs are %q", rows)
	}
	if !strings.HasPrefix(rows[2], "old-plug: ") || strings.Contains(rows[2], "chart/") {
		t.Errorf("a plug that is gone shows as %q", rows[2])
	}
}

// A span that Hearth knows only a part of is not what another is compared with.
func TestChartComparesWholeSpans(t *testing.T) {
	w := viewtest.Evening()
	for _, span := range []home.Span{home.SpanDay, home.SpanWeek, home.SpanMonth, home.SpanYear} {
		for _, first := range []struct {
			piece home.Piece
			whole bool
		}{{home.Piece{Known: 400 * 24 * 3600}, true}, {home.Piece{Gap: true}, true}, {home.Piece{}, false}, {home.Piece{Known: 1}, false}} {
			c := w.Chart("power-pc.power", span, w.Now)
			c.Before[0] = first.piece
			got := view.BuildChart(&w.Snapshot, "power-pc.power", c)
			past := 0
			for _, r := range got.Rows {
				if r.Past {
					past++
				}
			}
			if (past == 1) != first.whole {
				t.Errorf("a %s after one that begins with %+v has %d comparisons", span, first.piece, past)
			}
			if !first.whole && got.Moments[0].Before != "" {
				t.Errorf("a %s compares its first piece with %q", span, got.Moments[0].Before)
			}
		}
	}
}

// What is missing is said, and what is not known is no zero.
func TestChartWithGaps(t *testing.T) {
	w := viewtest.Evening()
	c := home.Chart{
		Span: home.SpanMonth, From: midnight(-22), To: midnight(1), Now: w.Now, Began: midnight(-2), // from 28 November
		Bounds: []time.Time{midnight(-22), midnight(-1), midnight(1)},
		Pieces: []home.Piece{{}, {Known: 3600, Gain: 12, Gap: true}}, Before: []home.Piece{{}, {}},
		Whole: home.Piece{Known: 3600, Gain: 12, Gap: true},
	}
	got := view.BuildChart(&w.Snapshot, "power-pc.power", c)
	wantText(t, "the figure", got.Figure, "12.0+ kWh")
	wantText(t, "a day", got.More, "4.0 a day")
	if got.Values[0] != nil || got.Moments[0].Figure != "–" || got.Earlier != "" {
		t.Errorf("a time before the history: %+v", got)
	}
	c.Pieces, c.Whole = []home.Piece{{}, {}}, home.Piece{}
	if got := view.BuildChart(&w.Snapshot, "power-pc.power", c); got.Notice == nil || got.Figure != "–" {
		t.Errorf("without anything it says %+v", got)
	}
}

func TestWhatOpensAChart(t *testing.T) {
	w := viewtest.Situation("rooms")
	w.Get("bed-heater").Private = true
	v := build(w)
	opens := map[string]view.Opens{}
	for _, p := range v.Devices {
		for _, d := range p.Things {
			opens[d.ID] = d.Opens
		}
	}
	for id, want := range map[string]view.Opens{
		"power-pc": "chart/power-pc.power", "kettle": "chart/kettle.on", "bed-air": "chart/bed-air.temperature",
		"bed-main": "light/bed-main", "purifier": "room", "bed-heater": "",
	} {
		if opens[id] != want {
			t.Errorf("%s opens %q, want %q", id, opens[id], want)
		}
	}
	if v.Light["bed-main"].History != "chart/bed-main.on" || v.Light["living"].History != "" || v.Weather.Opens != "chart/weather.temperature" {
		t.Errorf("the lamp has %q, the group %q, the weather %q", v.Light["bed-main"].History, v.Light["living"].History, v.Weather.Opens)
	}
	if v.Room.Graphs[0].Opens != "chart/purifier.temperature" || v.Power.Plugs[0].Opens != "chart/power-pc.power" {
		t.Errorf("the graph has %q, the plug %q", v.Room.Graphs[0].Opens, v.Power.Plugs[0].Opens)
	}
}

func TestChartOfWhatDoesNotAnswer(t *testing.T) {
	w := viewtest.Evening()
	w.Get("light-main").Condition = home.Silent
	c := w.Chart("light-main.on", home.SpanDay, w.Now)
	c.Lit = c.Lit[:len(c.Lit)-1]
	wantText(t, "a silent lamp", view.BuildChart(&w.Snapshot, "light-main.on", c).More, "no answer")
	total := w.Chart("power", home.SpanDay, w.Now)
	total.Pieces[0].Gap, total.Pieces[0].Mean = true, 50
	wantText(t, "a total without one plug", view.BuildChart(&w.Snapshot, "power", total).Moments[0].Figure, "50+ W")
	w.Get("power-pc").Private = true
	wantText(t, "a plug that is not recorded", build(w).Power.Plugs[0].Energy, "On")
}

// Yesterday has its own length, also when nothing is known of its morning.
func TestStripOfTheDayBefore(t *testing.T) {
	w := viewtest.Evening()
	c := w.Chart("power-pc.on", home.SpanDay, w.Now)
	c.LitBefore = []home.Lit{{From: midnight(23).Add(-30 * time.Minute), To: midnight(23), On: true}}
	if past := view.BuildChart(&w.Snapshot, "power-pc.on", c).Past; len(past) != 1 || past[0].From < 0.97 || past[0].To != 1 {
		t.Errorf("half an hour is %+v", past)
	}
}

func TestUnsavedHistoryNeedsAttention(t *testing.T) {
	v := build(viewtest.Situation("unsaved"))
	if len(v.Trouble) != 1 || say(&v.Trouble[0]) != "History: is not being saved" {
		t.Errorf("the trouble is %+v", v.Trouble)
	}
}
