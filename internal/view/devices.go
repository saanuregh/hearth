package view

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/saanuregh/hearth/internal/home"
)

func isDevice(t *home.Thing) bool { return t.Caps.Device() }

// room is the name of a room; "" for none.
func (b *builder) room(id string) string {
	i := slices.IndexFunc(b.s.Rooms, func(r home.Room) bool { return r.ID == id })
	if i < 0 {
		return ""
	}
	return b.s.Rooms[i].Name
}

// called is the name of a thing, with its room when another device has the same name.
func (b *builder) called(t *home.Thing) string {
	alike := b.find(func(o *home.Thing) bool { return isDevice(o) && o.ID != t.ID && o.Name == t.Name })
	if len(alike) == 0 {
		return t.Name
	}
	return home.Called(b.room(t.Room), t.Name)
}

// devices lists everything in the home by room: first the screen's own room, last what stands in none.
func (b *builder) devices() (out []Place) {
	own := func(r home.Room) bool { return r.ID == b.screen.Room }
	rooms := slices.DeleteFunc(slices.Clone(b.s.Rooms), own)
	if i := slices.IndexFunc(b.s.Rooms, own); i >= 0 {
		rooms = slices.Insert(rooms, 0, b.s.Rooms[i])
	}
	none := home.Room{}
	if len(rooms) > 0 {
		none.Name = "No room"
	}
	rooms = append(rooms, none)
	for _, r := range rooms {
		here := b.find(func(t *home.Thing) bool { return isDevice(t) && t.Room == r.ID })
		if len(here) == 0 {
			continue
		}
		order := []home.Class{home.Light, home.Plug, home.Other}
		slices.SortStableFunc(here, func(a, c *home.Thing) int {
			return cmp.Or(slices.Index(order, a.Caps.Class)-slices.Index(order, c.Caps.Class), byName(a, c))
		})
		place := Place{Name: r.Name, Icon: r.Icon}
		for _, t := range here {
			place.Things = append(place.Things, b.device(t))
		}
		out = append(out, place)
	}
	return out
}

func (b *builder) device(t *home.Thing) Thing {
	d := Thing{
		ID: t.ID, Name: t.Name, Switch: t.Caps.Switch, Locked: t.Locked != "", Confirm: t.Confirm,
		On: t.On(), Dead: !answers(t),
	}
	switch {
	case t.Caps.Dim:
		d.Opens = OpensLight + Opens(t.ID)
	case roomShows(t) && len(t.Caps.Modes) > 0:
		d.Opens = OpensRoom
	default:
		d.Opens = chartOf(t)
	}
	switch {
	case d.Dead:
		d.Text, d.Fault = capital(silence(t)), true
	case !t.Known:
		d.Text = unknown
	case t.State.Fault != "":
		d.Text, d.Fault = capital(t.State.Fault), true
	case !t.FailedAt.IsZero():
		d.Text, d.Fault = "Still "+onOff(d.On), true
		if l := t.Shown().Level; d.On && t.Caps.Dim && l != nil {
			d.Text = "Still " + strconv.Itoa(*l) + "%"
		}
	case !t.Caps.Switch:
		d.Text = b.readings(t)
	case !d.On:
		d.Text = "Off"
	default:
		d.Text = b.doing(t)
		if l := t.Shown().Level; t.Caps.Dim && l != nil {
			d.Text = strconv.Itoa(*l) + "%"
		}
	}
	return d
}

// readings are the first two of a sensor; more do not fit on one line.
func (b *builder) readings(t *home.Thing) string {
	var all []string
	for _, q := range t.Caps.Readings {
		if v, ok := value(t, q); ok && len(all) < 2 {
			all = append(all, b.reading(q, v))
		}
	}
	if len(all) == 0 {
		return unknown
	}
	return strings.Join(all, ", ")
}
