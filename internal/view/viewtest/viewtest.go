// Package viewtest holds an invented home in every situation a screen must handle.
package viewtest

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
)

// Bangkok gives an early evening and a light morning at the times used here.
var zone = func() *time.Location {
	z, err := time.LoadLocation("Asia/Bangkok")
	if err != nil {
		panic(err)
	}
	return z
}()

// At is a time on the day of all situations, 23 December 2026, a Wednesday.
func At(hour, minute int) time.Time { return time.Date(2026, 12, 23, hour, minute, 0, 0, zone) }

func day(n int) time.Time { return time.Date(2026, 12, n, 0, 0, 0, 0, zone) }

// Lamp colours.
var (
	Warm    = home.Color{White: true, Warmth: 0.12}
	Neutral = home.Color{White: true, Warmth: 0.5}
	Orange  = home.Color{RGB: look.FieldColor(1, 38.0/360)}
	Purple  = home.Color{RGB: look.FieldColor(0.95, 318.0/360)}
	Violet  = home.Color{RGB: look.FieldColor(1, 285.0/360)}
	Green   = home.Color{RGB: look.FieldColor(1, 150.0/360)}
	Blue    = home.Color{RGB: look.FieldColor(1, 230.0/360)}
)

// Lit is a lamp that is on.
func Lit(level int, c home.Color) home.Settings {
	return home.Settings{On: new(true), Level: new(level), Color: &c}
}

// Off is a lamp that is off and remembers how it was.
func Off(level int, c home.Color) home.Settings {
	return home.Settings{On: new(false), Level: new(level), Color: &c}
}

// World is one situation.
type World struct {
	home.Snapshot
	Screen home.Screen
	Now    time.Time
}

// Get finds a thing to change it.
func (w *World) Get(id string) *home.Thing {
	t := w.Thing(id)
	if t == nil {
		panic("viewtest: no thing " + id)
	}
	return t
}

func (w *World) silence(id string, since time.Time) {
	t := w.Get(id)
	t.Condition, t.Since = home.Silent, since
}

func (w *World) lamps(main, bar, neon home.Settings) {
	w.Get("light-main").State.Settings = main
	w.Get("light-mood-bar").State.Settings = bar
	w.Get("light-mood-neon").State.Settings = neon
}

func (w *World) weather(sky look.Sky, temperature float64, rain ...float64) {
	f := w.Get("weather").State.Forecast
	f.Sky, f.Temperature = sky, temperature
	for i := range f.Hours {
		f.Hours[i].Rain = 0
		if i < len(rain) {
			f.Hours[i].Rain = rain[i]
		}
	}
}

// at moves the clock and what is measured from it.
func (w *World) at(hour, minute int) {
	w.Now = At(hour, minute)
	f := w.Get("weather").State.Forecast
	f.At = w.Now
	for i := range f.Hours {
		f.Hours[i].At = At(hour, 0).Add(time.Duration(i) * time.Hour)
	}
	w.Get("spotify").State.Media.At = w.Now
}

func (w *World) signOut(id string) {
	for i := range w.Accounts {
		if w.Accounts[i].ID == id {
			w.Accounts[i].SignedIn = false
		}
	}
}

// Evening is the home when all is well.
func Evening() *World {
	w := &World{Now: At(19, 42)}
	since := day(20)
	lamp := home.Kind{Name: "tuya-light", Title: "Lamp"}
	plug := home.Kind{Name: "tuya-plug", Title: "Plug"}
	add := func(id, name string, kind home.Kind, caps home.Caps, state home.State) *home.Thing {
		w.Things = append(w.Things, home.Thing{
			ID: id, Name: name, Kind: kind, Caps: caps, State: state, Condition: home.Ready, Since: since, Known: true,
		})
		return &w.Things[len(w.Things)-1]
	}
	meter := []home.Quantity{home.Power, home.Current, home.Voltage}
	outlet := home.Caps{Class: home.Plug, Switch: true, Readings: meter}
	used := func(watts, amperes, volts float64) home.State {
		return home.State{
			Settings: home.Settings{On: new(true)},
			Readings: map[home.Quantity]float64{home.Power: watts, home.Current: amperes, home.Voltage: volts},
		}
	}
	strip := home.Caps{Class: home.Light, Switch: true, Dim: true, Color: true}

	hours := make([]home.Hour, 48)
	low, high := []float64{17, 17, 18, 18, 19}, []float64{26, 26, 25, 26, 26}
	days := make([]home.Day, 5)
	for i := range days {
		days[i] = home.Day{Date: day(23 + i), Low: low[i], High: high[i]}
	}
	days[2].Rain = 0.1

	add("calendar", "Calendar", home.Kind{Title: "Calendar", Account: "google", Online: true}, home.Caps{Class: home.Other, Agenda: true}, home.State{Agenda: []home.Event{
		{Title: "Dinner", Start: At(20, 30), End: At(22, 0)},
		{Title: "Dentist", Start: day(24).Add(9 * time.Hour), End: day(24).Add(10 * time.Hour)},
		{Title: "Rent due", Start: day(30), End: day(31), AllDay: true},
		{Title: "Year end party", Start: day(31).Add(20 * time.Hour), End: day(31).Add(26 * time.Hour)},
	}})
	add("light-main", "Main", lamp, home.Caps{Class: home.Light, Switch: true, Dim: true, White: true, Color: true}, home.State{Settings: Lit(45, Warm)})
	add("light-mood-bar", "Bar", lamp, strip, home.State{Settings: Lit(60, Orange)})
	add("light-mood-neon", "Neon", lamp, strip, home.State{Settings: Lit(40, Purple)})
	add("power-accessories-1", "Accessories 1", plug, outlet, used(154, 0.69, 252)).Locked = "Router, always on"
	add("power-accessories-2", "Accessories 2", plug, outlet, used(0, 0, 251)).Confirm = "What it feeds goes off"
	add("power-pc", "PC", plug, outlet, used(525, 2.33, 250)).Confirm = "Unsaved work is lost"
	add("purifier", "Purifier", home.Kind{Title: "Purifier"}, home.Caps{
		Class: home.Other, Switch: true, Modes: []home.Mode{"quiet", "auto", "fast"},
		Readings: []home.Quantity{home.Temperature, home.Humidity, home.PM25, home.Filter, home.FanSpeed},
	}, home.State{
		Settings: home.Settings{On: new(true), Mode: new(home.Mode("auto"))},
		Readings: map[home.Quantity]float64{home.Temperature: 26.5, home.Humidity: 62, home.PM25: 5, home.Filter: 82, home.FanSpeed: 30},
	})
	add("spotify", "Spotify", home.Kind{Title: "Spotify", Account: "spotify", Online: true}, home.Caps{Class: home.Other, Media: true}, home.State{Media: &home.Media{
		Playing: true, Title: "Night Drive", Artist: "Sample Artist", Album: "Sample Album", Art: "https://example.com/art.png",
		Position: 92, Length: 242, Volume: new(40),
		Devices: []home.MediaDevice{{ID: "a", Name: "Speaker", Active: true}, {ID: "b", Name: "PC"}},
	}})
	add("tasks", "Tasks", home.Kind{Title: "Tasks", Account: "google", Online: true}, home.Caps{Class: home.Other, Tasks: true}, home.State{Tasks: []home.Task{{ID: "t1", Title: "Buy a purifier filter"}}})
	add("weather", "Weather", home.Kind{Title: "Weather", Online: true}, home.Caps{Class: home.Other, Forecast: true}, home.State{Forecast: &home.Forecast{Sky: look.Clear, Temperature: 21, Hours: hours, Days: days}})

	w.Run, w.Rev = "sample", 1
	w.House = home.House{Place: home.Place{Latitude: 13.75, Longitude: 100.5, Zone: zone}}
	w.Fades = map[string]home.Fade{}
	w.Screen = home.Screen{
		Rows: []home.Row{
			{ID: "light-main", Name: "Main", Things: []string{"light-main"}},
			{ID: "mood", Name: "Mood", Group: true, Things: []string{"light-mood-bar", "light-mood-neon"}},
		},
		Moods: []home.Mood{
			{ID: "work", Name: "Work", Sets: map[string]home.Settings{"light-main": Lit(90, Neutral), "light-mood-bar": Lit(40, home.Color{White: true, Warmth: 0.35})}},
			{ID: "evening", Name: "Evening", Sets: map[string]home.Settings{"light-main": Lit(45, Warm), "light-mood-bar": Lit(60, Orange), "light-mood-neon": Lit(40, Purple)}},
			{ID: "film", Name: "Film", Sets: map[string]home.Settings{"light-mood-bar": Lit(20, Violet), "light-mood-neon": Lit(15, Violet)}},
		},
		Numbers: []home.Source{{Thing: "purifier", Quantity: home.Temperature}, {Thing: "purifier", Quantity: home.PM25}, {Quantity: home.Power}},
		Graphs:  []home.Source{{Thing: "purifier", Quantity: home.Temperature}, {Thing: "purifier", Quantity: home.Humidity}, {Thing: "purifier", Quantity: home.PM25}},
		Plugs:   []string{"power-pc", "power-accessories-1", "power-accessories-2"},
		Music:   "spotify",
	}
	w.Sources = w.Screen.Graphs
	w.Accounts = []home.Account{{ID: "google", Title: "Google", SignedIn: true, Ever: true}, {ID: "spotify", Title: "Spotify", SignedIn: true, Ever: true, Ends: day(1).AddDate(0, 5, 0)}}

	split := func(kwh float64) home.Usage {
		return home.Usage{Plugs: map[string]float64{"power-pc": kwh * 0.755, "power-accessories-1": kwh * 0.234, "power-accessories-2": kwh * 0.011}}
	}
	w.Energy = home.Energy{Today: split(0.58), Month: split(86.7), Since: began}
	w.at(19, 42)
	return w
}

// rooms spreads the home over three rooms and gives it more devices.
func (w *World) rooms() {
	lamp, plug, sensor := home.Kind{Title: "Lamp"}, home.Kind{Title: "Plug"}, home.Kind{Title: "Sensor"}
	dims := home.Caps{Class: home.Light, Switch: true, Dim: true, White: true}
	add := func(id, name, room string, kind home.Kind, caps home.Caps, state home.State) {
		w.Things = append(w.Things, home.Thing{ID: id, Name: name, Room: room, Kind: kind, Caps: caps, State: state, Condition: home.Ready, Known: true})
	}
	outlet := home.Caps{Class: home.Plug, Switch: true}
	add("bed-main", "Main", "bedroom", lamp, dims, home.State{Settings: Lit(45, Warm)})
	add("bed-reading", "Reading", "bedroom", lamp, dims, home.State{Settings: Off(30, Warm)})
	add("bed-heater", "Heater", "bedroom", plug, outlet, home.State{Settings: home.Settings{On: new(false)}})
	add("bed-air", "Sensor", "bedroom", sensor, home.Caps{Class: home.Other, Readings: []home.Quantity{home.Temperature, home.Humidity}},
		home.State{Readings: map[home.Quantity]float64{home.Temperature: 19.5, home.Humidity: 48}})
	add("counter", "Counter", "kitchen", lamp, dims, home.State{Settings: Lit(80, Neutral)})
	add("kettle", "Kettle", "kitchen", plug, outlet, home.State{Settings: home.Settings{On: new(false)}})
	slices.SortFunc(w.Things, func(a, b home.Thing) int { return strings.Compare(a.ID, b.ID) })
	for _, id := range []string{"light-main", "light-mood-bar", "light-mood-neon", "power-pc", "purifier"} {
		w.Get(id).Room = "living"
	}
	w.Rooms = []home.Room{{ID: "bedroom", Name: "Bedroom", Icon: "bed"}, {ID: "kitchen", Name: "Kitchen", Icon: "stove"}, {ID: "living", Name: "Living room", Icon: "sofa"}}
	group := func(id, name, icon string, lamps ...string) home.Row {
		return home.Row{ID: id, Name: name, Icon: icon, Group: true, Things: lamps}
	}
	w.Screen.Rows = []home.Row{
		group("living", "Living room", "sofa", "light-main", "light-mood-bar", "light-mood-neon"), group("kitchen", "Kitchen", "stove", "counter"),
		group("bedroom", "Bedroom", "bed", "bed-main", "bed-reading"),
	}
	for i := range w.Screen.Moods {
		w.Screen.Moods[i].Room = "living"
	}
	w.Screen.Plugs = append(w.Screen.Plugs, "bed-heater", "kettle")
}

func poorAir(w *World) {
	w.weather(look.Cloud, 23, .05, .1, .55, .7, .75, .6, .4, .2, .1, .05)
	w.Get("weather").State.Forecast.Days[0].Rain = 0.75
	t := w.Get("purifier")
	t.State.Readings[home.PM25], t.State.Readings[home.FanSpeed] = 82, 100
	t.Alarms = []home.Quantity{home.PM25}
}

func fan(w *World, modes ...home.Mode) {
	w.Things = append(w.Things, home.Thing{
		ID: "fan", Name: "Fan", Kind: home.Kind{Title: "Fan"}, Caps: home.Caps{Class: home.Other, Switch: true, Modes: modes},
		State: home.State{Settings: home.Settings{On: new(true)}}, Condition: home.Ready, Known: true,
	})
	slices.SortFunc(w.Things, func(a, b home.Thing) int {
		if a.ID < b.ID {
			return -1
		}
		return 1
	})
}

var situations = map[string]func(*World){
	"evening": func(*World) {},
	"morning": func(w *World) {
		w.at(8, 5)
		w.lamps(Off(45, Warm), Off(60, Orange), Off(40, Orange))
		w.weather(look.Fog, 18)
		w.Get("spotify").State.Media.Playing = false
		agenda := w.Get("calendar").State.Agenda
		agenda[1].Start, agenda[1].End = At(9, 0), At(10, 0)
		w.Get("calendar").State.Agenda = agenda[1:]
	},
	"trouble": poorAir,
	"two-troubles": func(w *World) {
		poorAir(w)
		w.silence("power-pc", At(16, 0))
	},
	"silent-lamp": func(w *World) { w.silence("light-main", At(15, 40)) },
	"silent-neon": func(w *World) { w.silence("light-mood-neon", At(15, 40)) },
	"setting": func(w *World) {
		t := w.Get("light-main")
		t.Asked, t.AskedAt = home.Settings{Level: new(70)}, w.Now.Add(-time.Second)
	},
	"failed": func(w *World) { w.Get("light-main").FailedAt = w.Now.Add(-time.Second) },
	"fading": func(w *World) { w.Fades["light-main"] = home.Fade{Minutes: 30, Ends: At(20, 12)} },
	"nothing-planned": func(w *World) {
		w.Get("calendar").State.Agenda = []home.Event{}
		w.Get("tasks").State.Tasks = []home.Task{}
		w.Get("spotify").State.Media = &home.Media{}
	},
	"old-forecast": func(w *World) { w.Get("weather").State.Forecast.At = At(14, 10) },
	"signed-out": func(w *World) {
		w.signOut("google")
		w.signOut("spotify")
	},
	"starting": func(w *World) {
		for i := range w.Things {
			t := &w.Things[i]
			t.Condition, t.Known, t.State, t.Since = home.Connecting, false, home.State{}, w.Now
		}
	},
	"fan": func(w *World) {
		fan(w)
		w.Screen.Rows = append(w.Screen.Rows, home.Row{ID: "fan", Name: "Fan", Things: []string{"fan"}})
	},
	"plug-on-first-screen": func(w *World) {
		w.Screen.Rows = append(w.Screen.Rows, home.Row{ID: "power-pc", Name: "PC", Things: []string{"power-pc"}})
	},
	"fan-in-room": func(w *World) { fan(w) },
	"long-names": func(w *World) {
		w.Screen.Rows[0].Name, w.Screen.Rows[1].Name = "Bedside", "Shelves"
		w.Screen.Moods[1].Name, w.Screen.Moods[2].Name = "Dinner time", "Sleeping"
	},
	"many-watts": func(w *World) {
		w.Get("power-pc").State.Readings[home.Power] = 1086
		w.Energy.Today = home.Usage{Plugs: map[string]float64{"power-pc": 2.6, "power-accessories-1": 0.8, "power-accessories-2": 0.01}}
		w.Energy.Month = home.Usage{Gap: true, Plugs: map[string]float64{"power-pc": 101, "power-accessories-1": 25.6, "power-accessories-2": 0.4}}
		w.Energy.Since = At(1, 0)
	},
	"brightest": func(w *World) {
		w.at(12, 48)
		w.weather(look.Clear, 31)
		w.lamps(Lit(1, Warm), Lit(100, Blue), Lit(100, Green))
	},
	"partly-cloudy": func(w *World) {
		w.at(15, 20)
		w.weather(look.Partly, 27)
	},
	"cloudy": func(w *World) {
		w.at(11, 5)
		w.weather(look.Cloud, 24, 0, 0, 0, 0, .2, .6, .7)
		w.lamps(Lit(90, Neutral), Lit(40, home.Color{White: true, Warmth: 0.35}), Off(40, Purple))
	},
	"rain": func(w *World) {
		w.at(10, 36)
		w.weather(look.Rain, 19, .9, .8, .7, .5, .2)
		w.lamps(Off(45, Warm), Lit(20, Violet), Lit(15, Violet))
	},
	"busy": func(w *World) {
		var events []home.Event
		for i := range 5 {
			events = append(events, home.Event{Title: "Event " + string(rune('1'+i)), Start: At(20+i/2, i%2*30), End: At(23, 0)})
		}
		w.Get("calendar").State.Agenda = events
		w.Get("tasks").State.Tasks = []home.Task{{ID: "t1", Title: "Task 1", Due: day(23)}, {ID: "t2", Title: "Task 2", Due: day(22)}, {ID: "t3", Title: "Task 3"}}
	},
	"rooms": func(w *World) {
		w.rooms()
		w.Screens = []home.Screen{{}, {ID: "bedroom", Name: "Bedroom"}}
	},
	"bedroom-screen": func(w *World) {
		w.rooms()
		w.Screen = home.Screen{
			ID: "bedroom", Name: "Bedroom", Room: "bedroom", Time: true, Plugs: w.Screen.Plugs,
			Rows:  []home.Row{{ID: "bed-main", Name: "Main", Things: []string{"bed-main"}}, {ID: "bed-reading", Name: "Reading", Things: []string{"bed-reading"}}},
			Moods: []home.Mood{{ID: "sleep", Name: "Sleep", Room: "bedroom", Sets: map[string]home.Settings{"bed-main": Lit(5, Warm)}}, {ID: "home-off", Name: "Home off"}},
		}
		w.Screens = []home.Screen{{Name: "Whole home"}, w.Screen}
	},
	"kiosk":       func(w *World) { w.Screen.Time, w.Screen.Kiosk = true, true },
	"no-calendar": func(w *World) { w.Screen.NoCalendar, w.Screen.Music = true, "" },
	"unsaved":     func(w *World) { w.Unsaved = true },
	"filter-door": func(w *World) { w.Get("purifier").State.Fault = "filter door is open" },
}

// Names lists every situation.
func Names() []string { return slices.Sorted(maps.Keys(situations)) }

// Situation makes one of them.
func Situation(name string) *World {
	change, ok := situations[name]
	if !ok {
		panic("viewtest: no situation " + name)
	}
	w := Evening()
	change(w)
	return w
}
