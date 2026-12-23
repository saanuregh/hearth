package view

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

func (d *drawing) title() string {
	if d.thing == nil {
		return "Power history"
	}
	name := d.called(d.thing)
	switch q := home.Quantity(d.fact); q {
	case home.Temperature, home.Humidity:
		if d.thing.Caps.Forecast {
			return "Outside " + string(q)
		}
		if room := d.room(d.thing.Room); room != "" {
			name = room
		}
	}
	return name + " " + factWord(d.fact)
}

// factWord is the name of a fact inside a sentence.
func factWord(fact string) string {
	if fact == home.FactOn {
		return "on and off"
	}
	return strings.ToLower(home.Quantities[home.Quantity(fact)].Name)
}

func (d *drawing) period() string {
	from, last := d.From.In(d.zone), d.To.Add(-time.Hour).In(d.zone)
	switch d.Span {
	case home.SpanDay:
		switch d.daysTo(from) {
		case 0:
			return "Today"
		case -1:
			return "Yesterday"
		}
		if from.Year() != d.now.Year() {
			return from.Format("2 Jan 2006")
		}
		return from.Format("Mon 2 Jan")
	case home.SpanWeek:
		if d.running {
			return "This week"
		}
		return between(from, last)
	case home.SpanMonth:
		return from.Format("January 2006")
	}
	return from.Format("2006")
}

// between is a span of days, such as "14 to 20 Dec".
func between(from, last time.Time) string {
	switch {
	case from.Month() == last.Month() && from.Day() == last.Day():
		return last.Format("2 Jan")
	case from.Month() == last.Month():
		return from.Format("2") + " to " + last.Format("2 Jan")
	}
	return from.Format("2 Jan") + " to " + last.Format("2 Jan")
}

func used(kwh float64, gap bool) string {
	if gap {
		return energy(kwh) + "+ kWh"
	}
	return energy(kwh) + " kWh"
}

// hours writes a time as "2 h 10".
func hours(h float64) string {
	minutes := int(math.Round(h * 60))
	if minutes >= 100*60 {
		return number(h, 0) + " h"
	}
	return fmt.Sprintf("%d h %02d", minutes/60, minutes%60)
}

// said writes what a piece comes to as a large figure.
func (d *drawing) said(p home.Piece) string {
	if p.Known == 0 {
		return unknown
	}
	switch d.kind {
	case home.KindCounter:
		return used(p.Gain, p.Gap)
	case home.KindSwitch:
		return hours(p.On / 3600)
	case home.KindNumber, home.KindWord:
	}
	text := d.figure(d.quantity, p.Mean)
	if amount, unit, ok := strings.Cut(text, " "); ok && d.thing == nil && p.Gap { // as everywhere else, while a plug is silent
		return amount + "+ " + unit
	}
	return text
}

func times(n int) string {
	switch n {
	case 1:
		return "once"
	case 2:
		return "twice"
	}
	return number(float64(n), 0) + " times"
}

// end writes an end of the axis, which is round.
func (d *drawing) end(v float64) string {
	if unit := home.Quantities[d.quantity].Unit; unit == "W" {
		return axisEnd(d.quantity, v) + " " + unit
	}
	return axisEnd(d.quantity, v)
}

func axisEnd(q home.Quantity, v float64) string {
	info := home.Quantities[q]
	text := number(v, max(0, info.Decimals-1))
	if info.Unit == "°" || info.Unit == "%" {
		return text + info.Unit
	}
	return text
}

func litWord(l home.Lit) string {
	switch {
	case !l.On:
		return "Off"
	case l.Level > 0:
		return number(l.Level, 0) + "%"
	}
	return "On"
}

func (d *drawing) beforeWord() string {
	switch d.Span {
	case home.SpanDay:
		if d.running {
			return "yesterday"
		}
		return "the day before"
	case home.SpanWeek:
		return "a week before"
	case home.SpanMonth:
		return "a month before"
	}
	return "a year before"
}

func (d *drawing) when(at time.Time) string {
	bars := d.shape() == ShapeBars
	switch d.Span {
	case home.SpanDay:
		return d.clock(at)
	case home.SpanWeek:
		if !bars {
			return at.Format("Mon 2") + ", " + d.hour(at)
		}
	case home.SpanYear:
		if bars {
			return at.Format("January")
		}
	case home.SpanMonth:
	}
	return at.Format("Mon 2 Jan")
}

// beforeName is the span that a chart is compared with.
func (d *drawing) beforeName() string {
	last := d.From.Add(-time.Hour).In(d.zone)
	switch d.Span {
	case home.SpanDay:
		if d.running {
			return "Yesterday"
		}
		return "Day before"
	case home.SpanWeek:
		if d.running {
			return "Last week, to " + d.now.Format("Mon")
		}
		return "Week before"
	case home.SpanMonth:
		if d.running {
			end := min(last.Day(), d.now.Day())
			first := time.Date(last.Year(), last.Month(), 1, 12, 0, 0, 0, d.zone)
			return between(first, first.AddDate(0, 0, end-1))
		}
		return last.Format("January")
	}
	if d.running {
		return last.Format("2006") + ", to " + d.now.Format("2 Jan")
	}
	return last.Format("2006")
}
