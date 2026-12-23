package hub

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/saanuregh/hearth/internal/history"
	"github.com/saanuregh/hearth/internal/home"
)

// record tells the history what a thing says now: only what it reported, never what it was asked for.
func (h *Hub) record(t *thing, now time.Time) {
	if t.Private {
		return
	}
	for _, fact := range t.facts {
		h.past.Record(now, fact.name, t.says(fact.fact))
	}
}

type factName struct{ fact, name string }

func factNames(id string, caps home.Caps) (all []factName) {
	for _, fact := range caps.Facts() {
		all = append(all, factName{fact, id + "." + fact})
	}
	return all
}

// says is the value of a fact as a text, as exact as a screen shows it.
func (t *thing) says(fact string) string {
	s := &t.State
	if !t.Known || t.Condition == home.Silent {
		return history.Unknown
	}
	switch fact {
	case home.FactOn:
		if s.On != nil {
			if *s.On {
				return "1"
			}
			return "0"
		}
	case home.FactLevel:
		if s.Level != nil {
			return strconv.Itoa(*s.Level)
		}
	case home.FactColor:
		if s.Color != nil {
			return s.Color.String()
		}
	case home.FactMode:
		if s.Mode != nil && *s.Mode != "" {
			return word(string(*s.Mode))
		}
	case home.FactFault:
		if s.Fault == "" {
			return home.NoFault
		}
		return word(s.Fault)
	default:
		v, ok := s.Readings[home.Quantity(fact)]
		switch {
		case ok:
		case fact == string(home.EnergyUsed) && t.Caps.Metered():
			v, ok = t.energy, true
		case fact == string(home.Temperature) && s.Forecast != nil:
			v, ok = s.Forecast.Temperature, true
		}
		if ok {
			text := strconv.FormatFloat(v, 'f', home.Quantities[home.Quantity(fact)].Decimals, 64)
			if strings.Trim(text, "-0.") == "" {
				text = strings.TrimPrefix(text, "-")
			}
			return text
		}
	}
	return history.Unknown
}

// word keeps a text of a driver in one piece, such as "filter_door_is_open".
func word(text string) string { return strings.Join(strings.Fields(text), "_") }

// lastDay fills the small graphs with what the history knows.
func (h *Hub) lastDay(now time.Time) graphs {
	out := newGraphs(len(h.config.Graphs), now)
	minute := now.Truncate(time.Minute)
	bounds := make([]time.Time, longestHistory+1)
	for i := range bounds {
		bounds[i] = minute.Add(time.Duration(i-longestHistory) * time.Minute)
	}
	lines, first := make([][]*float64, len(h.config.Graphs)), longestHistory
	for i, s := range h.config.Graphs {
		of := history.Of{Fact: string(s.Quantity)}
		if s.Thing != "" {
			of.Things = h.config.Thing(s.Thing).IDs()
		}
		pieces, err := h.past.Pieces(of, bounds, now)
		if err != nil {
			h.log.Error("a part of the last day cannot be read", "reason", err)
		}
		lines[i] = make([]*float64, longestHistory)
		for j, p := range pieces {
			if p.Known > 0 && !(s.Thing == "" && p.Gap) { // a total without one of its plugs is none
				lines[i][j] = new(p.Mean)
				first = min(first, j)
			}
		}
	}
	if points := longestHistory - first; points > 0 {
		for i := range lines {
			lines[i] = lines[i][first:]
		}
		out.show(minute, points, lines)
	}
	return out
}

// Chart is one fact of a thing, such as "purifier.pm25", or the power of all plugs, "power". It reads files, so it runs
// on the goroutine of whoever asks.
func (h *Hub) Chart(name string, span home.Span, at time.Time) (home.Chart, error) {
	ask := history.Ask{Span: span, At: at, Monday: h.config.House.Monday}
	id, fact, one := strings.Cut(name, ".")
	switch t := h.config.Thing(id); {
	case name == string(home.Power):
		ask.Of = history.Of{Fact: name, Now: h.former}
	case !one || t == nil || !slices.Contains(t.Caps.Facts(), fact) || home.KindOf(fact) == home.KindWord:
		return home.Chart{}, ErrUnknown
	default:
		ask.Of = history.Of{Things: t.IDs(), Fact: fact}
	}
	if !slices.Contains([]home.Span{home.SpanDay, home.SpanWeek, home.SpanMonth, home.SpanYear}, span) {
		return home.Chart{}, ErrInvalid
	}
	c, err := h.past.Chart(ask, h.clock())
	if err != nil {
		h.log.Error("a part of the history cannot be read", "reason", err) // its place in the chart stays empty
	}
	return c, nil
}
