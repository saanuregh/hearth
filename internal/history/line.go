package history

import (
	"bytes"
	"math"
	"strconv"
	"time"
)

// A line of a log is a moment, the name of a fact, and its value, none of which has a space, so that any tool can read it:
//
//	2026-12-23T18:03:31+01:00 purifier.pm25 6
//
// The name "*" is Hearth's own: "alive" says that every value still holds, and "start" that nothing is known any more and
// that lines with a later time, written before it, came from a wrong clock.
type line struct {
	at          int64 // seconds of the wall clock
	name, value string
}

const (
	own     = "*"
	alive   = "alive"
	started = "start"
	unknown = "-"

	stamp     = "2006-01-02T15:04:05-07:00"
	cancelled = "# " // before a line that a start cancelled, in a packed day
)

func (l line) appendTo(b []byte, zone *time.Location) []byte {
	b = time.Unix(l.at, 0).In(zone).AppendFormat(b, stamp)
	b = append(append(b, ' '), l.name...)
	return append(append(append(b, ' '), l.value...), '\n')
}

// reader takes lines apart. It remembers the last day, because reading a date is slow and most lines share it.
type reader struct {
	date, offset [11]byte
	midnight     int64
}

// split reads a line without its end. The parts belong to the text.
func (r *reader) split(text []byte) (at int64, name, value []byte, ok bool) {
	if len(text) < len(stamp)+4 || text[len(stamp)] != ' ' {
		return 0, nil, nil, false
	}
	name, value, ok = bytes.Cut(text[len(stamp)+1:], []byte{' '})
	if !ok || len(name) == 0 || len(value) == 0 {
		return 0, nil, nil, false
	}
	if !bytes.Equal(text[:11], r.date[:]) || !bytes.Equal(text[19:25], r.offset[:6]) {
		day, err := time.Parse(stamp, string(text[:11])+"00:00:00"+string(text[19:25]))
		if err != nil {
			return 0, nil, nil, false
		}
		copy(r.date[:], text[:11])
		copy(r.offset[:], text[19:25])
		r.midnight = day.Unix()
	}
	two := func(i int) int64 {
		tens, ones := text[i]-'0', text[i+1]-'0'
		if tens > 9 || ones > 9 {
			ok = false
		}
		return int64(tens)*10 + int64(ones)
	}
	at = r.midnight + two(11)*3600 + two(14)*60 + two(17)
	return at, name, value, ok && text[13] == ':' && text[16] == ':'
}

// point is a value from its moment until the next point.
type point struct {
	at    int64
	known bool
	cut   bool // of another thing than the one before, so that no counter grows from one to the other
	value float64
	word  string // of a fact that is no number
}

func pointOf(at int64, value []byte, number bool) point {
	if string(value) == unknown {
		return point{at: at}
	}
	if !number {
		return point{at: at, known: true, word: string(value)}
	}
	v, err := strconv.ParseFloat(string(value), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return point{at: at}
	}
	return point{at: at, known: true, value: v}
}
