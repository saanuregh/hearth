package view

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

func (b *builder) roomPage() Room {
	room := Room{Title: "Room"}
	if len(b.s.Rooms) > 0 {
		room.Title = "Sensors" // it is about the whole home
	}
	for _, src := range b.screen.Graphs {
		room.Graphs = append(room.Graphs, b.graph(src))
	}
	things := b.find(roomShows)
	slices.SortStableFunc(things, func(a, c *home.Thing) int { // things with modes first
		return min(1, len(c.Caps.Modes)) - min(1, len(a.Caps.Modes))
	})
	for _, t := range things {
		room.Things = append(room.Things, b.roomThing(t))
	}
	return room
}

func (b *builder) graph(src home.Source) Graph {
	info := home.Quantities[src.Quantity]
	g := Graph{Value: unknown, Name: info.Name}
	if t := b.s.Thing(src.Thing); t != nil {
		if !t.Private {
			g.Opens = OpensChart + Opens(src.Thing+"."+string(src.Quantity))
		}
		if v, ok := value(t, src.Quantity); ok {
			g.Value, g.Alarm = b.figure(src.Quantity, v), slices.Contains(t.Alarms, src.Quantity)
		}
		// Two graphs of the same reading need the names of their rooms, or of their things.
		same := func(o home.Source) bool { return o.Quantity == src.Quantity && o.Thing != src.Thing }
		near := func(o home.Source) bool {
			other := b.s.Thing(o.Thing)
			return same(o) && other != nil && other.Room == t.Room
		}
		if room := b.room(t.Room); slices.ContainsFunc(b.screen.Graphs, same) {
			if g.Name = t.Name; room != "" && !slices.ContainsFunc(b.screen.Graphs, near) {
				g.Name = room
			}
		}
	} else {
		g.Value, _ = b.watts()
		g.Opens = OpensChart + Opens(home.Power)
	}
	if !stands(info.Unit) {
		g.Name += ", " + info.Unit
	}
	return g
}

func (b *builder) roomThing(t *home.Thing) RoomThing {
	s := t.Shown()
	out := RoomThing{ID: t.ID, Name: b.called(t), On: t.On(), Dead: !answers(t)}
	filter, hasFilter := value(t, home.Filter)
	switch {
	case out.Dead:
		out.Text, out.Fault = capital(silence(t)), true
	case !t.Known:
		out.Text = unknown
	case t.State.Fault != "":
		out.Text, out.Fault = capital(t.State.Fault), true
	case hasFilter:
		out.Text = "Filter " + b.reading(home.Filter, filter) + " left"
	case t.Caps.Settable():
		out.Text = capital(onOff(out.On))
	default:
		out.Opens = chartOf(t)
		var all []string
		for _, q := range t.Caps.Readings {
			if v, ok := value(t, q); ok {
				all = append(all, b.reading(q, v))
			}
		}
		out.Text = strings.Join(all, ", ")
	}

	for _, m := range t.Caps.Modes {
		out.Choices = append(out.Choices, Choice{Name: capital(string(m)), Mode: string(m), On: out.On && s.Mode != nil && *s.Mode == m})
	}
	if t.Caps.Switch {
		if len(t.Caps.Modes) > 0 {
			out.Choices = append(out.Choices, Choice{Name: "Off", On: t.Known && !out.On})
		} else {
			out.Button = true
		}
	}
	if !t.FailedAt.IsZero() && !out.Dead {
		out.Warn = "Still " + onOff(out.On)
		if out.On && s.Mode != nil && *s.Mode != "" {
			out.Warn = "Still " + string(*s.Mode)
		}
	}
	return out
}

const (
	historySpan = 24 * time.Hour
	historyStep = 5 * time.Minute // finer than a screen can show
)

// BuildHistory makes the graphs of Room: 24 hours up to now, in the units of the house, in steps of five minutes.
func BuildHistory(s *home.Snapshot, screen *home.Screen, h home.History) History {
	b := newBuilder(s, h.Until)
	start := h.Until.Add(-historySpan)
	out := History{Marks: []Mark{{0, b.hour(start)}, {12, b.hour(start.Add(historySpan / 2))}, {24, "now"}}}
	if h.Since.After(start.Add(historyStep)) {
		out.Since = "since " + b.since(h.Since)
	}
	for _, src := range screen.Graphs {
		var line []*float64
		if i := slices.Index(s.Sources, src); i >= 0 && i < len(h.Lines) {
			line = h.Lines[i]
		}
		points := make([]*float64, historySpan/historyStep)
		sums, counts := make([]float64, len(points)), make([]int, len(points))
		for j, v := range line {
			at := int(h.Since.Add(time.Duration(j)*time.Minute).Sub(start) / historyStep)
			if v == nil || at < 0 || at >= len(points) {
				continue
			}
			sums[at] += b.inHouse(src.Quantity, *v)
			counts[at]++
		}
		low, high := math.Inf(1), math.Inf(-1)
		for j := range points {
			if counts[j] > 0 {
				sums[j] /= float64(counts[j])
				low, high = min(low, sums[j]), max(high, sums[j])
			}
		}
		if math.IsInf(low, 1) {
			out.Lines = append(out.Lines, GraphLine{Points: points})
			continue
		}
		low, high = axis(src.Quantity, low, high)
		for j := range points {
			if counts[j] > 0 {
				points[j] = new(round((sums[j] - low) / (high - low)))
			}
		}
		out.Lines = append(out.Lines, GraphLine{Points: points, High: axisEnd(src.Quantity, high), Low: axisEnd(src.Quantity, low)})
	}
	return out
}
