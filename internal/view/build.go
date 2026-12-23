package view

import (
	"slices"
	"strings"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
)

type builder struct {
	s      *home.Snapshot
	screen *home.Screen
	now    time.Time // in the home's zone
	zone   *time.Location
}

func newBuilder(s *home.Snapshot, now time.Time) *builder {
	zone := s.House.Zone
	if zone == nil {
		zone = time.UTC
	}
	return &builder{s: s, screen: &home.Screen{}, now: now.In(zone), zone: zone}
}

// Build makes the view of a snapshot on one screen at a moment. The same arguments always give the same view.
func Build(s *home.Snapshot, screen *home.Screen, now time.Time) View {
	b := newBuilder(s, now)
	b.screen = screen
	v := b.empty(now)
	v.Time, v.Kiosk = screen.Time, screen.Kiosk
	v.Screens = b.screens(func(o home.Screen) bool { return o.ID == screen.ID })
	v.Weather = b.weather(v.Night)
	v.Sky = b.sky(v.Weather)
	v.Trouble = b.trouble()
	v.Lines = b.lines(v.Trouble)
	v.Numbers = b.numbers()
	v.Music = b.music()
	v.Rows, v.Light = b.rows()
	v.Moods, v.Off = b.moods()
	v.Devices = b.devices()
	v.Room = b.roomPage()
	v.Power = b.power()
	v.Day = b.days()
	v.Accounts = b.accounts()
	return v
}

// Choose is the view for a client that asked for a screen there is not. It shows nothing of the home, because every
// screen has its own lamps and its own "Off".
func Choose(s *home.Snapshot, now time.Time) View {
	b := newBuilder(s, now)
	v := b.empty(now)
	v.Screens, v.Choose = b.screens(func(home.Screen) bool { return false }), true
	return v
}

// empty is what every view has.
func (b *builder) empty(now time.Time) View {
	_, offset := b.now.Zone()
	return View{
		Run: b.s.Run, Rev: b.s.Rev, Now: now, Offset: offset,
		Monday: b.s.House.Monday, Clock24: b.s.House.Clock24,
		Night: night(b.s.House.Latitude, b.s.House.Longitude, now),
	}
}

func (b *builder) screens(on func(home.Screen) bool) (out []ScreenLink) {
	for _, s := range b.s.Screens {
		link := ScreenLink{ID: s.ID, Name: s.Name, On: on(s)}
		if link.Name == "" {
			link.Name = "Home"
		}
		out = append(out, link)
	}
	if len(out) == 1 && out[0].On {
		return nil
	}
	return out
}

// find gives the things a function picks, by id.
func (b *builder) find(fits func(*home.Thing) bool) (out []*home.Thing) {
	for i := range b.s.Things {
		if t := &b.s.Things[i]; fits(t) {
			out = append(out, t)
		}
	}
	return out
}

func (b *builder) first(fits func(*home.Thing) bool) *home.Thing {
	if all := b.find(fits); len(all) > 0 {
		return all[0]
	}
	return nil
}

func byName(a, b *home.Thing) int { return strings.Compare(a.Name, b.Name) }

// value is a reading of a thing that answers.
func value(t *home.Thing, q home.Quantity) (float64, bool) {
	if t == nil || !t.Known || t.Condition == home.Silent {
		return 0, false
	}
	v, ok := t.State.Readings[q]
	return v, ok
}

// account finds the sign-in a thing needs; nil when it needs none.
func (b *builder) account(t *home.Thing) *home.Account {
	if t == nil || t.Kind.Account == "" {
		return nil
	}
	i := slices.IndexFunc(b.s.Accounts, func(a home.Account) bool { return a.ID == t.Kind.Account })
	if i < 0 {
		return nil
	}
	return &b.s.Accounts[i]
}

func (b *builder) signedOut(t *home.Thing) bool {
	a := b.account(t)
	return a != nil && !a.SignedIn
}

// roomShows picks what Room lists: everything that is neither lamp nor plug and has a setting or a reading.
func roomShows(t *home.Thing) bool {
	return t.Caps.Class == home.Other && t.Caps.Device()
}

// watts sums the metered plugs, with a plus while one of them does not answer. It is unknown while one was never heard
// from, and when none answers.
func (b *builder) watts() (text string, sum float64) {
	heard, missing := 0, ""
	for _, t := range b.find(func(t *home.Thing) bool { return slices.Contains(t.Caps.Readings, home.Power) }) {
		if !t.Known && answers(t) {
			return unknown, 0
		}
		if v, ok := value(t, home.Power); ok {
			sum += v
			heard++
		} else {
			missing = "+"
		}
	}
	if heard == 0 {
		return unknown, 0
	}
	amount, unit, _ := strings.Cut(b.figure(home.Power, sum), " ")
	return amount + missing + " " + unit, sum
}

func (b *builder) numbers() (out []Number) {
	if devices := b.find(isDevice); len(b.screen.Numbers) == 0 && len(devices) > 0 {
		return []Number{{Value: number(float64(len(devices)), 0), Label: "Devices", Name: "Devices", Opens: OpensDevices}}
	}
	for _, src := range b.screen.Numbers {
		info := home.Quantities[src.Quantity]
		n := Number{Value: unknown, Label: info.Label, Name: info.Label, Opens: OpensRoom}
		if src.Thing == "" {
			n.Opens = OpensPower
			n.Value, _ = b.watts()
			out = append(out, n)
			continue
		}
		t := b.s.Thing(src.Thing)
		if t == nil {
			continue
		}
		if t.Caps.Class == home.Plug {
			n.Opens = OpensPower
		}
		if room := b.room(t.Room); src.Quantity == home.Temperature && room != "" {
			n.Label, n.Name = room, room
		}
		if v, ok := value(t, src.Quantity); ok {
			n.Value = b.figure(src.Quantity, v)
			n.Alarm = slices.Contains(t.Alarms, src.Quantity)
			n.Label = b.under(t, src.Quantity, v, n.Alarm)
		}
		out = append(out, n)
	}
	return out
}

// under is the label below a figure that has a value.
func (b *builder) under(t *home.Thing, q home.Quantity, v float64, alarm bool) string {
	info := home.Quantities[q]
	if q == home.Temperature {
		if room := b.room(t.Room); room != "" {
			return room
		}
		if humidity, ok := value(t, home.Humidity); ok {
			return info.Label + ", " + b.reading(home.Humidity, humidity)
		}
		return info.Label
	}
	if len(info.Words) == 0 {
		return info.Name
	}
	if alarm {
		return info.Words[len(info.Words)-1].Text // so that the word never contradicts the warning
	}
	return info.Word(v)
}

func seen(c *home.Color) look.RGB {
	if c == nil {
		return look.Bulb
	}
	return c.Seen()
}
