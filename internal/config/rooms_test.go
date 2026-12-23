package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/home/drivertest"
)

// some are drivers without any key of their own.
var some = func() (all []home.Kind) {
	for name, caps := range map[string]home.Caps{
		"lamp":    {Class: home.Light, Switch: true, Dim: true},
		"plug":    {Class: home.Plug, Switch: true, Readings: []home.Quantity{home.Power}},
		"sensor":  {Class: home.Other, Readings: []home.Quantity{home.Temperature}},
		"weather": {Class: home.Other, Forecast: true},
	} {
		all = append(all, home.Kind{Name: name, Title: name, New: func(o home.Options) (home.Driver, error) {
			return &drivertest.Script{Can: caps}, o.Decode(&struct{}{})
		}})
	}
	return all
}()

const threeRooms = place + `
[rooms.living]
name = "Living room"
icon = "sofa"
[rooms.kitchen]
name = "Kitchen"
icon = "stove"
[rooms.bedroom]
name = "Bedroom"
icon = "bed"
[rooms.attic]
name = "Attic"

[things.living-main]
driver = "lamp"
name = "Main"
room = "living"
[things.living-corner]
driver = "lamp"
name = "Corner"
room = "living"
[things.counter]
driver = "lamp"
name = "Counter"
room = "kitchen"
[things.bed-main]
driver = "lamp"
name = "Main"
room = "bedroom"
[things.hall]
driver = "lamp"
name = "Hall"
[things.pc]
driver = "plug"
name = "PC"
[things.air]
driver = "sensor"
name = "Air"
room = "bedroom"

[moods.film]
name = "Film"
room = "living"
living-main = { level = 15 }
[moods.sleep]
name = "Sleep"
room = "bedroom"
bed-main = { level = 5 }
[moods.home-off]
name = "Home off"

[screen]
rows = ["living", "kitchen", "bedroom"]
moods = ["film"]
numbers = ["air.temperature", "power"]
graphs = ["air.temperature"]
`

const panel = `
[screens.bedroom]
name = "Bedroom"
room = "bedroom"
rows = ["bed-main"]
moods = ["sleep", "home-off"]
graphs = ["power", "air.temperature"]
`

func TestRoomsAndScreens(t *testing.T) {
	c, err := Parse([]byte(threeRooms+panel), some)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Warnings) > 0 {
		t.Errorf("it warns: %q", c.Warnings)
	}
	var names []string
	for _, r := range c.Rooms {
		names = append(names, r.Name)
	}
	if got := strings.Join(names, ", "); got != "Attic, Bedroom, Kitchen, Living room" {
		t.Errorf("the rooms are %s", got)
	}
	if got := c.Groups["living"].Lamps; !slices.Equal(got, []string{"living-corner", "living-main"}) {
		t.Errorf("the lamps of the living room are %q", got)
	}
	if _, there := c.Groups["attic"]; there {
		t.Error("a room without lamps became a group")
	}
	if len(c.Moods) != 3 || len(c.Screens) != 2 {
		t.Fatalf("%d moods and %d screens", len(c.Moods), len(c.Screens))
	}
	whole, bedroom := c.Screens[0], c.Screens[1]
	if whole.ID != "" || whole.Room != "" || len(whole.Moods) != 1 || whole.Rows[0].Icon != "sofa" || !whole.Rows[0].Group {
		t.Errorf("the first screen is %+v", whole)
	}
	if bedroom.ID != "bedroom" || bedroom.Room != "bedroom" || len(bedroom.Moods) != 2 || bedroom.Rows[0].Name != "Main" || len(bedroom.Numbers) != 0 {
		t.Errorf("the panel's screen is %+v", bedroom)
	}
	if len(c.Graphs) != 2 {
		t.Errorf("it records %v", c.Graphs)
	}
}

func TestMistakesWithRooms(t *testing.T) {
	replaced := func(old, new string) string {
		if !strings.Contains(threeRooms, old) {
			t.Fatalf("no %q in the example", old)
		}
		return strings.Replace(threeRooms, old, new, 1)
	}
	for _, c := range []struct{ text, want string }{
		{replaced("room = \"bedroom\"\n[things.hall]", "room = \"bedrom\"\n[things.hall]"), `things.bed-main: there is no room "bedrom"; did you mean "bedroom"?`},
		{threeRooms + "[things.rain]\ndriver = \"weather\"\nroom = \"attic\"\n", "things.rain: it stands in no room; remove room"},
		{replaced("name = \"Attic\"", "name = \"Attic\"\nlamps = [\"hall\"]"), `unknown key rooms.attic.lamps; write room = "attic" in each of its things instead`},
		{replaced("living-main = {", "bed-main = {"), `moods.film: "bed-main" is in the room "bedroom", but this mood is for "living"`},
		{replaced("living-main = {", "hall = {"), `moods.film: "hall" is in no room, but this mood is for "living"`},
		{replaced("living-main = {", "living = {"), `moods.film: "living" is a room; name its lamps`},
		{replaced("room = \"living\"\nliving-main", "room = \"livin\"\nliving-main"), `moods.film: there is no room "livin"; did you mean "living"?`},
		{replaced(`"living", "kitchen"`, `"living", "attic"`), `screen.rows: the room "attic" has no lamp`},
		{replaced(`"living", "kitchen"`, `"living", "kitchn"`), `screen.rows: there is no thing, group or room "kitchn"; did you mean "kitchen"?`},
		{replaced(`icon = "bed"`, `icon = "bad"`), `rooms.bedroom: there is no icon "bad"; did you mean "bed"?`},
		{threeRooms + "[groups.attic]\nname = \"Shelf\"\nlamps = [\"hall\"]\n", "rooms.attic: the id \"attic\" is taken by groups.attic"},
		{threeRooms + "[screen.bedroom]\nrows = [\"bed-main\"]\n", "unknown key screen.bedroom; another screen is [screens.bedroom]"},
		{threeRooms + "[screens.bedroom]\nrows = [\"bed-main\"]\n", "screens.bedroom: name is missing"},
		{threeRooms + "[screens.bedroom]\nname = \"Bedroom\"\nrow = [\"bed-main\"]\n", `unknown key screens.bedroom.row; did you mean "rows"?`},
		{threeRooms + "[screens.\"Bed room\"]\nname = \"Bedroom\"\n", "screens.Bed room: an id has lower-case letters, digits and dashes"},
		{threeRooms + "[things.room]\ndriver = \"plug\"\n", `things.room: the id "room" is taken by a key of moods`},
		{threeRooms + "[screens.bedroom]\nname = \"Bedroom\"\nroom = \"\"\n", `screens.bedroom: there is no room ""`},
		{replaced("driver = \"lamp\"\nname = \"Counter\"", "driver = \"lamb\"\nname = \"Counter\""), `things.counter: unknown driver "lamb"; did you mean "lamp"?`},
		{replaced("name = \"Main\"\nroom = \"bedroom\"", "name = \"Main\"\nroom = 5"), "things.bed-main: room must be a text"},
		{threeRooms + "[moods.up]\nname = \"Up\"\nroom = \"attic\"\n", `moods.up: the room "attic" has no lamp, so name things in it`},
		{threeRooms + "[things.air-2]\ndriver = \"sensor\"\nicon = \"bed\"\n", "things.air-2: only what can be switched has an icon"},
	} {
		_, err := Parse([]byte(c.text), some)
		if err == nil || err.Error() != c.want {
			t.Errorf("got %v\nwant %s", err, c.want)
		}
	}
}

func TestWarningsWithRooms(t *testing.T) {
	warnings := func(text string) string {
		t.Helper()
		c, err := Parse([]byte(text), some)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(c.Warnings, "\n")
	}
	noRoom := strings.Replace(panel, "room = \"bedroom\"\n", "", 1)
	if got := warnings(threeRooms + noRoom); got != `screens.bedroom: all its lamps are in "bedroom", but "Off" is for the whole home; add room = "bedroom"` {
		t.Errorf("a panel without a room: %s", got)
	}
	attic := strings.Replace(noRoom, "name = \"Bedroom\"\n", "name = \"Bedroom\"\nroom = \"attic\"\n", 1)
	if got := warnings(threeRooms + attic); got != `screens.bedroom: the room "attic" has no lamp, so this screen has no "Off"` {
		t.Errorf("a screen of a room without lamps: %s", got)
	}
	if got := warnings(threeRooms + "[groups.room]\nname = \"Room\"\nlamps = [\"hall\"]\n"); got != "" {
		t.Errorf("a group called room: %s", got)
	}
	noIcon := strings.Replace(threeRooms, `icon = "stove"`, "", 1)
	if got := warnings(noIcon); strings.Count(got, "\n") != 1 || !strings.Contains(got, `"Living room" is too wide`) || !strings.Contains(got, "an icon on each of the three fits") {
		t.Errorf("without an icon: %s", got)
	}
	twice := strings.Replace(threeRooms, `name = "Corner"`, `name = "Main"`, 1)
	if got := warnings(twice); got != `things.living-corner and things.living-main are both called "Main" in the same place` {
		t.Errorf("two lamps of one name: %s", got)
	}
}

func TestSameNameOnOneScreen(t *testing.T) {
	c, err := Parse([]byte(strings.Replace(threeRooms, `["living", "kitchen", "bedroom"]`, `["living-main", "bed-main"]`, 1)), some)
	if err != nil {
		t.Fatal(err)
	}
	if a, b := c.Screens[0].Rows[0].Name, c.Screens[0].Rows[1].Name; a != "Living room: Main" || b != "Bedroom: Main" {
		t.Errorf("they are called %q and %q", a, b)
	}
}
