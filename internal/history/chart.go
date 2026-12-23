package history

import (
	"errors"
	"math"
	"slices"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

// Ask is what a chart should show.
type Ask struct {
	Of
	Span   home.Span
	At     time.Time // any moment in the span
	Monday bool      // the week begins on it
}

// begin is the start of the span around a moment, or of one so many spans later.
func begin(span home.Span, at time.Time, monday bool, zone *time.Location, later int) time.Time {
	at = at.In(zone)
	y, m, d := at.Date()
	switch span {
	case home.SpanDay:
		d += later
	case home.SpanWeek:
		since := int(at.Weekday())
		if monday {
			since = (since + 6) % 7
		}
		d += 7*later - since
	case home.SpanMonth:
		m, d = m+time.Month(later), 1
	case home.SpanYear:
		y, m, d = y+later, time.January, 1
	}
	return home.Midnight(time.Date(y, m, d, 12, 0, 0, 0, zone), zone, 0)
}

func midnights(from, to time.Time, zone *time.Location) (all []time.Time) {
	for at := from; at.Before(to); at = home.Midnight(at, zone, 1) {
		all = append(all, at)
	}
	return all
}

// steps cuts days into parts of a length.
func steps(from, to time.Time, zone *time.Location, length time.Duration) (all []time.Time) {
	for _, day := range midnights(from, to, zone) {
		next := home.Midnight(day, zone, 1)
		for at := day; at.Before(next); at = at.Add(length) {
			all = append(all, at)
		}
	}
	return append(all, to)
}

// side is one of the two spans of a chart.
type side struct {
	pieces []home.Piece
	whole  home.Piece // of the part that is compared
	parts  map[string]home.Piece
}

// Chart sums up a fact over a span and the one before it. With an error it still returns what it could read.
func (s *Store) Chart(a Ask, now time.Time) (home.Chart, error) {
	now = now.In(s.zone)
	c := home.Chart{
		Span: a.Span, Now: now, Began: s.Began(),
		From: begin(a.Span, a.At, a.Monday, s.zone, 0), To: begin(a.Span, a.At, a.Monday, s.zone, 1),
	}
	before := begin(a.Span, a.At, a.Monday, s.zone, -1)
	of := a.Of
	if a.Fact == string(home.Power) && a.Span != home.SpanDay {
		of.Fact = string(home.EnergyUsed)
	}
	kind := home.KindOf(of.Fact)
	same := c.From // until where the span before is compared
	if now.Before(c.To) && a.Span != home.SpanDay {
		same = sameDay(before, now, a.Span, s.zone)
	}

	var here, past side
	var errs [3]error
	bars := kind == home.KindCounter || kind == home.KindSwitch
	months := bars && a.Span == home.SpanYear
	if a.Span != home.SpanDay && bars || a.Span == home.SpanMonth || a.Span == home.SpanYear {
		here, c.Bounds, errs[0] = s.byDays(of, c.From, c.To, c.To, now, months)
		past, _, errs[1] = s.byDays(of, before, c.From, same, now, months)
	} else {
		length := time.Hour
		if a.Span == home.SpanDay && kind != home.KindCounter {
			length = 5 * time.Minute
		}
		c.Bounds = steps(c.From, c.To, s.zone, length)
		here, errs[0] = s.byPoints(of, c.Bounds, c.To, now)
		past, errs[1] = s.byPoints(of, steps(before, c.From, s.zone, length), same, now)
	}
	c.Pieces, c.Before, c.Whole, c.Same = here.pieces, past.pieces, here.whole, past.whole
	if len(a.Things) == 0 {
		c.Parts = here.parts
	}
	if a.Span == home.SpanDay {
		switch {
		case kind == home.KindSwitch:
			c.Lit, errs[2] = s.lit(a.Things, c.From, now)
			var err error
			c.LitBefore, err = s.lit(a.Things, before, now)
			errs[2] = errors.Join(errs[2], err)
		case a.Fact == string(home.Power):
			of.Fact = string(home.EnergyUsed)
			today, _, err := s.byDays(of, c.From, c.To, c.To, now, false)
			yesterday, _, err2 := s.byDays(of, before, c.From, c.From, now, false)
			c.Used, c.UsedBefore, errs[2] = today.whole, yesterday.whole, errors.Join(err, err2)
			if len(a.Things) == 0 {
				c.Parts = today.parts
			}
		}
	}
	return c, errors.Join(errs[:]...)
}

// sameDay is the end of the day in the span before that has the place of today in this one.
func sameDay(before, now time.Time, span home.Span, zone *time.Location) time.Time {
	y, m, d := before.Date()
	switch span {
	case home.SpanWeek:
		d += (int(now.Weekday()) - int(before.Weekday()) + 7) % 7
	case home.SpanMonth:
		d = min(now.Day(), time.Date(y, m+1, 0, 12, 0, 0, 0, zone).Day())
	case home.SpanYear:
		m, d = now.Month(), now.Day()
	case home.SpanDay:
	}
	return home.Midnight(time.Date(y, m, d, 12, 0, 0, 0, zone), zone, 1)
}

// byDays makes one piece a day, or a month, out of the sums of the days.
func (s *Store) byDays(of Of, from, to, until, now time.Time, months bool) (out side, bounds []time.Time, err error) {
	days := midnights(from, to, s.zone)
	all, missing, err := s.tracks(of, unix(days), now.Unix(), true)
	firsts := make([]int, 0, len(days)+1)
	for i, d := range days {
		if !months || d.Day() == 1 {
			firsts, bounds = append(firsts, i), append(bounds, d)
		}
	}
	firsts, bounds = append(firsts, len(days)), append(bounds, to)
	compared := len(midnights(from, until, s.zone))
	out = side{pieces: make([]home.Piece, len(firsts)-1), parts: map[string]home.Piece{}}
	for id, t := range all {
		for i := range out.pieces {
			out.pieces[i] = beside(out.pieces[i], t.whole(firsts[i], firsts[i+1], missing))
		}
		out.parts[id] = t.whole(0, compared, missing)
		out.whole = beside(out.whole, out.parts[id])
	}
	return out, bounds, err
}

// byPoints makes the given pieces out of every single change.
func (s *Store) byPoints(of Of, bounds []time.Time, until, now time.Time) (out side, err error) {
	kind, at := home.KindOf(of.Fact), unix(bounds)
	days := midnights(home.Midnight(bounds[0], s.zone, 0), bounds[len(bounds)-1], s.zone)
	all, _, err := s.tracks(of, unix(days), now.Unix(), false)
	out = side{pieces: make([]home.Piece, len(bounds)-1), parts: map[string]home.Piece{}}
	compared, _ := slices.BinarySearch(at, until.Unix())
	compared = min(compared, len(out.pieces))
	for id, t := range all {
		for i, p := range sum(t.points, kind, at, t.since, now.Unix()) {
			out.pieces[i] = beside(out.pieces[i], p)
		}
		if compared > 0 {
			out.parts[id] = sum(t.points, kind, []int64{at[0], at[compared]}, t.since, now.Unix())[0]
		}
		out.whole = beside(out.whole, out.parts[id])
	}
	if len(all) > 1 { // the peak of a total is not where each part has its own
		low, high := math.Inf(1), math.Inf(-1)
		for _, p := range out.pieces[:compared] {
			if p.Known > 0 {
				low, high = min(low, p.Low), max(high, p.High)
			}
		}
		if high >= low {
			out.whole.Low, out.whole.High = low, high
		}
	}
	return out, err
}

// Pieces sums up a fact between each two bounds, up to now.
func (s *Store) Pieces(of Of, bounds []time.Time, now time.Time) ([]home.Piece, error) {
	out, err := s.byPoints(of, bounds, now, now)
	return out.pieces, err
}

// Sums is what every thing that has a fact comes to since a midnight.
func (s *Store) Sums(of Of, from, now time.Time) (map[string]home.Piece, error) {
	out, _, err := s.byDays(of, from, home.Midnight(now, s.zone, 1), now, now, false)
	return out.parts, err
}

// lit is what a switch or a lamp did on a day.
func (s *Store) lit(things []string, day, now time.Time) (all []home.Lit, err error) {
	next := home.Midnight(day, s.zone, 1)
	end := min(next.Unix(), now.Unix())
	points := map[string][]point{}
	var changes []int64
	for _, fact := range []string{home.FactOn, home.FactLevel, home.FactColor} {
		found, _, err := s.tracks(Of{Things: things, Fact: fact}, []int64{day.Unix()}, now.Unix(), false)
		if err != nil {
			return nil, err
		}
		for _, t := range found {
			points[fact] = t.points
			for _, p := range t.points {
				changes = append(changes, p.at)
			}
		}
	}
	slices.Sort(changes)
	changes = append(slices.Compact(changes), end)
	present := func(fact string, at int64) (p point) {
		n, _ := slices.BinarySearchFunc(points[fact], at+1, func(p point, at int64) int { return int(p.at - at) })
		if n > 0 {
			p = points[fact][n-1]
		}
		return p
	}
	for i, at := range changes[:len(changes)-1] {
		on := present(home.FactOn, at)
		to := min(changes[i+1], end)
		if !on.known || at >= to {
			continue
		}
		l := home.Lit{From: time.Unix(at, 0).In(s.zone), To: time.Unix(to, 0).In(s.zone), On: on.value > 0}
		if l.On {
			l.Level = present(home.FactLevel, at).value
			if word := present(home.FactColor, at); word.known {
				if c, err := home.ParseColor(word.word); err == nil {
					l.Color = &c
				}
			}
		}
		if n := len(all) - 1; n >= 0 && all[n].To.Equal(l.From) && alike(all[n], l) {
			all[n].To = l.To
			continue
		}
		all = append(all, l)
	}
	return all, nil
}

func alike(a, b home.Lit) bool {
	same := a.Color == nil && b.Color == nil || a.Color != nil && b.Color != nil && *a.Color == *b.Color
	return same && a.On == b.On && a.Level == b.Level
}
