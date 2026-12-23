package hub

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

// allOff is the id of the built-in mood that switches off every light and nothing else.
const allOff = "off"

// do finds what an id means and passes the change on to its things.
func (h *Hub) do(id string, change home.Change, confirmed bool, now time.Time) error {
	if t := h.byID[id]; t != nil {
		return h.changeThing(t, change, confirmed, now)
	}
	if g, ok := h.config.Groups[id]; ok {
		return h.changeGroup(id, g.Lamps, change, now)
	}
	i := slices.IndexFunc(h.config.Moods, func(m home.Mood) bool { return m.ID == id })
	if i < 0 && id != allOff {
		return fmt.Errorf("%w: %q", ErrUnknown, id)
	}
	if on := change.On; on == nil || !*on || change != (home.Change{Settings: home.Settings{On: on}}) {
		return invalid(errors.New("a mood can only be switched on"))
	}
	if i < 0 {
		return h.setMood(home.Mood{}, now)
	}
	return h.setMood(h.config.Moods[i], now)
}

func invalid(reason error) error { return fmt.Errorf("%w: %w", ErrInvalid, reason) }

func (h *Hub) changeThing(t *thing, change home.Change, confirmed bool, now time.Time) error {
	if err := t.Caps.Check(change); err != nil {
		return invalid(err)
	}
	cuts := change.On != nil && !*change.On
	switch {
	case t.Locked != "":
		return ErrLocked
	case change.FadeOut != nil:
		return h.fadeOut(t.ID, []*thing{t}, *change.FadeOut, now)
	case t.Condition == home.Silent:
		return ErrSilent
	case cuts && t.Confirm != "" && !confirmed:
		return ErrConfirm
	}
	change.Settings = change.Implied()
	h.ask(t, change, now)
	h.touched([]*thing{t}, "")
	return nil
}

func (h *Hub) changeGroup(id string, lamps []string, change home.Change, now time.Time) error {
	var members, here, lit []*thing
	var caps home.Caps
	for i, lamp := range lamps {
		t := h.byID[lamp]
		if i == 0 {
			caps = t.Caps
		}
		caps = caps.Or(t.Caps)
		members = append(members, t)
		if t.Condition != home.Silent {
			here = append(here, t)
			if t.On() {
				lit = append(lit, t)
			}
		}
	}
	if err := caps.Check(change); err != nil {
		return invalid(err)
	}
	if change.FadeOut != nil {
		return h.fadeOut(id, members, *change.FadeOut, now)
	}
	if len(here) == 0 {
		return ErrSilent
	}

	// A level or colour is for the lamps that are lit. On and off are for all of them.
	to := here
	if len(lit) > 0 && change.Settings != (home.Settings{On: change.On}) {
		to = lit
	}
	var shares map[string]float64
	if change.Level != nil {
		shares = h.shares(id, to)
	}
	var asked []*thing
	for _, t := range to {
		if t.Caps.Keep(change.Settings).Empty() && t.On() {
			continue // nothing of it is for this lamp
		}
		set := t.Caps.Keep(change.Implied())
		if set.Level != nil {
			set.Level = new(portion(*set.Level, shares[t.ID]))
		}
		h.ask(t, home.Change{Settings: set}, now)
		asked = append(asked, t)
	}
	h.touched(asked, id)
	return nil
}

// shares is the balance between the lamps of a group: the brightest has 1. It is remembered, because at 1% the levels
// no longer tell it.
func (h *Hub) shares(group string, lamps []*thing) map[string]float64 {
	kept := h.balances[group]
	if slices.ContainsFunc(lamps, func(t *thing) bool { _, ok := kept[t.ID]; return t.Caps.Dim && !ok }) {
		kept = map[string]float64{}
		for _, t := range lamps {
			if t.Caps.Dim {
				kept[t.ID] = float64(t.level())
			}
		}
		h.balances[group] = kept
	}
	brightest := 0.0
	for _, t := range lamps {
		brightest = max(brightest, kept[t.ID])
	}
	shares := map[string]float64{}
	for _, t := range lamps {
		shares[t.ID] = kept[t.ID] / brightest
	}
	return shares
}

// level is what a lamp has, or will have when it is switched on. One that never told counts as full.
func (t *thing) level() int {
	if t.before > 0 {
		return t.before
	}
	if l := t.Shown().Level; l != nil && *l > 0 {
		return *l
	}
	return 100
}

// portion is a share of a level, and never off.
func portion(level int, share float64) int {
	return max(1, int(math.Round(float64(level)*share)))
}

// setMood sets what the mood names and switches off every other light in its reach. What does not answer is skipped.
func (h *Hub) setMood(m home.Mood, now time.Time) error {
	var asked []*thing
	for _, t := range h.things {
		set, touched := m.Wants(&t.Thing)
		if !touched || t.Condition == home.Silent {
			continue
		}
		h.ask(t, home.Change{Settings: set}, now)
		asked = append(asked, t)
	}
	if len(asked) == 0 {
		return ErrSilent
	}
	h.touched(asked, "")
	return nil
}

// touched ends what a command to these lamps ends: the fades of their rows, and the balance of every other group they
// are in.
func (h *Hub) touched(lamps []*thing, group string) {
	for id, g := range h.config.Groups {
		if id != group && slices.ContainsFunc(lamps, func(t *thing) bool { return slices.Contains(g.Lamps, t.ID) }) {
			delete(h.balances, id)
		}
	}
	for row, f := range h.fades {
		if f.has(lamps) {
			h.stopFade(row, lamps)
		}
	}
}
