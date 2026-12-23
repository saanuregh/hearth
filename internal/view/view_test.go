package view_test

import (
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
	"github.com/saanuregh/hearth/internal/view"
	"github.com/saanuregh/hearth/internal/view/viewtest"
)

func build(w *viewtest.World) view.View { return view.Build(&w.Snapshot, &w.Screen, w.Now) }

func say(l *view.Line) string {
	if l == nil {
		return ""
	}
	text := l.Left + ": " + l.Right
	if l.End != "" {
		text += ", " + l.End
	}
	return text
}

func midnight(day int) time.Time { return viewtest.At(0, 0).AddDate(0, 0, day-23) }

func timed(title string, day, hour int) home.Event {
	start := midnight(day).Add(time.Duration(hour) * time.Hour)
	return home.Event{Title: title, Start: start, End: start.Add(time.Hour)}
}

func whole(title string, day int) home.Event {
	return home.Event{Title: title, Start: midnight(day), End: midnight(day + 1), AllDay: true}
}

func TestLines(t *testing.T) {
	agenda := func(events ...home.Event) func(*viewtest.World) {
		return func(w *viewtest.World) { w.Get("calendar").State.Agenda = events }
	}
	for name, c := range map[string]struct {
		change        func(*viewtest.World)
		second, third string
	}{
		"timed before all day": {agenda(whole("Holiday", 23), timed("Dentist", 24, 9)), "Tomorrow: Dentist, 9:00 AM", "Today: Holiday"},
		"only all day":         {agenda(whole("Holiday", 24), whole("Rent due", 30)), "Tomorrow: Holiday", "Wed 30: Rent due"},
		"beyond a week":        {agenda(timed("Party", 31, 20)), "7 days: Nothing planned", "Thu 31: Party, 8:00 PM"},
		"next month":           {agenda(timed("Dinner", 23, 20), timed("Flight", 35, 6)), "8:00 PM: Dinner", "Mon 4 Jan: Flight, 6:00 AM"},
		"just began": {func(w *viewtest.World) {
			agenda(timed("Call", 23, 19), timed("Dinner", 23, 20))(w)
			w.Now = viewtest.At(19, 9)
		}, "7:00 PM: Call", "8:00 PM: Dinner"},
		"began a while ago": {func(w *viewtest.World) {
			agenda(timed("Call", 23, 19), timed("Dinner", 23, 20))(w)
			w.Now = viewtest.At(19, 11)
		}, "8:00 PM: Dinner", ""},
		"all day today before tomorrow": {agenda(timed("Dinner", 23, 20), whole("Holiday", 23), timed("Dentist", 24, 9)), "8:00 PM: Dinner", "Today: Holiday"},
		"task due": {func(w *viewtest.World) {
			w.Get("tasks").State.Tasks = []home.Task{{ID: "a", Title: "A", Due: midnight(23)}, {ID: "b", Title: "B", Due: midnight(24)}, {ID: "c", Title: "C", Due: midnight(22), Done: true}}
		}, "8:30 PM: Dinner", "To do: 1 task today"},
		"filter runs out": {func(w *viewtest.World) {
			agenda(timed("Dinner", 23, 20), timed("Party", 31, 20))(w)
			w.Get("purifier").State.Readings[home.Filter] = 8
		}, "8:00 PM: Dinner", "Purifier: Filter 8% left"},
		"sign-in ends": {func(w *viewtest.World) {
			agenda(timed("Dinner", 23, 20))(w)
			w.Accounts[1].Ends = midnight(35)
		}, "8:00 PM: Dinner", "Spotify: Sign in again by 4 Jan"},
		"no calendar": {func(w *viewtest.World) { w.Things = append(w.Things[:0:0], w.Things[1:]...) }, "", ""},
		"24 hours":    {func(w *viewtest.World) { w.House.Clock24 = true }, "20:30: Dinner", "Tomorrow: Dentist, 09:00"},
	} {
		t.Run(name, func(t *testing.T) {
			w := viewtest.Evening()
			c.change(w)
			v := build(w)
			if got := say(v.Lines[1]); got != c.second {
				t.Errorf("second line %q, want %q", got, c.second)
			}
			if got := say(v.Lines[2]); got != c.third {
				t.Errorf("third line %q, want %q", got, c.third)
			}
		})
	}
}

func TestTrouble(t *testing.T) {
	w := viewtest.Situation("trouble")
	w.Get("purifier").State.Fault = "no filter"
	w.Get("purifier").State.Readings[home.FanSpeed] = 40
	w.Get("power-pc").Condition = home.Silent
	w.Get("power-accessories-2").Condition, w.Get("power-accessories-2").Problem = home.Silent, home.WrongKey
	w.Get("light-mood-neon").Condition = home.Silent
	w.Get("weather").Condition = home.Silent // says so in its own place
	for i := range w.Accounts {
		w.Accounts[i].SignedIn = false
	}
	w.Accounts[0].Ever = false
	v := build(w)
	var got []string
	for _, l := range v.Trouble {
		got = append(got, l.Left+" | "+l.Right+" | "+string(l.Opens))
	}
	want := []string{
		"Air is poor | 82 µg/m³ | room", "Purifier | no filter | room", "Accessories 2 plug | wrong key | power",
		"PC plug | no answer | power", "Neon | no answer | light/mood", "Google | sign in | accounts",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("trouble:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got := say(v.Lines[2]); got != "Air is poor: and 5 more" || v.Lines[2].Opens != view.OpensTrouble {
		t.Errorf("third line %q opens %q", got, v.Lines[2].Opens)
	}

	w = viewtest.Evening()
	w.Get("light-mood-bar").Condition, w.Get("light-mood-neon").Condition = home.Silent, home.Silent
	if v := build(w); len(v.Trouble) != 0 || v.Rows[1].Warn != "No answer" {
		t.Errorf("a group that is all silent says so itself: %+v %+v", v.Trouble, v.Rows[1])
	}
	w = viewtest.Evening()
	w.Get("purifier").Condition = home.Silent
	if v := build(w); say(v.Lines[2]) != "Purifier: no answer" || v.Numbers[0].Value != "–" || v.Numbers[1].Label != "Air" {
		t.Errorf("a silent purifier: %q %+v", say(v.Lines[2]), v.Numbers)
	}
}

func TestAlarmHidesNoContradiction(t *testing.T) {
	w := viewtest.Situation("trouble")
	w.Get("purifier").State.Readings[home.PM25] = 32 // between the two limits
	if n := build(w).Numbers[1]; n.Label != "Poor air" || !n.Alarm {
		t.Errorf("while the warning is on the number says %q", n.Label)
	}
}

func TestViewChangesAtMidnight(t *testing.T) {
	w := viewtest.Evening()
	w.Now = midnight(24).Add(-time.Second)
	before := build(w)
	w.Now = midnight(24)
	after := build(w)
	if before.Lines[0].Left != "Wed 23 Dec" || after.Lines[0].Left != "Thu 24 Dec" {
		t.Errorf("the date goes from %q to %q", before.Lines[0].Left, after.Lines[0].Left)
	}
	if say(before.Lines[1]) != "Tomorrow: Dentist, 9:00 AM" || say(after.Lines[1]) != "9:00 AM: Dentist" {
		t.Errorf("the event goes from %q to %q", say(before.Lines[1]), say(after.Lines[1]))
	}
}

func TestNightWithoutForecast(t *testing.T) {
	w := viewtest.Situation("old-forecast")
	if v := build(w); !v.Night || v.Sky != nil {
		t.Errorf("night %v, sky %v", v.Night, v.Sky)
	}
	for _, c := range []struct {
		hour, minute int
		night        bool
	}{{6, 30, true}, {6, 45, false}, {17, 50, false}, {18, 5, true}} { // the sun rises at 6:37 and sets at 17:56 (timeanddate.com)
		if w.Now = viewtest.At(c.hour, c.minute); build(w).Night != c.night {
			t.Errorf("at %d:%02d night is %v", c.hour, c.minute, !c.night)
		}
	}
}

func TestMoon(t *testing.T) {
	for _, c := range []struct {
		at     time.Time
		lit    float64
		waning bool
	}{
		{time.Date(2026, 12, 24, 1, 28, 0, 0, time.UTC), 1, false},   // full
		{time.Date(2026, 12, 17, 5, 43, 0, 0, time.UTC), 0.5, false}, // first quarter
		{time.Date(2026, 12, 30, 18, 59, 0, 0, time.UTC), 0.5, true}, // last quarter
		{time.Date(1992, 4, 12, 0, 0, 0, 0, time.UTC), 0.68, false},  // Meeus, example 48.a
	} {
		w := viewtest.Evening()
		w.Now = c.at
		w.Get("weather").State.Forecast.At = c.at
		s := build(w).Sky
		if s.Moon < c.lit-0.02 || s.Moon > c.lit+0.02 || c.lit < 1 && s.Waning != c.waning {
			t.Errorf("%s: %v lit, waning %v", c.at, s.Moon, s.Waning)
		}
	}
}

func TestRainWords(t *testing.T) {
	for name, c := range map[string]struct {
		rain       []float64
		sky        look.Sky
		word       string
		hour       int
		line, page string
	}{
		"dry evening":     {nil, look.Clear, "", 19, "No rain, low 17°", "No rain"},
		"dry morning":     {nil, look.Clear, "", 8, "No rain, high 26°", "No rain"},
		"likely":          {[]float64{0, 0.35, 0.5}, look.Cloud, "", 19, "Rain likely, 9 PM", "Rain from 9 PM"},
		"possible":        {[]float64{0, 0.1, 0.3}, look.Cloud, "", 19, "Rain possible, 9 PM", "Maybe rain from 9 PM"},
		"this hour":       {[]float64{0.6}, look.Cloud, "", 19, "Rain soon", "Rain soon"},
		"raining":         {[]float64{0.9, 0.8, 0.2}, look.Rain, "", 19, "Rain until 9 PM", "Rain until 9 PM"},
		"raining on":      {[]float64{1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1}, look.Rain, "", 19, "Rain for hours", "Rain for hours"},
		"snow":            {[]float64{0.9, 0.2}, look.Rain, "Snow", 19, "Snow until 8 PM", "Snow until 8 PM"},
		"beyond 12 hours": {[]float64{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0.9}, look.Clear, "", 19, "No rain, low 17°", "No rain"},
	} {
		t.Run(name, func(t *testing.T) {
			w := viewtest.Evening()
			w.Now = viewtest.At(c.hour, 42)
			f := w.Get("weather").State.Forecast
			f.At, f.Sky, f.Word = w.Now, c.sky, c.word
			for i := range f.Hours {
				f.Hours[i].At = viewtest.At(c.hour+i, 0)
				if i < len(c.rain) {
					f.Hours[i].Rain = c.rain[i]
				}
			}
			v := build(w)
			if v.Lines[0].Right != c.line || v.Weather.Rain != c.page {
				t.Errorf("line %q, page %q; want %q and %q", v.Lines[0].Right, v.Weather.Rain, c.line, c.page)
			}
		})
	}
}

func TestRoom(t *testing.T) {
	thing := func(id string, caps home.Caps, state home.State) home.Thing {
		return home.Thing{ID: id, Name: strings.ToUpper(id[:1]) + id[1:], Caps: caps, State: state, Condition: home.Ready, Known: true}
	}
	w := viewtest.Evening()
	w.Things = []home.Thing{
		thing("bedroom", home.Caps{Class: home.Other, Readings: []home.Quantity{home.Temperature, home.Humidity}}, home.State{Readings: map[home.Quantity]float64{home.Temperature: 24.5, home.Humidity: 48}}),
		thing("blower", home.Caps{Class: home.Other, Switch: true, Modes: []home.Mode{"slow", "fast"}}, home.State{Settings: home.Settings{On: new(true), Mode: new(home.Mode("fast"))}}),
		thing("heater", home.Caps{Class: home.Other, Switch: true}, home.State{Settings: home.Settings{On: new(false)}}),
		thing("second", home.Caps{Class: home.Other, Switch: true, Modes: []home.Mode{"auto"}, Readings: []home.Quantity{home.Temperature, home.Filter}}, home.State{Settings: home.Settings{On: new(false)}, Fault: "no filter", Readings: map[home.Quantity]float64{home.Filter: 40, home.Temperature: 25}}),
	}
	w.Screen.Graphs = []home.Source{{Thing: "bedroom", Quantity: home.Temperature}, {Thing: "second", Quantity: home.Temperature}, {Thing: "bedroom", Quantity: home.Humidity}}
	r := build(w).Room
	var got []string
	for _, g := range r.Graphs {
		got = append(got, g.Name+" "+g.Value)
	}
	for _, x := range r.Things {
		text := x.Name + ": " + x.Text
		for _, c := range x.Choices {
			text += " " + c.Name
			if c.On {
				text += "*"
			}
		}
		if x.Button {
			text += " (button)"
		}
		got = append(got, text)
	}
	want := []string{
		"Bedroom 24.5°", "Second 25.0°", "Humidity 48%",
		"Blower: On Slow Fast* Off", "Second: No filter Auto Off*", "Bedroom: 24.5°, 48%", "Heater: Off (button)",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Room:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestPlugWithoutMeter(t *testing.T) {
	w := viewtest.Evening()
	p := w.Get("power-accessories-2")
	p.Caps.Readings, p.State.Readings = nil, nil
	v := build(w)
	if last := v.Power.Plugs[2]; last.Energy != "On" || last.Watts != "" || v.Power.Now != "679 W" {
		t.Errorf("a plug without a meter: %+v, sum %s", last, v.Power.Now)
	}
	w.Get("power-pc").Known = false
	if v := build(w); v.Power.Now != "–" || v.Numbers[2].Value != "–" {
		t.Errorf("a sum without a plug that was never heard from is %q", v.Power.Now)
	}
}

func TestMoodMarks(t *testing.T) {
	on := func(w *viewtest.World) string {
		for _, m := range build(w).Moods {
			if m.On {
				return m.ID
			}
		}
		return ""
	}
	for name, c := range map[string]struct {
		change func(*viewtest.World)
		want   string
	}{
		"a little brighter": {func(w *viewtest.World) { w.Get("light-main").State.Level = new(47) }, "evening"},
		"much brighter":     {func(w *viewtest.World) { w.Get("light-main").State.Level = new(48) }, ""},
		"another colour":    {func(w *viewtest.World) { w.Get("light-mood-bar").State.Color = &viewtest.Green }, ""},
		"one lamp silent":   {func(w *viewtest.World) { w.Get("light-main").Condition = home.Silent }, "evening"},
		"all silent": {func(w *viewtest.World) {
			for _, id := range []string{"light-main", "light-mood-bar", "light-mood-neon"} {
				w.Get(id).Condition = home.Silent
			}
		}, ""},
		"one never heard from": {func(w *viewtest.World) { w.Get("light-main").Known = false }, ""},
		"with the purifier": {func(w *viewtest.World) {
			w.Screen.Moods[1].Sets["purifier"] = home.Settings{Mode: new(home.Mode("quiet"))}
		}, ""},
		"lamp that belongs off": {func(w *viewtest.World) { delete(w.Screen.Moods[1].Sets, "light-main") }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			w := viewtest.Evening()
			c.change(w)
			if got := on(w); got != c.want {
				t.Errorf("marked %q, want %q", got, c.want)
			}
		})
	}
}

// TestUnitsAndClock reads every page in every situation, so that no word on one is written past the settings.
func TestUnitsAndClock(t *testing.T) {
	twelve, metric := regexp.MustCompile(`\d ?[AP]M\b`), regexp.MustCompile(`"(temp|low|high)":"-?\d+(\.\d)?°"`)
	pages := func(w *viewtest.World) string {
		var charts []view.Chart
		for _, name := range []string{"purifier.temperature", "power", "light-main.on", "weather.temperature"} {
			for _, span := range []home.Span{home.SpanDay, home.SpanWeek, home.SpanMonth, home.SpanYear} {
				charts = append(charts, view.BuildChart(&w.Snapshot, name, w.Chart(name, span, w.Now)))
			}
		}
		page, err := json.Marshal([]any{
			charts, build(w), view.BuildMonth(&w.Snapshot, []home.Event{timed("Dinner", 23, 20)}, midnight(1), w.Now), view.BuildHistory(&w.Snapshot, &w.Screen, home.History{Until: w.Now}),
		})
		if err != nil {
			t.Fatal(err)
		}
		return string(page)
	}
	for _, name := range viewtest.Names() {
		w := viewtest.Situation(name)
		before := metric.FindAllString(pages(w), -1)
		w.House.Clock24, w.House.Fahrenheit, w.House.Monday = true, true, true
		after := pages(w)
		if found := twelve.FindAllString(after, -1); found != nil {
			t.Errorf("%s: a 24-hour home still says %q", name, found)
		}
		for i, now := range metric.FindAllString(after, -1) {
			if now == before[i] {
				t.Errorf("%s: %s is the same in Fahrenheit", name, now)
			}
		}
	}

	w := viewtest.Evening()
	w.House.Fahrenheit, w.House.Monday = true, true
	v := build(w)
	if v.Sky.Temp != "70°" || v.Numbers[0].Value != "79.7°" || v.Lines[0].Right != "No rain, low 63°" || !v.Monday {
		t.Errorf("sky %s, room %s, line %s", v.Sky.Temp, v.Numbers[0].Value, v.Lines[0].Right)
	}
}

func TestMonth(t *testing.T) {
	w := viewtest.Evening()
	trip := home.Event{Title: "Trip", Start: midnight(30).Add(8 * time.Hour), End: midnight(33).Add(20 * time.Hour)}
	m := view.BuildMonth(&w.Snapshot, []home.Event{whole("Holiday", 25), trip}, midnight(1), w.Now)
	var got []string
	for _, i := range m.Items {
		got = append(got, i.Date+" "+i.When+" "+i.Title+" "+i.End)
	}
	want := []string{"2026-12-25 Fri 25 Holiday ", "2026-12-30 Wed 30 Trip 8:00 AM", "2026-12-31 Thu 31 Trip "}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the month has %q", got)
	}
}

func TestHistory(t *testing.T) {
	w := viewtest.Evening()
	line := make([]*float64, 600) // ten hours, with a gap of one
	for i := range line {
		if i < 300 || i >= 360 {
			line[i] = new(20 + float64(i)/100)
		}
	}
	h := view.BuildHistory(&w.Snapshot, &w.Screen, home.History{Until: w.Now, Since: w.Now.Add(-10 * time.Hour), Lines: [][]*float64{line}})
	p := h.Lines[0].Points // from 20.0 to 26.0, which gives the ends 20 and 26
	if len(p) != 288 || p[0] != nil || p[167] != nil || p[168] == nil || p[168+62] != nil || p[287] == nil || *p[287] < 0.99 || *p[168] > 0.01 || h.Lines[0].Low != "20°" || h.Lines[0].High != "26°" {
		t.Errorf("%d points from %s to %s, start %v, first %v, gap %v, last %v", len(p), h.Lines[0].Low, h.Lines[0].High, p[0], p[168], p[168+62], p[287])
	}
	if h.Since != "since 9:42 AM" || h.Marks[0].Text != "7 PM" || h.Marks[2].Text != "now" {
		t.Errorf("since %q, marks %v", h.Since, h.Marks)
	}
}

func TestSameInputSameView(t *testing.T) {
	w := viewtest.Evening()
	if !reflect.DeepEqual(build(w), build(w)) {
		t.Error("two views of one snapshot differ")
	}
}

// TestSilenceIsNotZero: what does not answer is missing from a sum, and a calendar is not trusted for ever.
func TestSilenceIsNotZero(t *testing.T) {
	w := viewtest.Evening()
	w.Get("power-pc").Condition = home.Silent
	if v := build(w); v.Power.Now != "154+ W" || v.Numbers[2].Value != "154+ W" {
		t.Errorf("one silent plug: %q and %q", v.Power.Now, v.Numbers[2].Value)
	}
	for _, id := range []string{"power-accessories-1", "power-accessories-2"} {
		w.Get(id).Condition = home.Silent
	}
	if v := build(w); v.Power.Now != "–" || v.Numbers[2].Value != "–" {
		t.Errorf("no plug answers: %q and %q", v.Power.Now, v.Numbers[2].Value)
	}

	w = viewtest.Evening()
	calendar := w.Get("calendar")
	calendar.Condition, calendar.Since = home.Silent, w.Now.Add(-time.Hour)
	if v := build(w); v.Lines[1].Right != "Dinner" || v.Day.Notice != nil {
		t.Errorf("an hour of silence: %+v, notice %+v", v.Lines[1], v.Day.Notice)
	}
	calendar.Since = w.Now.Add(-3 * time.Hour)
	if v := build(w); v.Lines[1].Right != "–" || v.Day.Notice == nil || !strings.HasPrefix(v.Day.Notice.Title, "No answer since") {
		t.Errorf("three hours of silence: %+v, notice %+v", v.Lines[1], v.Day.Notice)
	}

	w = viewtest.Situation("nothing-planned")
	w.Get("tasks").Known = false
	if i := build(w).Day.Items; len(i) != 1 || i[0].When != "Tasks" || i[0].Title != "–" {
		t.Errorf("tasks not heard from: %+v", i)
	}
	w = viewtest.Evening()
	w.Get("tasks").FailedAt = w.Now
	if v := build(w); v.Day.Warn == "" {
		t.Error("a task that was not saved says nothing")
	}
}

func TestLampInTwoGroupsIsToldOnce(t *testing.T) {
	w := viewtest.Evening()
	w.Get("light-mood-neon").Condition = home.Silent
	w.Screen.Rows = append(w.Screen.Rows, home.Row{ID: "all", Name: "All", Group: true, Things: []string{"light-main", "light-mood-neon"}})
	if v := build(w); len(v.Trouble) != 1 {
		t.Errorf("trouble %+v", v.Trouble)
	}
}

func TestForecastAfterMidnight(t *testing.T) {
	w := viewtest.Evening()
	days := w.Get("weather").State.Forecast.Days
	w.Now = midnight(24).Add(5 * time.Minute)
	w.Get("weather").State.Forecast.At = w.Now.Add(-20 * time.Minute)
	if v := build(w); v.Weather.Days[0].Name != "Today" || len(v.Weather.Days) != min(5, len(days)-1) {
		t.Errorf("the days are %+v", v.Weather.Days)
	}
}

func TestReturnsAgree(t *testing.T) {
	w := viewtest.Situation("signed-out")
	w.Things = slices.DeleteFunc(w.Things, func(t home.Thing) bool { return t.ID == "tasks" })
	if n := build(w).Day.Notice; n == nil || n.Text != "Calendar returns after you sign in." {
		t.Errorf("the notice is %+v", n)
	}
}

func TestLettersTellLampsApart(t *testing.T) {
	w := viewtest.Evening()
	for _, c := range [][4]string{{"Bar", "Neon", "B", "N"}, {"Desk left", "Desk right", "Dl", "Dr"}, {"Lamp 1", "Lamp 2", "L1", "L2"}, {"Bed", "Bedside", "B", "Bs"}, {"Same", "Same", "S", "S"}} {
		w.Get("light-mood-bar").Name, w.Get("light-mood-neon").Name = c[0], c[1]
		pins := build(w).Light["mood"].Pins
		if pins[0].Letter != c[2] || pins[1].Letter != c[3] {
			t.Errorf("%q and %q have the letters %q and %q", c[0], c[1], pins[0].Letter, pins[1].Letter)
		}
	}
}

// The ends of a graph are values that there can be.
func TestEndsArePossible(t *testing.T) {
	w := viewtest.Evening()
	for _, c := range []struct {
		quantity  home.Quantity
		value     float64
		low, high string
	}{{home.PM25, 0, "0", "1"}, {home.Humidity, 100, "99%", "100%"}, {home.Temperature, 0, "-1°", "1°"}} {
		w.Screen.Graphs = []home.Source{{Thing: "purifier", Quantity: c.quantity}}
		w.Sources = w.Screen.Graphs
		h := view.BuildHistory(&w.Snapshot, &w.Screen, home.History{Until: w.Now, Since: w.Now.Add(-time.Minute), Lines: [][]*float64{{&c.value, &c.value}}})
		if l := h.Lines[0]; l.Low != c.low || l.High != c.high {
			t.Errorf("%s at %v is drawn from %s to %s", c.quantity, c.value, l.Low, l.High)
		}
	}
}
