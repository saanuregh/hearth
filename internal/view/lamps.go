package view

import (
	"math"
	"slices"
	"strconv"
	"time"
	"unicode"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
)

const (
	settingAfter = 300 * time.Millisecond // a quicker answer needs no word
	levelNear    = 2                      // how far a level may be from a mood's and still match
	colorNear    = 0.05                   // the same for a colour, in look.Difference
)

func (b *builder) members(r home.Row) (out []*home.Thing) {
	for _, id := range r.Things {
		if t := b.s.Thing(id); t != nil {
			out = append(out, t)
		}
	}
	return out
}

func (b *builder) rows() (rows []Row, pages map[string]LightPage) {
	pages = map[string]LightPage{}
	for _, r := range b.screen.Rows {
		row := b.row(r)
		if row.Dims {
			row.Opens = OpensLight + Opens(r.ID)
			pages[r.ID] = b.lightPage(r)
		}
		if b.screen.Icons() {
			row.Icon = r.Icon
		}
		rows = append(rows, row)
	}
	for _, t := range b.find(func(t *home.Thing) bool { return t.Caps.Dim }) {
		if _, shown := pages[t.ID]; !shown {
			page := b.lightPage(home.Row{ID: t.ID, Name: b.called(t), Things: []string{t.ID}})
			page.Alone = true
			pages[t.ID] = page
		}
	}
	return rows, pages
}

// row shows the brightest lamp, in the colours of those that are lit.
func (b *builder) row(r home.Row) Row {
	all := b.members(r)
	here := keep(all, answers)
	lit := keep(here, (*home.Thing).On)
	out := Row{ID: r.ID, Name: r.Name, On: len(lit) > 0, Dead: len(here) == 0}
	for _, t := range all {
		out.Dims = out.Dims || t.Caps.Dim
		out.Confirm = out.Confirm || t.Confirm != ""
	}

	show := lit
	if len(show) == 0 {
		show = here
	}
	if len(show) == 0 {
		show = all
	}
	for _, t := range show {
		s, share := t.Shown(), 1
		if s.Level != nil {
			out.Level = max(out.Level, *s.Level)
			if t.On() {
				share = max(1, *s.Level)
			}
		}
		out.Glow = append(out.Glow, Glow{Color: seen(s.Color).String(), Share: share})
	}

	switch {
	case out.Dead:
		out.Text, out.Warn = unknown, "No answer"
		if len(all) > 0 && all[0].Problem != home.NoProblem {
			out.Warn = capital(silence(all[0]))
		}
		return out
	case !slices.ContainsFunc(here, func(t *home.Thing) bool { return t.Known }):
		out.Text = unknown
	case !out.On:
		out.Text = "Off"
	case out.Dims:
		out.Text = strconv.Itoa(out.Level) + "%"
	default:
		out.Text = b.doing(lit[0])
	}

	if slices.ContainsFunc(here, func(t *home.Thing) bool { return !t.FailedAt.IsZero() }) {
		if out.On && out.Dims {
			out.Warn = "Still " + out.Text
		} else {
			out.Warn = "Still " + onOff(out.On)
		}
	}
	fade, fading := b.s.Fades[r.ID]
	switch {
	case slices.ContainsFunc(here, b.slow):
		out.Note = "setting"
	case !out.On:
	case fading:
		out.Note = "off " + b.short(fade.Ends)
	case len(lit) < len(all):
		out.Note = strconv.Itoa(len(lit)) + " of " + strconv.Itoa(len(all))
	}
	return out
}

func keep(things []*home.Thing, fits func(*home.Thing) bool) (out []*home.Thing) {
	for _, t := range things {
		if fits(t) {
			out = append(out, t)
		}
	}
	return out
}

// slow reports whether a command has been open for long enough to say so.
func (b *builder) slow(t *home.Thing) bool {
	return !t.Asked.Empty() && b.now.Sub(t.AskedAt) >= settingAfter
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// doing is what a thing that only switches does while it is on.
func (b *builder) doing(t *home.Thing) string {
	if w, ok := value(t, home.Power); ok {
		return b.reading(home.Power, w)
	}
	if m := t.Shown().Mode; m != nil && *m != "" {
		return capital(string(*m))
	}
	return "On"
}

func (b *builder) lightPage(r home.Row) LightPage {
	p := LightPage{Name: r.Name}
	lamps := b.members(r)
	for i, t := range lamps {
		p.Lamps = append(p.Lamps, b.row(home.Row{ID: t.ID, Name: t.Name, Things: []string{t.ID}}))
		if t.Caps.Color {
			p.Field = append(p.Field, t.ID)
		}
		if t.Caps.White || t.Caps.Color {
			p.Strip = append(p.Strip, t.ID)
		}
		c := t.Shown().Color
		if !answers(t) || c == nil {
			continue
		}
		pin := Pin{ID: t.ID, Letter: letter(lamps, i), Color: c.Seen().String(), White: c.White, X: round(c.Warmth)}
		if !c.White {
			x, y := look.FieldPlace(c.RGB)
			pin.X, pin.Y = round(x), round(y)
		}
		p.Pins = append(p.Pins, pin)
	}
	if len(lamps) == 1 {
		p.History = chartOf(lamps[0])
	}
	if fade, ok := b.s.Fades[r.ID]; ok {
		p.FadeOff, p.FadeMinutes = b.short(fade.Ends), fade.Minutes
	}
	if !slices.ContainsFunc(lamps, answers) && len(lamps) > 0 {
		p.Notice = b.notice(lamps[0], "Is it on at the wall switch? Hearth keeps trying and will reconnect by itself.")
	}
	return p
}

// letter is the first letter of a lamp's name. Where others begin with the same, the first one that differs follows it.
func letter(lamps []*home.Thing, i int) string {
	name := []rune(lamps[i].Name)
	if len(name) == 0 {
		return ""
	}
	same := 0 // letters from the start, with the most similar other name
	for j, other := range lamps {
		n := 0
		for _, r := range other.Name {
			if j == i || n >= len(name) || unicode.ToLower(name[n]) != unicode.ToLower(r) {
				break
			}
			n++
		}
		same = max(same, n)
	}
	one := capital(string(name[:1]))
	if same == 0 || same >= len(name) {
		return one
	}
	return one + string(name[same])
}

func round(v float64) float64 { return math.Round(v*1000) / 1000 }

func (b *builder) moods() (moods []Mood, off *Mood) {
	for _, m := range b.screen.Moods {
		moods = append(moods, b.mood(m))
	}
	if len(b.screen.Moods)+len(b.screen.Rows) == 0 {
		return moods, nil
	}
	none := b.mood(home.Mood{ID: "off", Name: "Off", Room: b.screen.Room})
	none.On = false // it is a way, not a state
	if room := b.screen.Room; room != "" {
		none.ID, none.Off = room, true
		if len(b.find(func(t *home.Thing) bool { return t.Room == room && t.Caps.Class == home.Light })) == 0 {
			return moods, nil
		}
	}
	return moods, &none
}

func (b *builder) mood(m home.Mood) Mood {
	mood := Mood{ID: m.ID, Name: m.Name, On: b.stands(m)}
	for _, r := range b.screen.Rows {
		lamps := b.members(r)
		if !slices.ContainsFunc(lamps, func(t *home.Thing) bool { return t.Caps.Dim }) {
			continue
		}
		var lamp MoodLamp
		for _, t := range lamps {
			set, touched := m.Wants(t)
			if !touched {
				set = t.Shown()
			}
			if set.On == nil || !*set.On {
				continue
			}
			set = set.Over(t.State.Settings) // what the mood leaves open stays as it is
			level := 100
			if set.Level != nil {
				level = *set.Level
			}
			lamp.Level = max(lamp.Level, level)
			lamp.Glow = append(lamp.Glow, Glow{Color: seen(set.Color).String(), Share: level})
		}
		mood.Lamps = append(mood.Lamps, lamp)
	}
	return mood
}

// stands reports whether the home is as a mood wants it. Silent things do not count; one that was never heard from, or
// that is about to change, leaves the question open.
func (b *builder) stands(m home.Mood) bool {
	counted := 0
	for i := range b.s.Things {
		t := &b.s.Things[i]
		set, touched := m.Wants(t)
		if !touched || !answers(t) {
			continue
		}
		if !t.Known || !t.Asked.Empty() || !matches(set, t.State.Settings) {
			return false
		}
		counted++
	}
	return counted > 0
}

func matches(want, is home.Settings) bool {
	if want.On != nil && (is.On == nil || *is.On != *want.On) {
		return false
	}
	if want.Level != nil && (is.Level == nil || max(*is.Level-*want.Level, *want.Level-*is.Level) > levelNear) {
		return false
	}
	if want.Color != nil && (is.Color == nil || look.Difference(want.Color.Seen(), is.Color.Seen()) > colorNear) {
		return false
	}
	return want.Mode == nil || is.Mode != nil && *is.Mode == *want.Mode
}
