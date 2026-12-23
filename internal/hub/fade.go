package hub

import (
	"errors"
	"slices"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

const (
	longestStep = 10 * time.Second // between two steps of a fade, and between two tries to switch off
	longestAway = 5 * time.Minute  // of its lamps, after the end of a fade
)

// fade takes the lamps of a row to 1% and then switches them off.
type fade struct {
	home.Fade
	lamps []fading
	start time.Time
	every time.Duration
	next  time.Time
}

type fading struct {
	*thing
	from   int // 0 for a lamp that cannot be dimmed
	before int // the level to return to; differs from from when one fade replaced another
}

func (f *fade) has(lamps []*thing) bool {
	return slices.ContainsFunc(f.lamps, func(l fading) bool { return slices.Contains(lamps, l.thing) })
}

// fadeOut starts the fade of a row, or stops it with 0 minutes.
func (h *Hub) fadeOut(row string, members []*thing, minutes int, now time.Time) error {
	if minutes == 0 {
		// Also when nothing answers, or the row would go off as soon as it comes back.
		if h.fades[row] != nil {
			h.stopFade(row, nil)
		}
		return nil
	}
	total := time.Duration(minutes) * time.Minute
	f := &fade{Fade: home.Fade{Minutes: minutes, Ends: now.Add(total)}, start: now}
	brightest, answers, unknown := 1, false, false
	var lit []*thing
	for _, t := range members {
		if t.Condition == home.Silent {
			continue
		}
		answers, unknown = true, unknown || !t.Known
		if !t.On() {
			continue
		}
		l := fading{thing: t}
		if t.Caps.Dim {
			l.from = t.level()
			l.before = l.from
			brightest = max(brightest, l.from)
		}
		for _, old := range h.fades {
			for _, o := range old.lamps {
				if o.thing == t {
					l.before = o.before
				}
			}
		}
		f.lamps, lit = append(f.lamps, l), append(lit, t)
	}
	switch {
	case !answers || len(lit) == 0 && unknown:
		return ErrSilent
	case len(lit) == 0:
		return invalid(errors.New("it is off"))
	}
	f.every = min(longestStep, total/time.Duration(brightest))
	f.next = now.Add(f.every)
	h.touched(lit, row)
	h.fades[row] = f
	return nil
}

// stopFade leaves the lamps where they are. Those a user switches off meanwhile return to the level from before.
func (h *Hub) stopFade(row string, asked []*thing) {
	for _, l := range h.fades[row].lamps {
		l.queue = slices.DeleteFunc(l.queue, func(c *command) bool { return c.step })
		if !slices.Contains(asked, l.thing) {
			continue
		}
		if on := l.Shown().On; on != nil && !*on {
			l.thing.before = l.before
		}
	}
	delete(h.fades, row)
}

// abandoned reports whether every lamp still to switch off is away for good. One that comes back much later was switched
// on by somebody who wants light.
func (f *fade) abandoned(now time.Time) bool {
	return !slices.ContainsFunc(f.lamps, func(l fading) bool {
		away := l.Since
		if away.Before(f.Ends) {
			away = f.Ends
		}
		return l.On() && (l.Condition != home.Silent || now.Before(away.Add(longestAway)))
	})
}

func (h *Hub) stepFades(now time.Time) {
	for row, f := range h.fades {
		// Also a wall switch or another app ends a fade, when it leaves nothing lit.
		if !slices.ContainsFunc(f.lamps, func(l fading) bool { return l.On() }) {
			for _, l := range f.lamps {
				l.thing.before = l.before
			}
			delete(h.fades, row)
			h.changed = true
			continue
		}
		if f.abandoned(now) {
			h.stopFade(row, nil)
			h.changed = true
			continue
		}
		if now.Before(f.next) {
			continue
		}
		over := !now.Before(f.Ends)
		for _, l := range f.lamps {
			// A lamp that went off by itself stays off. One that is away gets the next step after it is back.
			if !l.On() || l.Condition != home.Ready {
				continue
			}
			if over {
				l.thing.before = l.before
				l.enqueue(&command{change: home.Change{Settings: home.Settings{On: new(false)}}, step: true, asked: now})
				continue
			}
			if l.from == 0 {
				continue
			}
			left := float64(f.Ends.Sub(now)) / float64(f.Ends.Sub(f.start))
			// The state tells whether an earlier step came through, and a fade never brightens.
			if level := portion(l.from, left); l.State.Level == nil || *l.State.Level > level {
				set := home.Settings{Level: &level}
				l.enqueue(&command{change: home.Change{Settings: set.Implied()}, step: true, asked: now})
			}
		}
		if over {
			f.next = now.Add(longestStep)
			continue
		}
		// Steps stand on a grid, so that late ones do not add up.
		f.next = f.start.Add((now.Sub(f.start)/f.every + 1) * f.every)
		if f.next.After(f.Ends) {
			f.next = f.Ends
		}
	}
}
