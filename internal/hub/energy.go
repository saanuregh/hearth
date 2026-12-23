package hub

import (
	"log/slog"
	"math"
	"time"

	"github.com/saanuregh/hearth/internal/history"
	"github.com/saanuregh/hearth/internal/home"
)

const longestGap = 2 * time.Minute // between two readings that still count as one span

// energy counts what the plugs use. The history keeps the counts; today and this month are read from it once a day.
// Published parts are never changed, only replaced.
type energy struct {
	past   *history.Store
	former map[string]string // the id that a plug with another one before has now
	zone   *time.Location
	log    *slog.Logger

	used   home.Energy
	day    time.Time // midnight at the start of today
	meters map[string]*meter
}

// meter is a power, when it was measured, and the energy since the start. A power holds until the next one.
type meter struct {
	at    time.Time // when it was measured, or when the hub began to wait for it
	watts float64
	heard bool
	total float64
}

// Energy is counted by the wall clock. A time with a monotonic reading would hide a step of it, and a suspend.
func wall(now time.Time) time.Time { return now.Round(0) }

func newEnergy(past *history.Store, former map[string]string, zone *time.Location, meters []string, log *slog.Logger, now time.Time) *energy {
	e := &energy{past: past, former: former, zone: zone, log: log, meters: map[string]*meter{}}
	for _, id := range meters {
		e.meters[id] = &meter{at: wall(now)}
	}
	e.roll(now)
	return e
}

// roll reads today and this month from the history when a day began, or when the clock was set to another one.
func (e *energy) roll(now time.Time) {
	day := home.Midnight(now, e.zone, 0)
	before := e.day
	if e.day = day; day.Equal(before) {
		return
	}
	if !before.IsZero() && day.Equal(home.Midnight(before, e.zone, 1)) {
		// An ordinary midnight reads no file, because the whole day before would hold up everything else.
		e.used.Today = nothing(e.used.Today)
		if day.Day() == 1 {
			e.used.Month = nothing(e.used.Month)
		}
		return
	}
	e.past.Tick(now) // it also begins the day, with the counts it goes on from
	y, m, _ := day.Date()
	month := home.Midnight(time.Date(y, m, 1, 12, 0, 0, 0, e.zone), e.zone, 0)
	sums := func(from time.Time) (u home.Usage) {
		all, err := e.past.Sums(history.Of{Fact: string(home.EnergyUsed), Now: e.former}, from, now)
		if err != nil {
			e.log.Error("a part of the energy cannot be read", "reason", err)
			u.Gap = true
		}
		for id, p := range all {
			u = u.With(id, p.Gain)
			u.Gap = u.Gap || p.Gap
		}
		return u
	}
	e.used = home.Energy{Today: sums(day), Month: sums(month), Since: e.past.Began()}
}

// nothing is what the same plugs used when a day or a month begins.
func nothing(u home.Usage) (none home.Usage) {
	for id := range u.Plugs {
		none = none.With(id, 0)
	}
	return none
}

// reading adds what a plug used since its last reading, and gives its count. A span over midnight belongs to the new day,
// as in the history.
func (e *energy) reading(id string, watts float64, now time.Time) (total float64) {
	e.roll(now)
	now = wall(now)
	m := e.meters[id]
	if math.IsNaN(watts) || math.IsInf(watts, 0) {
		return m.total
	}
	used, passed := 0.0, now.Sub(m.at)
	switch {
	case !m.heard:
	case passed > longestGap || passed < -longestGap:
		e.missed()
	case passed > 0:
		used = m.watts * passed.Hours() / 1000
	}
	m.total += used
	m.at, m.watts, m.heard = now, watts, true
	e.used.Today, e.used.Month = e.used.Today.With(id, used), e.used.Month.With(id, used)
	return m.total
}

func (e *energy) missed() { e.used.Today.Gap, e.used.Month.Gap = true, true }

// everyMinute starts a new day, and marks what is being missed right now.
func (e *energy) everyMinute(now time.Time) {
	e.roll(now)
	now = wall(now)
	for _, m := range e.meters {
		if now.Sub(m.at) > longestGap {
			e.missed()
		}
	}
}
