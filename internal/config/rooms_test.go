package config

import (
	"reflect"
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
lamps = ["living", "kitchen", "bedroom"]
moods = ["film"]
numbers = ["air.temperature", "power"]
graphs = ["air.temperature"]
`

const bedside = `
[screens.bedroom]
name = "Bedroom"
room = "bedroom"
lamps = ["bed-main"]
moods = ["sleep", "home-off"]
graphs = ["power", "air.temperature"]
kiosk = true
`

func TestRoomsAndScreens(t *testing.T) {
	c, err := Parse([]byte(threeRooms+bedside), some)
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
	if bedroom.ID != "bedroom" || bedroom.Room != "bedroom" || len(bedroom.Moods) != 2 || bedroom.Rows[0].Name != "Main" || len(bedroom.Numbers) != 2 || !bedroom.Kiosk || !bedroom.Time || whole.Kiosk {
		t.Errorf("the bedroom's screen is %+v", bedroom)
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
		{replaced(`"living", "kitchen"`, `"living", "attic"`), `screen.lamps: the room "attic" has no lamp`},
		{replaced(`"living", "kitchen"`, `"living", "kitchn"`), `screen.lamps: there is no thing, group or room "kitchn"; did you mean "kitchen"?`},
		{replaced(`icon = "bed"`, `icon = "bad"`), `rooms.bedroom: there is no icon "bad"; did you mean "bed"?`},
		{threeRooms + "[groups.attic]\nname = \"Shelf\"\nlamps = [\"hall\"]\n", "rooms.attic: the id \"attic\" is taken by groups.attic"},
		{threeRooms + "[screen.bedroom]\nlamps = [\"bed-main\"]\n", "unknown key screen.bedroom; another screen is [screens.bedroom]"},
		{threeRooms + "[screens.bedroom]\nmoods = [\"sleep\"]\n", "screens.bedroom: name is missing"},
		{threeRooms + "[screens.bedroom]\nname = \"Bedroom\"\nlamp = [\"bed-main\"]\n", `unknown key screens.bedroom.lamp; did you mean "lamps"?`},
		{threeRooms + "[screens.bedroom]\nname = \"Bedroom\"\nkiosc = true\n", `unknown key screens.bedroom.kiosc; did you mean "kiosk"?`},
		{threeRooms + "[screens.\"Bed room\"]\nname = \"Bedroom\"\n", "screens.Bed room: an id has lower-case letters, digits and dashes"},
		{threeRooms + "[things.room]\ndriver = \"plug\"\n", `things.room: the id "room" is taken by a key of moods`},
		{threeRooms + "[screens.bed]\nname = \"Bed\"\nlamps = [\"bed-main\"]\n", `screens.bed: all its lamps are in "bedroom", but "Off" is for the whole home; write room = "bedroom", or room = "" if that is meant`},
		{threeRooms + "[screens.bed]\nname = \"Bed\"\nroom = \"kitchen\"\nlamps = [\"bed-main\"]\n", `screens.bed: all its lamps are in "bedroom", but "Off" is for "kitchen"; write room = "bedroom"`},
		{replaced(`lamps = ["living", "kitchen", "bedroom"]`, "room = \"kitchen\"\nlamps = [\"bed-main\"]"), `screen: all its lamps are in "bedroom", but "Off" is for "kitchen"; write room = "bedroom"`},
		{threeRooms + "[screens.bed]\nname = \"Bed\"\nroom = \"bedrom\"\nlamps = [\"bed-main\"]\n", `screens.bed: there is no room "bedrom"; did you mean "bedroom"?`},
		{replaced("room = \"bedroom\"\n[things.hall]", "room = \"bedrom\"\n[things.hall]") + "[screens.bed]\nname = \"Bed\"\nroom = \"kitchen\"\nlamps = [\"bed-main\"]\n", `things.bed-main: there is no room "bedrom"; did you mean "bedroom"?`},
		{threeRooms + "[things.outside]\ndriver = \"wether\"\n[screens.bed]\nname = \"Bed\"\ntop = \"temperature\"\n", `things.outside: unknown driver "wether"; did you mean "weather"?`},
		{threeRooms + "[screens.bed]\nname = \"Bed\"\nrows = [\"bed-main\"]\n", `unknown key screens.bed.rows; write lamps instead`},
		{threeRooms + "[screens.bed]\nname = \"Bed\"\nLamps = [\"bed-main\"]\n", `screens.bed: all its lamps are in "bedroom", but "Off" is for the whole home; write room = "bedroom", or room = "" if that is meant`},
		{threeRooms + "[screens.bed]\nname = \"Bed\"\ntop = \"clock\"\n", `screens.bed.top must be "temperature" or "time", not "clock"`},
		{threeRooms + "[screens.bed]\nname = \"Bed\"\ntop = \"temperature\"\n", `screens.bed.top: no thing knows the temperature outside`},
		{replaced(`numbers = ["air.temperature"`, `numbers = ["air.temperatur"`) + bedside, `screen.numbers: nothing measures "air.temperatur"; did you mean "air.temperature"?`},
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
	if got := warnings(threeRooms + "[screens.attic]\nname = \"Attic\"\nroom = \"attic\"\n"); got != `screens.attic: the room "attic" has no lamp, so this screen has no "Off"` {
		t.Errorf("a screen of a room without lamps: %s", got)
	}
	if got := warnings(threeRooms + "[screens.bed]\nname = \"Bed\"\nroom = \"bedroom\"\n"); got != `screens.bed: it shows no lamp; a screen with a room of its own names its lamps` {
		t.Errorf("a room screen without lamps: %s", got)
	}
	reaching := "[moods.up]\nname = \"Up\"\nbed-main = { level = 90 }\n[screens.bed]\nname = \"Bed\"\nroom = \"bedroom\"\nlamps = [\"bed-main\", \"counter\"]\nmoods = [\"up\"]\n"
	if got := warnings(threeRooms + "[screens.bed]\nname = \"Bed\"\nroom = \"bedroom\"\nlamps = [\"bed-main\"]\nmoods = [\"film\"]\n"); got != `screens.bed.moods: "film" is for the room "living", not for "bedroom"` {
		t.Errorf("a mood of another room: %s", got)
	}
	if got := warnings(threeRooms + reaching); got != `screens.bed.lamps: "counter" is not in the room "bedroom", so "Off" leaves it on`+"\n"+
		`screens.bed.moods: "up" is for the whole home, so it also switches off lamps outside of "bedroom"` {
		t.Errorf("a screen that reaches beyond its room: %s", got)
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

// A named screen is the first one but for what it writes.
func TestNamedScreensStartFromTheFirst(t *testing.T) {
	first := strings.Replace(threeRooms, "[screen]\n", "[screen]\nkiosk = true\ncalendar = false\nplugs = [\"pc\"]\n", 1)
	c, err := Parse([]byte(first+"[screens.other]\nname = \"Other\"\n"), some)
	if err != nil {
		t.Fatal(err)
	}
	base, same := c.Screens[0], c.Screens[1]
	if same.ID != "other" || same.Name != "Other" {
		t.Errorf("it is %q, called %q", same.ID, same.Name)
	}
	same.ID, same.Name = base.ID, base.Name
	if !reflect.DeepEqual(base, same) {
		t.Errorf("without a key of its own it is\n%+v\nnot\n%+v", same, base)
	}

	for what, c := range map[string]struct {
		keys string
		want func(home.Screen) bool
	}{
		"moods alone leave the lamps": {`moods = ["home-off"]`, func(s home.Screen) bool { return len(s.Rows) == 3 && len(s.Moods) == 1 && s.Moods[0].ID == "home-off" }},
		"none": {"lamps = []\nmoods = []\nnumbers = []\ngraphs = []\nkiosk = false\ncalendar = true", func(s home.Screen) bool {
			return len(s.Rows)+len(s.Moods)+len(s.Numbers)+len(s.Graphs) == 0 && !s.Kiosk && !s.NoCalendar
		}},
		"a room brings its own": {"room = \"bedroom\"\nlamps = [\"bed-main\"]", func(s home.Screen) bool {
			return len(s.Rows) == 1 && len(s.Moods) == 0 && len(s.Numbers) == 2 && s.Kiosk
		}},
		"the whole home on purpose": {"room = \"\"\nlamps = [\"bed-main\"]", func(s home.Screen) bool { return s.Room == "" && len(s.Rows) == 1 && len(s.Moods) == 1 }},
	} {
		got, err := Parse([]byte(first+"[screens.other]\nname = \"Other\"\n"+c.keys+"\n"), some)
		if err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		if !c.want(got.Screens[1]) {
			t.Errorf("%s: it is %+v", what, got.Screens[1])
		}
		if len(got.Screens[0].Rows) != 3 || len(got.Screens[0].Moods) != 1 {
			t.Errorf("%s: it changed the first screen to %+v", what, got.Screens[0])
		}
	}
}

// The time stands large where nobody chose: on a kiosk, and in a home without weather.
func TestWhatStandsLarge(t *testing.T) {
	weather := "[things.outside]\ndriver = \"weather\"\n"
	for _, c := range []struct {
		first, named string
		want         [2]bool
	}{
		{"", "", [2]bool{true, true}},
		{weather, "", [2]bool{false, false}},
		{weather, "kiosk = true\n", [2]bool{false, true}},
		{weather, "kiosk = true\ntop = \"temperature\"\n", [2]bool{false, false}},
		{weather, "top = \"time\"\n", [2]bool{false, true}},
		{"top = \"time\"\n" + weather, "", [2]bool{true, true}},
		{"top = \"temperature\"\n" + weather, "kiosk = true\n", [2]bool{false, false}},
	} {
		got, err := Parse([]byte(threeRooms+c.first+"[screens.other]\nname = \"Other\"\n"+c.named), some)
		if err != nil {
			t.Fatal(err)
		}
		if is := [2]bool{got.Screens[0].Time, got.Screens[1].Time}; is != c.want {
			t.Errorf("%q and %q: the time stands large on %v, want %v", c.first, c.named, is, c.want)
		}
	}
}
