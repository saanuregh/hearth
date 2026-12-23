package config

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
)

const most = 3 // lamps, moods and numbers on the first screen

func (c *checker) warn(format string, a ...any) {
	c.out.Warnings = append(c.out.Warnings, fmt.Sprintf(format, a...))
}

func (c *checker) screens() {
	first := c.screen(c.file.Screen, home.Screen{}, "screen")
	if first.Room != "" {
		c.reach("screen", &first, c.written("screen", "lamps"))
	}
	c.out.Screens = []home.Screen{first}
	for _, id := range slices.Sorted(maps.Keys(c.file.Screens)) {
		at := "screens." + id
		if !idPattern.MatchString(id) {
			c.wrong("%s: an id has lower-case letters, digits and dashes", at)
		}
		if c.file.Screens[id].Name == "" {
			c.wrong("%s: name is missing", at)
		}
		out := c.screen(c.file.Screens[id], first, "screens", id)
		out.ID = id
		if meant := c.written("screens", id, "room") && out.Room == ""; !meant {
			c.reach(at, &out, c.written("screens", id, "lamps"))
		}
		c.out.Screens = append(c.out.Screens, out)
	}
	for _, s := range c.out.Screens {
		for _, g := range s.Graphs {
			if !slices.Contains(c.out.Graphs, g) {
				c.out.Graphs = append(c.out.Graphs, g)
			}
		}
	}
}

// screen checks the keys that stand at a place of the file. What is not written comes from base, which was checked already.
// Only a room brings its own lamps and moods: those of another screen would reach beyond it.
func (c *checker) screen(s screen, base home.Screen, place ...string) home.Screen {
	at := strings.Join(place, ".")
	written := func(key string) bool { return c.written(append(slices.Clone(place), key)...) }
	out := base
	out.Name = s.Name
	if written("room") {
		if out.Room = s.Room; s.Room != "" {
			c.inRoom(at, out.Room)
			if _, lit := c.out.Groups[out.Room]; !lit {
				c.warn("%s: the room %q has no lamp, so this screen has no \"Off\"", at, out.Room)
			}
			out.Rows, out.Moods = nil, nil
			if _, lit := c.out.Groups[out.Room]; lit && !written("lamps") {
				c.warn("%s: it shows no lamp; a screen with a room of its own names its lamps", at)
			}
		}
	}
	if written("lamps") {
		c.list(at+".lamps", s.Lamps, most)
		out.Rows = nil
		c.lamps(at, s.Lamps, &out)
		c.lampsOutside(at, &out)
	}
	if written("moods") {
		c.list(at+".moods", s.Moods, most)
		out.Moods = c.screenMoods(at, s.Moods)
		c.moodsOutside(at, &out)
	}
	if written("numbers") {
		c.list(at+".numbers", s.Numbers, most)
		out.Numbers = c.sources(at+".numbers", s.Numbers)
	}
	if written("graphs") {
		c.list(at+".graphs", s.Graphs, 0)
		out.Graphs = c.sources(at+".graphs", s.Graphs)
	}
	if written("plugs") || base.Plugs == nil {
		c.list(at+".plugs", s.Plugs, 0)
		out.Plugs = c.plugs(at, s.Plugs)
	}
	if written("music") {
		out.Music = s.Music
		if t := c.out.Thing(s.Music); s.Music != "" && !c.broken(s.Music) && (t == nil || !t.Caps.Media) {
			c.wrong("%s.music: %q does not play music%s", at, s.Music, suggest(s.Music, c.thingIDs(func(t Thing) bool { return t.Caps.Media })))
		}
	}
	if written("calendar") {
		out.NoCalendar = !s.Calendar
	}
	if written("kiosk") {
		out.Kiosk = s.Kiosk
	}
	out.Time = c.top(at, s.Top, written("top"), out.Kiosk)
	return out
}

// top reports whether the time stands large. Where nobody chose, it does on a kiosk, which may hide the clock of its device,
// and in a home without weather.
func (c *checker) top(at, value string, written, kiosk bool) bool {
	if written {
		c.oneOf(at+".top", value, "temperature", "time")
	} else {
		value = c.file.Screen.Top
	}
	weather := len(c.thingIDs(func(t Thing) bool { return t.Caps.Forecast })) > 0
	switch {
	case value == "":
		return kiosk || !weather
	case written && value == "temperature" && !weather && !slices.ContainsFunc(slices.Collect(maps.Keys(c.file.Things)), c.broken):
		c.wrong("%s.top: no thing knows the temperature outside", at)
	}
	return value == "time"
}

func (c *checker) screenMoods(at string, ids []string) (out []home.Mood) {
	for _, id := range ids {
		i := slices.IndexFunc(c.out.Moods, func(m home.Mood) bool { return m.ID == id })
		if i < 0 {
			c.wrong("%s.moods: there is no mood %q%s", at, id, suggest(id, slices.Sorted(maps.Keys(c.file.Moods))))
			continue
		}
		out = append(out, c.out.Moods[i])
	}
	return out
}

// lampsOutside warns of lamps that the "Off" of a screen for one room leaves on.
func (c *checker) lampsOutside(at string, s *home.Screen) {
	for _, r := range s.Rows {
		for _, id := range r.Things {
			if t := c.out.Thing(id); s.Room != "" && t != nil && c.placed(id) && t.Caps.Class == home.Light && t.Room != s.Room {
				c.warn("%s.lamps: %q is not in the room %q, so \"Off\" leaves it on", at, id, s.Room)
			}
		}
	}
}

// moodsOutside warns of moods that also change lamps outside of a screen's room. One that names nothing is an "Off" for the
// whole home, and clearly meant.
func (c *checker) moodsOutside(at string, s *home.Screen) {
	for _, m := range s.Moods {
		switch {
		case s.Room == "" || m.Room == s.Room || len(c.lit()) < 2:
		case m.Room != "":
			c.warn("%s.moods: %q is for the room %q, not for %q", at, m.ID, m.Room, s.Room)
		case len(m.Sets) > 0:
			c.warn("%s.moods: %q is for the whole home, so it also switches off lamps outside of %q", at, m.ID, s.Room)
		}
	}
}

// lit names the rooms that have lamps; "" stands for lamps in no room.
func (c *checker) lit() map[string]bool {
	out := map[string]bool{}
	for _, t := range c.out.Things {
		if t.Caps.Class == home.Light {
			out[t.Room] = true
		}
	}
	return out
}

func (c *checker) list(key string, ids []string, limit int) {
	if limit > 0 && len(ids) > limit {
		c.wrong("%s: %d fit on the screen, not %d", key, limit, len(ids))
	}
	for i, id := range ids {
		if slices.Contains(ids[:i], id) {
			c.wrong("%s: %q is named twice", key, id)
		}
	}
}

func (c *checker) lamps(at string, ids []string, out *home.Screen) {
	switches := func(t Thing) bool { return t.Caps.Switch && t.Locked == "" }
	for _, id := range ids {
		t, g := c.out.Thing(id), c.out.Groups[id]
		switch {
		case c.broken(id):
		case len(g.Lamps) > 0:
			out.Rows = append(out.Rows, home.Row{ID: id, Name: g.Name, Icon: g.Icon, Group: true, Things: g.Lamps})
		case c.isRoom(id):
			if c.allPlaced() {
				c.wrong("%s.lamps: the room %q has no lamp", at, id)
			}
		case t == nil:
			known := append(slices.Sorted(maps.Keys(c.out.Groups)), c.thingIDs(switches)...)
			c.wrong("%s.lamps: there is no thing, group or room %q%s", at, id, suggest(id, known))
		case t.Locked != "":
			c.wrong("%s.lamps: %q is locked", at, id)
		case !t.Caps.Switch:
			c.wrong("%s.lamps: %q cannot be switched", at, id)
		default:
			out.Rows = append(out.Rows, home.Row{ID: id, Name: t.Name, Icon: t.Icon, Things: []string{id}})
		}
	}
	c.names(at, out)
}

// names tells lamps of one name apart by their rooms, and warns of names that will be cut.
func (c *checker) names(at string, s *home.Screen) {
	plain := slices.Clone(s.Rows)
	for i, r := range plain {
		alike := slices.ContainsFunc(plain, func(o home.Row) bool { return o.ID != r.ID && o.Name == r.Name })
		if t := c.out.Thing(r.ID); alike && t != nil {
			s.Rows[i].Name = home.Called(c.out.Room(t.Room), r.Name)
		}
	}
	three := len(s.Rows) == most
	for _, r := range s.Rows {
		if s.Icons() || look.NameFits(r.Name, three) {
			continue
		}
		hint := ""
		if three {
			hint = "; an icon on each of the three fits"
		}
		c.warn("%s.lamps: the name %q is too wide for its lamp and will be cut%s", at, r.Name, hint)
	}
}

// reach refuses a screen with the lamps of one room, but the "Off" of another or of the whole home.
func (c *checker) reach(at string, s *home.Screen, written bool) {
	if !written || s.Room != "" && !c.isRoom(s.Room) {
		return
	}
	rooms := map[string]bool{}
	for _, r := range s.Rows {
		for _, id := range r.Things {
			t := c.out.Thing(id)
			if !c.placed(id) {
				return // that is a mistake of its own
			}
			if t.Caps.Class == home.Light {
				rooms[t.Room] = true
			}
		}
	}
	if len(rooms) != 1 || rooms[""] || rooms[s.Room] || len(c.lit()) < 2 {
		return
	}
	for room := range rooms {
		if s.Room == "" {
			c.wrong("%s: all its lamps are in %q, but \"Off\" is for the whole home; write room = %q, or room = \"\" if that is meant", at, room, room)
			continue
		}
		c.wrong("%s: all its lamps are in %q, but \"Off\" is for %q; write room = %q", at, room, s.Room, room)
	}
}

func (c *checker) sources(key string, names []string) (out []home.Source) {
	metered := len(c.thingIDs(func(t Thing) bool { return slices.Contains(t.Caps.Readings, home.Power) })) > 0
	for _, name := range names {
		if name == string(home.Power) && metered {
			out = append(out, home.Source{Quantity: home.Power})
			continue
		}
		id, quantity, _ := strings.Cut(name, ".")
		t := c.out.Thing(id)
		switch {
		case c.broken(id):
		case t == nil || !slices.Contains(t.Caps.Readings, home.Quantity(quantity)):
			var all []string
			for _, t := range c.out.Things {
				for _, q := range t.Caps.Readings {
					all = append(all, t.ID+"."+string(q))
				}
			}
			c.wrong("%s: nothing measures %q%s", key, name, suggest(name, append(all, string(home.Power))))
		default:
			out = append(out, home.Source{Thing: id, Quantity: home.Quantity(quantity)})
		}
	}
	return out
}

// plugs puts the named ones first. The others follow, so that none is forgotten.
func (c *checker) plugs(at string, named []string) []string {
	plugs := c.thingIDs(func(t Thing) bool { return t.Caps.Class == home.Plug })
	for _, id := range named {
		if !slices.Contains(plugs, id) && !c.broken(id) {
			c.wrong("%s.plugs: there is no plug %q%s", at, id, suggest(id, plugs))
		}
	}
	out := slices.Clone(named)
	for _, id := range plugs {
		if !slices.Contains(named, id) {
			out = append(out, id)
		}
	}
	return out
}
