package history

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

// open finds what there is of a day: the packed file, and the text of what is not in it yet, which begins with a start.
func (s *Store) open(day string) (packed *packedDay, rest []byte, err error) {
	s.mu.Lock()
	var waiting []byte
	for _, l := range s.waiting {
		if s.dayOf(l) == day {
			waiting = l.appendTo(waiting, s.zone)
		}
	}
	if !s.now.IsZero() && s.day(s.last) == day {
		waiting = line{s.last, own, alive}.appendTo(waiting, s.zone)
	}
	length, known := s.lengths[day]
	s.mu.Unlock()
	if s.folder == "" {
		return nil, waiting, nil
	}
	// The log comes first, because packing removes it only when the packed day is there.
	text, err := os.ReadFile(s.path(day, ".log"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, err
	}
	if known {
		text = text[:min(length, int64(len(text)))]
	}
	if packed, err = openPacked(s.path(day, ".gz")); err != nil {
		return nil, nil, err
	}
	if packed != nil && len(text) > 0 && slices.Contains(packed.Logs, markOf(text)) {
		text = nil
	}
	return packed, append(text[:bytes.LastIndexByte(text, '\n')+1:len(text)], waiting...), nil
}

// read is a day as one log, for the facts that are wanted. A day without a file is empty.
func (s *Store) read(day string, want func(string) bool) (*dayLog, error) {
	packed, rest, err := s.open(day)
	if err != nil {
		return nil, err
	}
	defer packed.close()
	text, err := packed.with(rest, want, s.zone)
	if err != nil {
		return nil, err
	}
	return readLog(text, want), nil
}

// dayPart is what one day says about a fact: its points, or only their sum.
type dayPart struct {
	points []point
	sum    home.Piece
}

// parts gives the facts of a day by name. there is false for a day without a file.
func (s *Store) parts(day string, want func(string) bool, now int64, sums bool) (_ map[string]dayPart, there bool, err error) {
	packed, rest, err := s.open(day)
	if err != nil {
		return nil, true, err
	}
	defer packed.close()
	out := map[string]dayPart{}
	if packed != nil && len(rest) == 0 {
		var r reader
		for name, c := range packed.Facts {
			if !want(name) {
				continue
			}
			p := dayPart{sum: c.Day}
			if !sums {
				text, err := packed.lines(name)
				if err != nil {
					return nil, true, err
				}
				number := isNumber(name)
				for l := range bytes.Lines(text) {
					if at, _, value, ok := r.split(bytes.TrimSuffix(l, []byte{'\n'})); ok {
						p.points = append(p.points, pointOf(at, value, number))
					}
				}
			}
			out[name] = p
		}
		return out, true, nil
	}
	text, err := packed.with(rest, want, s.zone)
	if err != nil {
		return nil, true, err
	}
	l := readLog(text, want)
	midnight := s.start(day)
	bounds := []int64{midnight, s.nextMidnight(midnight)}
	for name := range l.lines {
		p := dayPart{points: l.points(name)}
		if sums {
			p.sum = sum(p.points, home.KindOf(factOf(name)), bounds, s.sinceOf(day, name, p.points), now)[0]
		}
		out[name] = p
	}
	return out, len(text) > 0, nil
}

// sinceOf is when the points of a day should begin: never before the history did, and for a fact that is new on this day,
// such as of a new plug, not before its first point.
func (s *Store) sinceOf(day, name string, points []point) int64 {
	if len(points) > 0 && !s.namesBefore(day)[name] {
		return points[0].at
	}
	return s.Began().Unix()
}

func (s *Store) namesBefore(day string) map[string]bool {
	s.mu.Lock()
	if s.earlier.day == day {
		defer s.mu.Unlock()
		return s.earlier.names
	}
	s.mu.Unlock()
	names := map[string]bool{}
	if days, err := s.days(); err == nil {
		if n, _ := slices.BinarySearch(days, day); n > 0 {
			packed, rest, err := s.open(days[n-1])
			if err == nil {
				if packed != nil {
					for name := range packed.Facts {
						names[name] = true
					}
				}
				for name := range readLog(rest, func(string) bool { return false }).seen {
					names[name] = true
				}
				packed.close()
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.earlier.day, s.earlier.names = day, names
	return names
}

// Of names a fact: of a thing, which may have had other ids before, or of all things together.
type Of struct {
	Things []string // the id it has now comes first; none is every thing that ever had the fact
	Fact   string
	Now    map[string]string // of all things: the id that one with a former id has now
}

func (o Of) wants(name string) bool {
	id, fact, _ := strings.Cut(name, ".")
	return fact == o.Fact && (len(o.Things) == 0 || slices.Contains(o.Things, id))
}

// owner is the id that the thing of a name has now.
func (o Of) owner(name string) string {
	id, _, _ := strings.Cut(name, ".")
	if len(o.Things) > 0 {
		return o.Things[0]
	}
	if now, former := o.Now[id]; former {
		return now
	}
	return id
}

// track is one thing over the days of a span. Without points only the sums of its days are known.
type track struct {
	points []point
	days   []home.Piece
	names  []string // which name each day is of; "" is none
	since  int64    // before it nothing is missing; only with points
}

// tracks reads the days that begin at the given moments. A thing with several names becomes one track, by the id it has
// now. missing are the days that Hearth did not see at all.
func (s *Store) tracks(of Of, days []int64, now int64, sums bool) (all map[string]*track, missing []bool, err error) {
	all, missing = map[string]*track{}, make([]bool, len(days))
	began := s.Began()
	var failed []error
	for i, at := range days {
		day := s.day(at)
		if at > now || began.IsZero() || day < s.day(began.Unix()) {
			continue
		}
		parts, there, err := s.parts(day, of.wants, now, sums)
		if err != nil {
			failed = append(failed, fmt.Errorf("the day %s: %w", day, err))
		}
		missing[i] = err != nil || !there
		names := map[string]int{}
		for name := range parts {
			names[of.owner(name)]++
		}
		for _, name := range slices.Sorted(maps.Keys(parts)) {
			p := parts[name]
			id := of.owner(name)
			if len(p.points) > 0 && names[id] > 1 { // the day on which it got its new id
				p.points[0].cut = true
			}
			t := all[id]
			if t == nil {
				t = &track{days: make([]home.Piece, len(days)), names: make([]string, len(days))}
				if !sums {
					t.since = s.sinceOf(day, name, p.points)
				}
				all[id] = t
			}
			if t.names[i] != "" {
				t.days[i] = join(t.days[i], p.sum, true)
				t.points = append(t.points, p.points...)
				slices.SortStableFunc(t.points, func(a, b point) int { return int(a.at - b.at) })
				t.names[i] += " " + name
				continue
			}
			t.days[i], t.names[i] = p.sum, name
			if len(p.points) > 0 && len(t.points) > 0 && t.last(i) != name {
				p.points[0].cut = true
			}
			t.points = append(t.points, p.points...)
		}
	}
	return all, missing, errors.Join(failed...)
}

// last is the name of the newest day before one that had any.
func (t *track) last(day int) string {
	for day--; day >= 0; day-- {
		if t.names[day] != "" {
			return t.names[day]
		}
	}
	return ""
}

// whole sums up the first days of a track. A day on which Hearth was off is missing; one before the thing came or after
// it went is not.
func (t *track) whole(from, to int, missing []bool) (out home.Piece) {
	last, gone := "", false
	for i := from; i < to; i++ {
		name := t.names[i]
		if missing[i] {
			out.Gap = true
		}
		if name == "" {
			gone = last != ""
			continue
		}
		p := t.days[i]
		p.Gap = p.Gap || gone
		gone = false
		out = join(out, p, last != "" && last != name)
		last = name
	}
	return out
}

func unix(all []time.Time) []int64 {
	out := make([]int64, len(all))
	for i, t := range all {
		out[i] = t.Unix()
	}
	return out
}
