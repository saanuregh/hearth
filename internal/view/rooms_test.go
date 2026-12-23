package view_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/view"
	"github.com/saanuregh/hearth/internal/view/viewtest"
)

func places(v view.View) (out []string) {
	for _, p := range v.Devices {
		names := []string{}
		for _, t := range p.Things {
			names = append(names, t.Name+" "+t.Text)
		}
		out = append(out, p.Name+": "+strings.Join(names, ", "))
	}
	return out
}

func TestDevicesByRoom(t *testing.T) {
	want := []string{
		"Bedroom: Main 45%, Reading Off, Heater Off, Sensor 19.5°, 48%",
		"Kitchen: Counter 80%, Kettle Off",
		"Living room: Bar 60%, Main 45%, Neon 40%, PC 525 W, Purifier Auto",
		"No room: Accessories 1 154 W, Accessories 2 0 W",
	}
	w := viewtest.Situation("rooms")
	if got := places(build(w)); !reflect.DeepEqual(got, want) {
		t.Errorf("the devices are\n%s", strings.Join(got, "\n"))
	}
	w.Screen.Room = "living"
	if got := places(build(w)); got[0] != want[2] || got[1] != want[0] || got[3] != want[3] {
		t.Errorf("the screen's own room is not first:\n%s", strings.Join(got, "\n"))
	}

	w = viewtest.Evening()
	if got := places(build(w)); len(got) != 1 || got[0] != ": Bar 60%, Main 45%, Neon 40%, Accessories 1 154 W, Accessories 2 0 W, PC 525 W, Purifier Auto" {
		t.Errorf("a home without rooms: %q", got)
	}
	w.Get("light-main").Condition = home.Silent
	w.Get("light-mood-bar").Known = false
	w.Get("power-pc").FailedAt = w.Now
	w.Get("purifier").State.Fault = "no filter"
	things := build(w).Devices[0].Things
	for i, want := range map[int]view.Thing{
		0: {ID: "light-mood-bar", Name: "Bar", Text: "–", Switch: true, On: true, Opens: "light/light-mood-bar"},
		1: {ID: "light-main", Name: "Main", Text: "No answer", Fault: true, Switch: true, On: true, Dead: true, Opens: "light/light-main"},
		5: {ID: "power-pc", Name: "PC", Text: "Still on", Fault: true, Switch: true, Confirm: "Unsaved work is lost", On: true, Opens: "chart/power-pc.power"},
		6: {ID: "purifier", Name: "Purifier", Text: "No filter", Fault: true, Switch: true, On: true, Opens: view.OpensRoom},
	} {
		if things[i] != want {
			t.Errorf("got %+v\nwant %+v", things[i], want)
		}
	}
}

func TestRoomTellsNamesApart(t *testing.T) {
	w := viewtest.Situation("rooms")
	w.Get("bed-heater").Name, w.Get("bed-heater").Condition = "PC", home.Silent
	w.Get("bed-main").Condition = home.Silent
	v := build(w)
	var got []string
	for _, l := range v.Trouble {
		got = append(got, l.Left)
	}
	if want := []string{"Bedroom: PC plug", "Bedroom: Main"}; !reflect.DeepEqual(got, want) {
		t.Errorf("trouble names %q, want %q", got, want)
	}
	if a, b := v.Light["bed-main"].Name, v.Light["counter"].Name; a != "Bedroom: Main" || b != "Counter" {
		t.Errorf("the pages are called %q and %q", a, b)
	}
}

func TestMoodOfOneRoom(t *testing.T) {
	w := viewtest.Situation("rooms")
	v := build(w)
	if !v.Moods[1].On {
		t.Error("a lamp in another room keeps the mood from being on")
	}
	if film := v.Moods[2].Lamps; film[0].Level != 20 || film[1].Level != 80 || film[2].Level != 45 {
		t.Errorf("Film shows other rooms as %+v", film)
	}
	if off := v.Off; off.ID != "off" || off.Off || off.Lamps[1].Level != 0 {
		t.Errorf("off is %+v", off)
	}
	w.Screen.Room = "kitchen"
	if off := build(w).Off; off.ID != "kitchen" || !off.Off || off.Lamps[0].Level != 60 || off.Lamps[1].Level != 0 {
		t.Errorf("off in the kitchen is %+v", off)
	}
	w.Get("counter").Room = ""
	if off := build(w).Off; off != nil {
		t.Errorf("a room without lamps has %+v", off)
	}
}

func TestIconsNeedThreeLamps(t *testing.T) {
	w := viewtest.Situation("rooms")
	if v := build(w); v.Rows[0].Icon != "sofa" || v.Rows[0].Name != "Living room" {
		t.Errorf("the first of three is %+v", v.Rows[0])
	}
	w.Screen.Rows[2].Icon = ""
	if v := build(w); v.Rows[0].Icon != "" {
		t.Error("icons and names stand side by side")
	}
	w.Screen.Rows[2].Icon = "bed"
	w.Screen.Rows = w.Screen.Rows[:2]
	if v := build(w); v.Rows[0].Icon != "" {
		t.Error("two lamps have room for their names")
	}
}

func TestChoosingAScreen(t *testing.T) {
	w := viewtest.Situation("bedroom-screen")
	want := []view.ScreenLink{{Name: "Whole home"}, {ID: "bedroom", Name: "Bedroom", On: true}}
	if v := build(w); !reflect.DeepEqual(v.Screens, want) || v.Choose {
		t.Errorf("the screens are %+v", v.Screens)
	}
	v := view.Choose(&w.Snapshot, w.Now)
	if !v.Choose || len(v.Screens) != 2 || v.Screens[1].On || v.Rows != nil || v.Off != nil || v.Devices != nil {
		t.Errorf("an unknown screen shows %+v", v)
	}
	if v := build(viewtest.Evening()); v.Screens != nil {
		t.Errorf("a home with one screen offers %+v", v.Screens)
	}
}

func TestGraphsOfEachScreen(t *testing.T) {
	w := viewtest.Situation("rooms")
	bed := home.Source{Thing: "bed-air", Quantity: home.Temperature}
	living := w.Screen.Graphs[0]
	w.Sources = []home.Source{living, bed}
	w.Screen.Graphs = []home.Source{bed, living}
	g := build(w).Room.Graphs
	if g[0].Name != "Bedroom" || g[1].Name != "Living room" {
		t.Errorf("the graphs are %+v", g)
	}
	w.Screen.Graphs = []home.Source{bed}
	h := view.BuildHistory(&w.Snapshot, &w.Screen, home.History{Until: w.Now, Since: w.Now.Add(-time.Minute), Lines: [][]*float64{{new(26.0), new(26.0)}, {new(18.0), new(18.0)}}})
	if len(h.Lines) != 1 || h.Lines[0].Low != "17°" || h.Lines[0].High != "19°" {
		t.Errorf("the lines of the bedroom are %+v", h.Lines)
	}
}
