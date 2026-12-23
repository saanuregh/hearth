package view

import (
	"slices"
	"strings"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

const (
	soon       = 7 * 24 * time.Hour  // how far the second line looks ahead
	trusted    = 2 * time.Hour       // what a silent service said last
	grace      = 10 * time.Minute    // an event stays the next one for a while after it began
	filterLow  = 10                  // percent
	signInEnds = 14 * 24 * time.Hour // when its end is worth a line
	fullSpeed  = 95                  // percent of a fan's top speed
)

// lines are the three lines: the day and its rain, what is next, and the most important of all the rest.
func (b *builder) lines(trouble []Line) (out [3]*Line) {
	out[0] = &Line{Left: b.now.Format("Mon 2 Jan")}
	if t := b.first(func(t *home.Thing) bool { return t.Caps.Forecast }); t != nil {
		out[0].Opens = OpensWeather
		switch f := b.forecast(); {
		case f != nil:
			out[0].Right = b.rain(f)
		case !t.Known && t.Condition == home.Connecting:
			out[0].Right = unknown
		default:
			out[0].Right = "No forecast"
		}
	}

	events, known := b.agenda()
	next, rest := b.next(events)
	switch {
	case b.screen.NoCalendar, b.first(func(t *home.Thing) bool { return t.Caps.Agenda }) == nil:
	case !known:
		out[1] = &Line{Left: "Calendar", Right: unknown, Opens: OpensDay}
	case next == nil:
		out[1] = &Line{Left: "7 days", Right: "Nothing planned", Opens: OpensDay}
	default:
		out[1] = b.event(*next)
	}

	switch len(trouble) {
	case 0:
		out[2] = b.third(rest)
	case 1:
		out[2] = &trouble[0]
	default:
		out[2] = &Line{
			Left: trouble[0].Left, Right: "and " + number(float64(len(trouble)-1), 0) + " more",
			Trouble: true, Opens: OpensTrouble,
		}
	}
	return out
}

// stale reports whether an online service has been silent for too long to trust what it said.
func (b *builder) stale(t *home.Thing) bool {
	return t.Condition == home.Silent && b.now.Sub(t.Since) > trusted
}

// agenda joins all calendars that answered and are signed in.
func (b *builder) agenda() (events []home.Event, known bool) {
	for _, t := range b.find(func(t *home.Thing) bool { return t.Caps.Agenda && !b.screen.NoCalendar }) {
		if t.Known && !b.signedOut(t) && !b.stale(t) {
			events, known = append(events, t.State.Agenda...), true
		}
	}
	slices.SortStableFunc(events, func(a, b home.Event) int { return a.Start.Compare(b.Start) })
	return events, known
}

// next picks the event of the second line: the first with a time within a week, else the first that lasts all day.
// rest is every other event still to come.
func (b *builder) next(events []home.Event) (next *home.Event, rest []home.Event) {
	at := -1
	for i, e := range events {
		if e.Start.After(b.now.Add(soon)) {
			break
		}
		if !e.AllDay && e.Start.Add(grace).After(b.now) {
			at = i
			break
		}
		if e.AllDay && e.End.After(b.now) && at < 0 {
			at = i
		}
	}
	for i, e := range events {
		if i != at && (e.AllDay && e.End.After(b.now) || e.Start.After(b.now)) {
			rest = append(rest, e)
		}
	}
	if at >= 0 {
		next = &events[at]
	}
	return next, rest
}

func (b *builder) event(e home.Event) *Line {
	l := &Line{Left: b.day(e.Start), Right: e.Title, Opens: OpensDay}
	if e.AllDay {
		if e.Start.Before(b.now) {
			l.Left = "Today"
		}
		return l
	}
	if l.Left == "Today" {
		l.Left = b.clock(e.Start)
	} else {
		l.End = b.clock(e.Start)
	}
	return l
}

// third is the third line of a home without trouble.
func (b *builder) third(rest []home.Event) *Line {
	today, late := 0, 0
	for _, t := range b.tasks() {
		switch {
		case t.Done || t.Due.IsZero():
		case b.daysTo(t.Due) < 0:
			late++
		case b.daysTo(t.Due) == 0:
			today++
		}
	}
	if n := today + late; n > 0 {
		when := " due"
		if late == 0 {
			when = " today"
		} else if today == 0 {
			when = " late"
		}
		return &Line{Left: "To do", Right: plural(n, "task", "tasks") + when, Opens: OpensDay}
	}
	// Today before tomorrow; with a time before all day.
	rank := func(e home.Event) int {
		n := max(0, b.daysTo(e.Start)) * 2
		if e.AllDay {
			n++
		}
		return n
	}
	if len(rest) > 0 {
		if first := slices.MinFunc(rest, func(a, c home.Event) int { return rank(a) - rank(c) }); rank(first) < 4 {
			return b.event(first)
		}
	}
	if l := b.upkeep(); l != nil {
		return l
	}
	if len(rest) > 0 {
		return b.event(rest[0])
	}
	return nil
}

func (b *builder) upkeep() *Line {
	for _, t := range b.find(roomShows) {
		if left, ok := value(t, home.Filter); ok && left < filterLow {
			return &Line{Left: b.called(t), Right: "Filter " + b.reading(home.Filter, left) + " left", Opens: OpensRoom}
		}
	}
	for _, a := range b.s.Accounts {
		if a.SignedIn && !a.Ends.IsZero() && a.Ends.Sub(b.now) < signInEnds {
			return &Line{Left: a.Title, Right: "Sign in again by " + a.Ends.In(b.zone).Format("2 Jan"), Opens: OpensAccounts}
		}
	}
	return nil
}

// trouble lists everything that needs attention, the worst first and within one kind by name.
func (b *builder) trouble() (out []Line) {
	add := func(left, right string, opens Opens) {
		out = append(out, Line{Left: left, Right: right, Trouble: true, Opens: opens})
	}
	named := slices.SortedFunc(slices.Values(b.find(func(*home.Thing) bool { return true })), byName)
	page := func(t *home.Thing) Opens {
		if t.Caps.Class == home.Plug {
			return OpensPower
		}
		return OpensRoom
	}

	for _, t := range named {
		for _, q := range t.Alarms {
			v, ok := value(t, q)
			if !ok {
				continue
			}
			doing := b.reading(q, v)
			if fan, ok := value(t, home.FanSpeed); ok && fan >= fullSpeed {
				doing = "fan at full speed"
			}
			add(home.Quantities[q].Alarm.Text, doing, page(t))
		}
	}
	for _, t := range named {
		if t.State.Fault != "" && t.Known && t.Condition != home.Silent {
			add(b.called(t), t.State.Fault, page(t))
		}
	}
	for _, t := range named {
		if roomShows(t) && t.Condition == home.Silent {
			add(b.called(t), silence(t), OpensRoom)
		}
	}
	for _, t := range named {
		if t.Caps.Class == home.Plug && t.Condition == home.Silent {
			name := b.called(t)
			if !strings.Contains(strings.ToLower(name), "plug") {
				name += " plug"
			}
			add(name, silence(t), OpensPower)
		}
	}
	// A lamp of its own says so itself, and so does a group when nothing in it answers.
	told := map[string]bool{} // a lamp may be in two groups
	for _, r := range b.screen.Rows {
		if lamps := b.members(r); r.Group && slices.ContainsFunc(lamps, answers) {
			for _, t := range slices.SortedFunc(slices.Values(lamps), byName) {
				if !answers(t) && !told[t.ID] {
					told[t.ID] = true
					add(b.called(t), silence(t), OpensLight+Opens(r.ID))
				}
			}
		}
	}
	if b.s.Unsaved {
		add("History", "is not being saved", OpensTrouble)
		out[len(out)-1].Hint = "Hearth keeps the last day in memory and tries again every few minutes. Is the disk of the server full?"
	}
	for _, a := range b.s.Accounts {
		// Music says so in its own place.
		if !a.SignedIn && b.first(func(t *home.Thing) bool { return t.Kind.Account == a.ID && !t.Caps.Media }) != nil {
			if a.Ever {
				add(a.Title+" signed out", "sign in again", OpensAccounts)
			} else {
				add(a.Title, "sign in", OpensAccounts)
			}
		}
	}
	return out
}

func answers(t *home.Thing) bool { return t.Condition != home.Silent }

func silence(t *home.Thing) string {
	switch t.Problem {
	case home.NoKey:
		return "no key"
	case home.WrongKey:
		return "wrong key"
	}
	return "no answer"
}

// notice explains a thing that does not answer.
func (b *builder) notice(t *home.Thing, hint string) *Notice {
	switch {
	case t.Problem == home.NoKey:
		return &Notice{Title: "No key yet", Text: "Its key is missing in Hearth's secrets file."}
	case t.Problem == home.WrongKey:
		return &Notice{Title: "Wrong key", Text: "The device was probably paired again. Export its key once more and put it in Hearth's secrets file."}
	case !t.Known:
		return &Notice{Title: "No answer yet", Text: hint}
	}
	return &Notice{Title: "No answer since " + b.since(t.Since), Text: hint}
}
