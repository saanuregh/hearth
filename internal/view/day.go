package view

import (
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

const dayAhead = 30 * 24 * time.Hour // how far "Coming up" lists events

func (b *builder) tasks() []home.Task {
	if t := b.first(func(t *home.Thing) bool { return t.Caps.Tasks }); t != nil && b.tasksKnown(t) && !b.screen.NoCalendar {
		return t.State.Tasks
	}
	return nil
}

func (b *builder) tasksKnown(list *home.Thing) bool {
	return list.Known && !b.signedOut(list) && !b.stale(list)
}

func (b *builder) days() Day {
	var day Day
	list := b.first(func(t *home.Thing) bool { return t.Caps.Tasks })
	calendar := b.first(func(t *home.Thing) bool { return t.Caps.Agenda })
	events, known := b.agenda()

	main := calendar
	if main == nil {
		main = list
	}
	switch {
	case b.screen.NoCalendar:
		day.Notice = &Notice{Title: "No calendar here", Text: "This screen shows no events and no tasks."}
		return day
	case main == nil:
		day.Notice = &Notice{Title: "No calendar", Text: "Hearth's config names no calendar and no task list."}
		return day
	case b.signedOut(main):
		a := b.account(main)
		title := a.Title + " signed out"
		if !a.Ever {
			title = a.Title + " is not signed in"
		}
		day.Notice = &Notice{Title: title, Text: capital(b.returns(a.ID)) + " after you sign in.", Account: a.ID}
		return day
	case !known && calendar != nil && calendar.Condition == home.Silent:
		day.Notice = b.notice(calendar, "The calendar does not answer. Hearth keeps trying.")
		return day
	case !known && calendar != nil:
		day.Notice = &Notice{Title: "Connecting", Text: "The calendar has not answered yet."}
		return day
	}
	for _, e := range events {
		if e.End.After(b.now) && e.Start.Before(b.now.Add(dayAhead)) {
			day.Items = append(day.Items, b.item(e))
		}
	}
	if list != nil && !b.signedOut(list) {
		day.TasksID = list.ID
		if !list.FailedAt.IsZero() {
			day.Warn = list.Kind.Title + ": the change was not saved"
		}
	}
	for _, t := range b.tasks() {
		item := Item{Title: t.Title, TaskID: t.ID, Done: t.Done}
		if !t.Done && !t.Due.IsZero() {
			switch n := b.daysTo(t.Due); {
			case n < 0:
				item.End = "late"
			case n < 2:
				item.End = map[int]string{0: "today", 1: "tomorrow"}[n]
			default:
				item.End = b.day(t.Due)
			}
		}
		day.Items = append(day.Items, item)
	}
	switch {
	case day.TasksID != "" && !b.tasksKnown(list):
		day.Items = append(day.Items, Item{When: list.Name, Title: unknown})
	case len(day.Items) == 0:
		day.Items = []Item{{When: "30 days", Title: "Nothing planned"}}
	}
	return day
}

// item is an event that has not ended. One that began on an earlier day stands under today, without a time.
func (b *builder) item(e home.Event) Item {
	on := e.Start.In(b.zone)
	earlier := on.Before(home.Midnight(b.now, b.zone, 0))
	if earlier {
		on = b.now
	}
	i := Item{Date: on.Format(time.DateOnly), When: b.day(on), Title: e.Title}
	if !e.AllDay && !earlier {
		i.End = b.clock(e.Start)
	}
	return i
}

// BuildMonth lists the events of a month, once for each day they touch.
func BuildMonth(s *home.Snapshot, events []home.Event, month, now time.Time) MonthDays {
	b := newBuilder(s, now)
	first := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, b.zone)
	var out MonthDays
	for day := first; day.Month() == first.Month(); day = day.AddDate(0, 0, 1) {
		for _, e := range events {
			if !e.Start.Before(day.AddDate(0, 0, 1)) || !e.End.After(day) && !e.Start.Equal(day) {
				continue
			}
			i := Item{Date: day.Format(time.DateOnly), When: b.day(day), Title: e.Title}
			if !e.AllDay && !e.Start.Before(day) {
				i.End = b.clock(e.Start)
			}
			out.Items = append(out.Items, i)
		}
	}
	return out
}

// brings names what an account brings, such as "calendar and tasks".
func (b *builder) brings(account string) (words []string) {
	for _, w := range []struct {
		text string
		has  func(home.Caps) bool
	}{
		{"calendar", func(c home.Caps) bool { return c.Agenda }},
		{"tasks", func(c home.Caps) bool { return c.Tasks }},
		{"music", func(c home.Caps) bool { return c.Media }},
	} {
		if b.first(func(t *home.Thing) bool { return t.Kind.Account == account && w.has(t.Caps) }) != nil {
			words = append(words, w.text)
		}
	}
	return words
}

// returns says what comes back, such as "calendar and tasks return".
func (b *builder) returns(account string) string {
	words := b.brings(account)
	if len(words) == 1 && words[0] != "tasks" {
		return words[0] + " returns"
	}
	return list(words) + " return"
}

func (b *builder) accounts() (out []Account) {
	for _, a := range b.s.Accounts {
		account := Account{ID: a.ID, Name: a.Title, SignedIn: a.SignedIn}
		switch what := list(b.brings(a.ID)); {
		case a.SignedIn && !a.Ends.IsZero():
			account.Text = "Signed in until " + a.Ends.In(b.zone).Format("2 Jan 2006") + "."
		case a.SignedIn:
			account.Text = "Signed in."
		case a.Ever:
			account.Name = a.Title + " signed out"
			account.Text = "Sign in again for your " + what + "."
		default:
			account.Text = "Sign in for your " + what + "."
		}
		out = append(out, account)
	}
	return out
}
