package config

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
)

const most = 3 // rows, moods and numbers on the first screen

func (c *checker) warn(format string, a ...any) {
	c.out.Warnings = append(c.out.Warnings, fmt.Sprintf(format, a...))
}

func (c *checker) screens() {
	c.out.Screens = []home.Screen{c.screen("screen", "", c.file.Screen)}
	for _, id := range slices.Sorted(maps.Keys(c.file.Screens)) {
		s, at := c.file.Screens[id], "screens."+id
		if !idPattern.MatchString(id) {
			c.wrong("%s: an id has lower-case letters, digits and dashes", at)
		}
		if s.Name == "" {
			c.wrong("%s: name is missing", at)
		}
		c.out.Screens = append(c.out.Screens, c.screen(at, id, s))
	}
	for _, s := range c.out.Screens {
		for _, g := range s.Graphs {
			if !slices.Contains(c.out.Graphs, g) {
				c.out.Graphs = append(c.out.Graphs, g)
			}
		}
	}
}

func (c *checker) screen(at, id string, s screen) home.Screen {
	out := home.Screen{ID: id, Name: s.Name, Music: s.Music}
	if s.Room != nil {
		out.Room = *s.Room
		c.inRoom(at, out.Room)
		if _, lit := c.out.Groups[out.Room]; !lit {
			c.warn("%s: the room %q has no lamp, so this screen has no \"Off\"", at, out.Room)
		}
	}
	c.list(at+".rows", s.Rows, most)
	c.list(at+".moods", s.Moods, most)
	c.list(at+".numbers", s.Numbers, most)
	c.list(at+".graphs", s.Graphs, 0)
	c.list(at+".plugs", s.Plugs, 0)

	c.rows(at, s.Rows, &out)
	for _, id := range s.Moods {
		i := slices.IndexFunc(c.out.Moods, func(m home.Mood) bool { return m.ID == id })
		if i < 0 {
			c.wrong("%s.moods: there is no mood %q%s", at, id, suggest(id, slices.Sorted(maps.Keys(c.file.Moods))))
			continue
		}
		out.Moods = append(out.Moods, c.out.Moods[i])
	}
	out.Numbers = c.sources(at+".numbers", s.Numbers)
	out.Graphs = c.sources(at+".graphs", s.Graphs)
	out.Plugs = c.plugs(at, s.Plugs)
	if t := c.out.Thing(s.Music); s.Music != "" && !c.broken(s.Music) && (t == nil || !t.Caps.Media) {
		c.wrong("%s.music: %q does not play music%s", at, s.Music, suggest(s.Music, c.thingIDs(func(t Thing) bool { return t.Caps.Media })))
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

func (c *checker) rows(at string, ids []string, out *home.Screen) {
	switches := func(t Thing) bool { return t.Caps.Switch && t.Locked == "" }
	for _, id := range ids {
		t, g := c.out.Thing(id), c.out.Groups[id]
		switch {
		case c.broken(id):
		case len(g.Lamps) > 0:
			out.Rows = append(out.Rows, home.Row{ID: id, Name: g.Name, Icon: g.Icon, Group: true, Things: g.Lamps})
		case c.isRoom(id):
			if c.allPlaced() {
				c.wrong("%s.rows: the room %q has no lamp", at, id)
			}
		case t == nil:
			known := append(slices.Sorted(maps.Keys(c.out.Groups)), c.thingIDs(switches)...)
			c.wrong("%s.rows: there is no thing, group or room %q%s", at, id, suggest(id, known))
		case t.Locked != "":
			c.wrong("%s.rows: %q is locked", at, id)
		case !t.Caps.Switch:
			c.wrong("%s.rows: %q cannot be switched", at, id)
		default:
			out.Rows = append(out.Rows, home.Row{ID: id, Name: t.Name, Icon: t.Icon, Things: []string{id}})
		}
	}
	c.names(at, out)
	c.reach(at, out)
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
		c.warn("%s.rows: the name %q is too wide for its lamp and will be cut%s", at, r.Name, hint)
	}
}

// reach warns of a screen that shows the lamps of one room, but whose "Off" is for the whole home.
func (c *checker) reach(at string, s *home.Screen) {
	rooms, lit := map[string]bool{}, map[string]bool{}
	for _, t := range c.out.Things {
		if t.Caps.Class == home.Light {
			lit[t.Room] = true
			if slices.ContainsFunc(s.Rows, func(r home.Row) bool { return slices.Contains(r.Things, t.ID) }) {
				rooms[t.Room] = true
			}
		}
	}
	if s.ID == "" || s.Room != "" || len(rooms) != 1 || rooms[""] || len(lit) < 2 {
		return
	}
	for room := range rooms {
		c.warn("%s: all its lamps are in %q, but \"Off\" is for the whole home; add room = %q", at, room, room)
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
