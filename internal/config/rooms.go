package config

import (
	"cmp"
	"maps"
	"slices"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
)

func (c *checker) icon(at, name string) {
	if _, known := look.Icons[name]; name != "" && !known {
		c.wrong("%s: there is no icon %q%s", at, name, suggest(name, slices.Sorted(maps.Keys(look.Icons))))
	}
}

func (c *checker) isRoom(id string) bool { _, known := c.file.Rooms[id]; return known }

func (c *checker) inRoom(at, room string) {
	if !c.isRoom(room) {
		c.wrong("%s: there is no room %q%s", at, room, suggest(room, slices.Sorted(maps.Keys(c.file.Rooms))))
	}
}

// placed reports whether it is known where a thing is: neither the thing nor its room has a mistake of its own.
func (c *checker) placed(id string) bool {
	room, named := c.file.Things[id]["room"]
	text, _ := room.(string)
	return c.out.Thing(id) != nil && (!named || c.isRoom(text))
}

// allPlaced reports whether a room without lamps really has none.
func (c *checker) allPlaced() bool {
	for id := range c.file.Things {
		if !c.placed(id) {
			return false
		}
	}
	return true
}

// rooms makes a group of the lamps of each room, so that a room can do what a group can.
func (c *checker) rooms() {
	for _, id := range slices.Sorted(maps.Keys(c.file.Rooms)) {
		r, at := c.file.Rooms[id], "rooms."+id
		c.claim(id, at)
		c.icon(at, r.Icon)
		if r.Name == "" {
			c.wrong("%s: name is missing", at)
		}
		c.out.Rooms = append(c.out.Rooms, home.Room{ID: id, Name: r.Name, Icon: r.Icon})
		if lamps := c.thingIDs(func(t Thing) bool { return t.Room == id && t.Caps.Class == home.Light }); len(lamps) > 0 {
			c.out.Groups[id] = Group{Name: r.Name, Icon: r.Icon, Lamps: lamps}
		}
	}
	// By name, because Nix keeps no order.
	slices.SortStableFunc(c.out.Rooms, func(a, b home.Room) int { return cmp.Compare(a.Name, b.Name) })

	type place struct{ room, name string }
	used := map[place]string{}
	for _, t := range c.out.Things {
		if !t.Caps.Device() {
			continue
		}
		at := place{t.Room, t.Name}
		if other, taken := used[at]; taken && len(c.file.Rooms) > 0 {
			c.warn("things.%s and things.%s are both called %q in the same place", other, t.ID, t.Name)
		}
		used[at] = t.ID
	}
}
