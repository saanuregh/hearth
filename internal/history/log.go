package history

import (
	"bytes"
	"maps"
	"math"
	"slices"
	"time"
)

// dayLog is the text of one day as it was written, taken apart.
type dayLog struct {
	text  []byte
	runs  []run
	lines map[string][]entry
	seen  map[string]bool // every name; true is wanted
}

// run is what one start wrote, until the next.
type run struct {
	from  int64
	last  int64 // the newest line
	limit int64 // a later start cancelled what is after it
}

// end is the last moment at which this run knew anything.
func (r run) end() int64 { return min(r.last, r.limit) }

// entry is where a line stands in the text.
type entry struct {
	at               int64
	from, value, end uint32
	run              int32
	cancelled        bool
}

// readLog takes a text apart and keeps the facts that are wanted. A last line without an end was cut by a crash and is
// left out, as is every line that is none.
func readLog(text []byte, want func(name string) bool) *dayLog {
	l := &dayLog{text: text, lines: map[string][]entry{}, seen: map[string]bool{}}
	var r reader
	for from := 0; ; {
		length := bytes.IndexByte(text[from:], '\n')
		if length < 0 {
			break
		}
		body, dropped := bytes.CutPrefix(text[from:from+length], []byte(cancelled))
		end := from + length
		from = end + 1
		when, name, value, ok := r.split(body)
		if !ok {
			continue
		}
		mine := string(name) == own
		if len(l.runs) == 0 || mine && string(value) == started {
			l.runs = append(l.runs, run{from: when, last: when, limit: math.MaxInt64})
		}
		now := &l.runs[len(l.runs)-1]
		if !dropped {
			now.last = max(now.last, when)
		}
		if mine {
			continue
		}
		wants, seen := l.seen[string(name)]
		if !seen {
			wants = want(string(name))
			l.seen[string(name)] = wants
		}
		if wants {
			l.lines[string(name)] = append(l.lines[string(name)], entry{
				at: when, from: uint32(end - len(body)), value: uint32(end - len(value)), end: uint32(end), run: int32(len(l.runs) - 1), cancelled: dropped,
			})
		}
	}
	limit := int64(math.MaxInt64)
	for i, r := range slices.Backward(l.runs) {
		l.runs[i].limit = limit
		limit = min(limit, r.from)
	}
	return l
}

// sorted are the names of the facts.
func (l *dayLog) sorted() []string { return slices.Sorted(maps.Keys(l.lines)) }

func (l *dayLog) dropped(e entry) bool { return e.cancelled || e.at > l.runs[e.run].limit }

// begin is the first moment that the log knows; zero for none.
func (l *dayLog) begin() (first int64) {
	for i, r := range l.runs {
		if i == 0 || r.from < first {
			first = r.from
		}
	}
	return first
}

// end is the last moment that the log knows; zero for none.
func (l *dayLog) end() (last int64) {
	for _, r := range l.runs {
		last = max(last, r.end())
	}
	return last
}

// each goes through a fact in the order of time. Without a line it is not known from that moment on. A cancelled line
// comes at its place in the text.
func (l *dayLog) each(name string, do func(at int64, e *entry)) {
	known, in := false, int32(0)
	leave := func() {
		if known {
			do(l.runs[in].end(), nil)
			known = false
		}
	}
	for _, e := range l.lines[name] {
		if l.dropped(e) {
			do(e.at, &e)
			continue
		}
		if e.run != in {
			leave()
			in = e.run
		}
		known = string(l.text[e.value:e.end]) != unknown
		do(e.at, &e)
	}
	leave()
}

func (l *dayLog) points(name string) (all []point) {
	number := isNumber(name)
	l.each(name, func(at int64, e *entry) {
		switch {
		case e == nil:
			all = append(all, point{at: at})
		case !l.dropped(*e):
			all = append(all, pointOf(at, l.text[e.value:e.end], number))
		}
	})
	return all
}

// packed writes a fact so that its lines need no others: the time without knowledge is said, and what was cancelled is
// marked.
func (l *dayLog) packed(name string, zone *time.Location) (text []byte) {
	l.each(name, func(at int64, e *entry) {
		if e == nil {
			text = line{at, name, unknown}.appendTo(text, zone)
			return
		}
		if l.dropped(*e) {
			text = append(text, cancelled...)
		}
		text = append(append(text, l.text[e.from:e.end]...), '\n')
	})
	return text
}
