package history

import (
	"math"
	"slices"
	"strings"

	"github.com/saanuregh/hearth/internal/home"
)

const (
	longestGap = 120 // seconds that may be missing before a sum says so
	noise      = 0.9 // a counter that falls less than to this part of itself did not start again
)

func factOf(name string) string {
	_, fact, _ := strings.Cut(name, ".")
	return fact
}

func isNumber(name string) bool { return home.KindOf(factOf(name)) != home.KindWord }

// rise is what a counter gained between two of its values, and from where to go on.
func rise(from, to float64) (gain, last float64) {
	switch {
	case to >= from:
		return to - from, to
	case to > noise*from:
		return 0, from
	}
	return to, to // it began again at zero
}

// sum makes one piece between each two bounds. Nothing before since or after until is missing: there was no Hearth yet, or
// it is still to come.
func sum(points []point, kind home.FactKind, bounds []int64, since, until int64) []home.Piece {
	pieces := make([]home.Piece, len(bounds)-1)
	holes := make([]int64, len(pieces))
	i := 0
	stretch := func(p point, from, to int64) {
		from, to = max(from, since, bounds[0]), min(to, until, bounds[len(bounds)-1])
		for i > 0 && bounds[i] > from {
			i--
		}
		for ; from < to; i++ {
			end := min(to, bounds[i+1])
			if end <= from {
				continue
			}
			add(&pieces[i], &holes[i], p, kind, float64(end-from))
			from = end
			if from < bounds[i+1] {
				break
			}
		}
	}
	first := until
	if len(points) > 0 {
		first = points[0].at
	}
	stretch(point{}, bounds[0], first)
	on := false // the switch, at the end of the last stretch
	for j, p := range points {
		end := until
		if j+1 < len(points) {
			end = points[j+1].at
		}
		if end <= p.at {
			// The last word of a counter before a stop has no time of its own, but it counts.
			if kind == home.KindCounter && p.known && p.at >= bounds[0] && p.at <= until && p.at < bounds[len(bounds)-1] {
				if k := pieceAt(bounds, p.at); pieces[k].Known > 0 {
					add(&pieces[k], &holes[k], p, kind, 0)
				}
			}
			continue
		}
		if kind == home.KindSwitch {
			if p.known && p.value > 0 && !on && j > 0 && p.at >= bounds[0] && p.at < min(until, bounds[len(bounds)-1]) && knownBefore(points, j) {
				k := pieceAt(bounds, p.at)
				pieces[k].Times++
			}
			on = p.known && p.value > 0
		}
		stretch(p, p.at, end)
	}
	for i := range pieces {
		if pieces[i].Known > 0 {
			pieces[i].Mean /= pieces[i].Known
		} else if holes[i] > 0 {
			pieces[i].Gap = true
		}
	}
	return pieces
}

// knownBefore reports whether a switch was seen off before a point, and not only for the first time.
func knownBefore(points []point, j int) bool {
	for j--; j >= 0; j-- {
		if p := points[j]; p.at < points[j+1].at {
			return p.known
		}
	}
	return false
}

// pieceAt finds the piece of a moment that is within the bounds.
func pieceAt(bounds []int64, at int64) int {
	n, _ := slices.BinarySearch(bounds, at+1)
	return n - 1
}

// add puts a stretch of one value into a piece. Until the end its mean is a sum.
func add(p *home.Piece, hole *int64, v point, kind home.FactKind, seconds float64) {
	if !v.known {
		if *hole += int64(seconds); *hole > longestGap {
			p.Gap = true
		}
		return
	}
	*hole = 0
	if p.Known == 0 {
		p.Low, p.High, p.First, p.Last = v.value, v.value, v.value, v.value
	} else if kind == home.KindCounter {
		if v.cut {
			p.Last = v.value
		}
		gain, last := rise(p.Last, v.value)
		p.Gain, p.Last = p.Gain+gain, last
	} else {
		p.Last = v.value
	}
	p.Known += seconds
	p.Low, p.High = min(p.Low, v.value), max(p.High, v.value)
	p.Mean += v.value * seconds
	if kind == home.KindSwitch && v.value > 0 {
		p.On += seconds
	}
}

// join sums up two pieces, of which b is the later one. apart says that they are of different things, or not of a counter.
func join(a, b home.Piece, apart bool) home.Piece {
	if a.Known == 0 || b.Known == 0 {
		return known(a, b)
	}
	out := home.Piece{
		Known: a.Known + b.Known, Low: min(a.Low, b.Low), High: max(a.High, b.High), First: a.First, Last: b.Last,
		Mean: (a.Mean*a.Known + b.Mean*b.Known) / (a.Known + b.Known),
		Gain: a.Gain + b.Gain, On: a.On + b.On, Times: a.Times + b.Times, Gap: a.Gap || b.Gap,
	}
	if !apart {
		between, _ := rise(a.Last, b.First)
		out.Gain += between
	}
	return out
}

// beside adds up two things at the same time, as the total of all plugs does.
func beside(a, b home.Piece) home.Piece {
	if a.Known == 0 || b.Known == 0 {
		return known(a, b)
	}
	mean := a.Mean + b.Mean
	return home.Piece{Known: max(a.Known, b.Known), Low: mean, Mean: mean, High: mean, Gain: a.Gain + b.Gain, Gap: a.Gap || b.Gap}
}

// known is the one of two pieces that says something, with the gaps of both.
func known(a, b home.Piece) home.Piece {
	out := a
	if b.Known > 0 {
		out = b
	}
	out.Gap = a.Gap || b.Gap
	return out
}

// tidy rounds what a packed day keeps, so that its contents stay short.
func tidy(p home.Piece) home.Piece {
	for _, v := range []*float64{&p.Low, &p.Mean, &p.High, &p.First, &p.Last, &p.Gain} {
		*v = math.Round(*v*1e6) / 1e6
	}
	return p
}
