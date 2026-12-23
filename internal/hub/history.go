package hub

import (
	"slices"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

const longestHistory = 24 * 60 // points, one a minute

// graphs remembers the last day of the readings on a small graph. What was published stays as it is: points are only added
// behind the end of a line, and lines are cut only at their start, or when the clock goes back.
type graphs struct {
	home.History
	points int
}

func newGraphs(count int, now time.Time) graphs {
	return graphs{History: home.History{Until: now, Since: now, Lines: make([][]*float64, count)}}
}

func (h *graphs) add(at time.Time, values []*float64) {
	missed := 0
	if h.points > 0 {
		missed = min(longestHistory, int(at.Sub(h.Until)/time.Minute)-1)
	}
	points := min(longestHistory, h.points+missed+1)
	lines := make([][]*float64, len(values))
	for i, v := range values {
		line := append(append(h.Lines[i], make([]*float64, missed)...), v)
		lines[i] = line[len(line)-points:]
	}
	h.show(at, points, lines)
}

// goBack forgets the points that a clock which was ahead put after now.
func (h *graphs) goBack(now time.Time) {
	points := h.points - int(h.Until.Truncate(time.Minute).Sub(now.Truncate(time.Minute))/time.Minute)
	if points <= 0 {
		*h = newGraphs(len(h.Lines), now)
		return
	}
	lines := make([][]*float64, len(h.Lines))
	for i, line := range h.Lines {
		lines[i] = slices.Clip(line[:points]) // the next point must not land in a line that was published
	}
	h.show(now.Truncate(time.Minute), points, lines)
}

func (h *graphs) show(until time.Time, points int, lines [][]*float64) {
	h.History = home.History{Until: until, Since: until.Add(-time.Duration(points-1) * time.Minute), Lines: lines}
	h.points = points
}

// everyMinute does what belongs to the clock: a point of the graphs, a new day, and telling the history every value.
func (h *Hub) everyMinute(now time.Time) {
	minute := now.Truncate(time.Minute)
	if minute.Equal(h.minute) {
		return
	}
	h.minute, h.changed = minute, true
	if minute.After(h.history.Until) {
		values := make([]*float64, len(h.config.Graphs))
		for i, s := range h.config.Graphs {
			values[i] = h.value(s)
		}
		h.history.add(minute, values)
	} else {
		h.history.goBack(now)
	}
	h.energy.everyMinute(now)
	h.unsaved = h.past.Failing()
	for _, t := range h.things {
		h.record(t, now)
	}
}

// value is what a graph shows now; nil when it is not known.
func (h *Hub) value(s home.Source) *float64 {
	if s.Thing != "" {
		return h.byID[s.Thing].measures(s.Quantity)
	}
	sum, meters := 0.0, h.meters()
	for _, id := range meters {
		v := h.byID[id].measures(s.Quantity)
		if v == nil {
			return nil
		}
		sum += *v
	}
	if len(meters) == 0 {
		return nil
	}
	return &sum
}

func (t *thing) measures(q home.Quantity) *float64 {
	v, ok := t.State.Readings[q]
	if !ok || t.Condition == home.Silent {
		return nil
	}
	return &v
}

// meters are the plugs that measure power.
func (h *Hub) meters() (ids []string) {
	for _, t := range h.things {
		if t.Caps.Metered() {
			ids = append(ids, t.ID)
		}
	}
	return ids
}

// counted are the meters whose energy is counted. That of a thing that the history leaves out would be lost each night.
func (h *Hub) counted() []string {
	return slices.DeleteFunc(h.meters(), func(id string) bool { return h.byID[id].Private })
}
