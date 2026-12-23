package viewtest

import (
	"math"
	"strings"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

// began is when the invented history begins.
var began = At(0, 0).AddDate(-1, -9, 0)

// Chart invents what the history would say about a fact: the same for the same question.
func (w *World) Chart(name string, span home.Span, at time.Time) home.Chart {
	at = at.In(zone)
	y, m, d := at.Date()
	begin := func(later int) time.Time {
		switch span {
		case home.SpanDay:
			return time.Date(y, m, d+later, 0, 0, 0, 0, zone)
		case home.SpanWeek:
			return time.Date(y, m, d-int(at.Weekday())+7*later, 0, 0, 0, 0, zone)
		case home.SpanMonth:
			return time.Date(y, m+time.Month(later), 1, 0, 0, 0, 0, zone)
		}
		return time.Date(y+later, 1, 1, 0, 0, 0, 0, zone)
	}
	fact := name[strings.LastIndexByte(name, '.')+1:]
	power := fact == string(home.Power)
	bars := (power || home.KindOf(fact) == home.KindSwitch) && span != home.SpanDay
	c := home.Chart{Span: span, From: begin(0), To: begin(1), Now: w.Now, Began: began, Parts: map[string]home.Piece{}}
	step := func(at time.Time) time.Time {
		switch {
		case bars && span == home.SpanYear:
			return at.AddDate(0, 1, 0)
		case bars || span == home.SpanYear || span == home.SpanMonth:
			return at.AddDate(0, 0, 1)
		}
		return at.Add(map[home.Span]time.Duration{home.SpanDay: 5 * time.Minute, home.SpanWeek: time.Hour}[span])
	}
	pieces := func(from, to, until time.Time) (out []home.Piece, whole home.Piece) {
		for at := from; at.Before(to); at = step(at) {
			p := home.Piece{}
			if at.Before(until) && !at.Before(began) {
				p = piece(at, min(until.Sub(at), step(at).Sub(at)).Hours(), fact, bars)
				gap := span == home.SpanDay && !power && at.Hour() == 8
				if gap {
					p = home.Piece{Gap: true}
				} else {
					whole = add(whole, p)
				}
			}
			out = append(out, p)
		}
		return out, whole
	}
	before := begin(-1)
	c.Pieces, c.Whole = pieces(c.From, c.To, w.Now)
	c.Before, c.Same = pieces(before, c.From, c.From)
	if w.Now.Before(c.To) && span != home.SpanDay {
		_, c.Same = pieces(before, c.From, before.Add(w.Now.Sub(c.From)))
	}
	for at := c.From; ; at = step(at) {
		if !at.Before(c.To) {
			c.Bounds = append(c.Bounds, c.To)
			break
		}
		c.Bounds = append(c.Bounds, at)
	}
	if power {
		used := c.Whole
		if span == home.SpanDay {
			c.Used = home.Piece{Known: 1, Gain: c.Whole.Mean * c.Whole.Known / 3.6e6}
			c.UsedBefore = home.Piece{Known: 1, Gain: c.Same.Mean * c.Same.Known / 3.6e6}
			used = c.Used
		}
		if name == fact {
			for id, share := range map[string]float64{"power-pc": .755, "power-accessories-1": .2, "power-accessories-2": .011, "old-plug": .034} {
				c.Parts[id] = home.Piece{Known: 1, Gain: used.Gain * share}
			}
		}
	}
	if span == home.SpanDay && fact == home.FactOn {
		c.Lit, c.LitBefore = lit(c.From, w.Now), lit(before, c.From)
		c.Whole.On, c.Whole.Known = 0, 1
		for _, l := range c.Lit {
			if l.On {
				c.Whole.On += l.To.Sub(l.From).Seconds()
			}
		}
	}
	return c
}

func piece(at time.Time, hours float64, fact string, bars bool) home.Piece {
	t := float64(at.Unix()) / 3600
	if hours > 12 {
		at = at.Add(12 * time.Hour) // a mean of the day
	}
	wave := math.Sin((float64(at.Hour())+float64(at.Minute())/60-9)*math.Pi/12) + 0.15*math.Sin(t*3.7) + 0.4*math.Sin(t/90)
	p := home.Piece{Known: hours * 3600}
	base, swing := 25.2, 1.2
	switch fact {
	case string(home.Humidity):
		base, swing = 60, -7
	case string(home.PM25):
		base, swing = 12, 5
	case string(home.Power):
		base, swing = 160, 20
		if h := at.Hour(); h >= 9 && h < 22 {
			base, swing = 620, 60
		}
		if bars {
			p.Gain = hours / 24 * (2.7 + 0.8*math.Sin(t/61) + 0.5*math.Sin(t/733))
		}
	case home.FactOn:
		p.On = hours * 3600 * (0.2 + 0.08*math.Sin(t/37))
		p.Times = int(hours / 8)
	}
	p.Mean = base + swing*wave
	around := math.Abs(swing) * (0.1 + 0.5*math.Min(1, hours/6))
	p.Low, p.High = p.Mean-around, p.Mean+around
	p.First, p.Last = p.Mean, p.Mean
	return p
}

func add(a, b home.Piece) home.Piece {
	if a.Known == 0 {
		return b
	}
	known := a.Known + b.Known
	return home.Piece{
		Known: known, Mean: (a.Mean*a.Known + b.Mean*b.Known) / known, Low: min(a.Low, b.Low), High: max(a.High, b.High),
		Gain: a.Gain + b.Gain, On: a.On + b.On, Times: a.Times + b.Times,
	}
}

func lit(day, until time.Time) (out []home.Lit) {
	add := func(from, to float64, on bool, level float64, c home.Color) {
		l := home.Lit{From: day.Add(time.Duration(from * float64(time.Hour))), To: day.Add(time.Duration(to * float64(time.Hour))), On: on, Level: level, Color: &c}
		if l.To.After(until) {
			l.To = until
		}
		if l.From.Before(l.To) {
			out = append(out, l)
		}
	}
	shift := float64(day.Day()%3) / 4
	add(0, 6.5+shift, false, 0, Warm)
	add(6.5+shift, 7, true, 90, Neutral)
	add(7, 8, true, 60, Neutral)
	add(8, 12, false, 0, Warm)
	add(13.5, 18+shift/3, false, 0, Warm) // it did not answer around noon
	add(18+shift/3, 23, true, 45, Warm)
	add(23, 24, true, 20, Orange)
	return out
}
