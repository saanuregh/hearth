package ui

import (
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/view"
)

const monthForm = "2006-01"

const (
	weekdays  = 22.0
	monthHigh = rowHigh + weekdays + 5*rowHigh
	mark      = 38.0 // the circle of a task, before its title
	apart     = 16.0 // the first task from the events
	warning   = 28.0
)

// today is the home's date, at midnight UTC. Dates count in UTC so that no change of clocks shifts one.
func (a *App) today() time.Time {
	v := a.view.Get()
	y, m, d := a.now().UTC().Add(time.Duration(v.Offset) * time.Second).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// month is the first day of the month the calendar shows.
func (a *App) month() time.Time {
	t := a.today()
	return time.Date(t.Year(), t.Month()+time.Month(a.pages.turn.Get()), 1, 0, 0, 0, 0, time.UTC)
}

func (a *App) addButton(z size) {
	if z.Wide {
		return // the field is always there
	}
	can := pick(a, func(v *view.View) bool { return v.Day.TasksID != "" && v.Day.Notice == nil })
	ui.Show(func() bool { return can() && a.live() }, func() {
		button("Add task", func() {
			a.pages.adding.Set(!a.pages.adding.Peek() || a.pages.day.Peek() != "")
			a.pages.day.Set("")
		}).Style(pillLook, s.Height(rowHigh), s.Radius(22), s.Padding(0, 18)).
			Children(func() { say("Add task", small, s.Regular, cream) })
	})
}

func (a *App) dayPage(z size) {
	day := pick(a, func(v *view.View) view.Day { return v.Day })
	a.orNotice(func() *view.Notice { return day().Notice }, func() {
		a.fetchMonths()
		// The month stands still at the foot: level with the lamps on a laptop, just above the folded ones on a phone.
		foot, roomy := footing, z.Wide || z.H >= 700
		if z.Folds {
			foot = 4 + 8*z.tall()
		}
		high := z.Page - z.Head - monthHigh - foot
		wrong := func() string {
			if text := a.pages.unsent.Get(); text != "" {
				return text
			}
			return day().Warn
		}
		rows := func() int {
			free := high
			if roomy {
				free -= apart
			}
			if z.Wide || a.pages.adding.Get() {
				free -= rowHigh
			}
			if z.Wide || a.pages.adding.Get() || wrong() != "" { // also the room for what may go wrong with it
				free -= warning
			}
			return max(3, int(free/rowHigh)) // on the very shortest phones the page scrolls
		}
		above := func() ui.Element {
			if z.Wide { // the month stays below it, however long it is
				return scrolling(high).Style(s.Height(px(high+ring)), s.Margin(-ring, -pad, 0, -pad), s.Padding(ring, pad, 0, pad), s.NoShrink(true))
			}
			return ui.Column().Style(s.MinHeight(px(high)), s.NoShrink(true))
		}
		above().Children(func() {
			a.items(day, rows, roomy)
			ui.Show(func() bool { return day().TasksID != "" && a.pages.day.Get() == "" && (z.Wide || a.pages.adding.Get()) }, func() {
				a.addField(func() string { return day().TasksID }, !z.Wide)
			})
			ui.Show(func() bool { return wrong() != "" }, func() {
				say(wrong, small, s.Regular, alarm).Style(s.Height(warning), s.Padding(4, 0, 0, 0), s.NoShrink(true))
			})
		})
		ui.Show(func() bool { return z.Wide || !a.pages.all.Get() }, a.calendar)
	})
}

// items lists the chosen date, or what comes next, the first task and how many more there are.
func (a *App) items(day func() view.Day, most func() int, roomy bool) {
	type entry struct {
		view.Item
		more  int  // instead of an item
		less  bool // the same, at the end of all
		task  bool // or what is left are tasks
		apart bool // from the events above it
	}
	list := derive(func() (out []entry) {
		var events, tasks []view.Item
		if date := a.pages.day.Get(); date != "" {
			empty := "–" // the month has not come, or not yet
			if m := a.pages.months.Get()[date[:len(monthForm)]]; m != nil {
				empty = "Nothing planned"
				for _, i := range m.Items {
					if i.Date == date {
						events = append(events, i)
					}
				}
			}
			if len(events) == 0 {
				t, _ := time.Parse(time.DateOnly, date)
				return []entry{{Item: view.Item{When: t.Format("Mon 2 Jan"), Title: empty}}}
			}
		} else {
			for _, i := range day().Items {
				if i.TaskID != "" {
					tasks = append(tasks, i)
				} else {
					events = append(events, i)
				}
			}
		}
		total, rows := len(events)+len(tasks), most()
		if total > rows && !a.pages.all.Get() {
			kept := tasks[:min(1, len(tasks))]
			events = events[:min(len(events), rows-1-len(kept))]
			tasks = tasks[:min(len(tasks), rows-1-len(events))]
		}
		for _, i := range events {
			out = append(out, entry{Item: i})
		}
		for n, i := range tasks {
			out = append(out, entry{Item: i, task: true, apart: roomy && n == 0 && len(events) > 0})
		}
		if hidden := total - len(out); hidden > 0 {
			out = append(out, entry{more: hidden, task: len(tasks) > 0})
		} else if a.pages.all.Get() {
			out = append(out, entry{less: true, task: len(tasks) > 0})
		}
		return out
	})
	each(list, func(_ int, e func() entry) {
		kind := func() string {
			switch {
			case e().more > 0 || e().less:
				return "more"
			case e().task:
				return "task"
			}
			return "event"
		}
		ui.DynamicOn(kind, func(kind string) {
			row := s.Of(s.Height(rowHigh), s.Width(s.Fill), s.NoShrink(true))
			switch kind {
			case "more":
				text := func() string {
					if e().less {
						return "Show less"
					}
					return strconv.Itoa(e().more) + " more"
				}
				button(text, func() { a.pages.all.Set(!e().less) }).Style(row, s.Padding(0, 0, 0, step), s.When(func() bool { return e().task }, s.Padding(0, 0, 0, mark))).
					Children(func() { say(text, normal, s.Medium, soft) })
			case "task":
				done := func() bool { return e().Done }
				button(func() string { return e().Title }, func() {
					a.press(day().TasksID, home.Change{Done: &home.TaskDone{ID: e().TaskID, Done: !e().Done}})
				}).Role(ui.RoleCheckBox).Checked(done).Style(row, s.When(func() bool { return e().apart }, s.Margin(apart, 0, 0, 0))).Children(func() {
					ui.Row().Style(s.Width(mark), s.NoShrink(true)).Children(func() {
						ui.Box().Style(s.Width(24), s.Height(24), s.Radius(12), s.BorderWidth(2), s.BorderColor(soft), s.Align(s.Center), s.Justify(s.Center),
							s.When(done, s.Background(cream), s.BorderColor(cream))).Children(func() {
							icon(iconCheck, 18, dark).Hidden(func() bool { return !done() })
						})
					})
					cut(func() string { return e().Title }, normal, s.Medium, cream).Style(s.Grow(1), tinted(done, soft), s.When(done, s.Strikethrough(true)))
					say(func() string {
						if done() {
							return "Undo"
						}
						return e().End
					}, small, s.Regular, soft).Style(s.Padding(0, 0, 0, 10), s.NoShrink(true))
				})
			default:
				ui.Row().Style(row).Children(func() {
					say(func() string { return e().When }, small, s.Regular, soft).Style(s.Width(step), s.NoShrink(true))
					cut(func() string { return e().Title }, normal, s.Medium, cream).Style(s.Grow(1))
					say(func() string { return e().End }, small, s.Regular, soft).Style(s.Padding(0, 0, 0, 10), s.NoShrink(true))
				})
			}
		})
	})
}

func (a *App) addField(list func() string, focus bool) {
	add := func() {
		if text := strings.TrimSpace(a.pages.draft.Peek()); text != "" {
			a.host.Send(list(), home.Change{Add: &text}, false, func(err error) {
				a.c.Post(func() { a.notAdded(text, err) })
			})
			a.pages.draft.Set("")
		}
		a.pages.adding.Set(false)
	}
	typed := func() bool { return strings.TrimSpace(a.pages.draft.Get()) != "" }
	// Wider than the page by its round ends, so that at rest its text lines up with the tasks.
	ui.Row().Style(s.Height(rowHigh), s.Margin(0, -10), s.Padding(0, 0, 0, 10), s.Radius(22), s.NoShrink(true),
		s.FocusWithin(s.Background(field)), s.When(typed, s.Background(field))).Children(func() {
		say("+", 26, s.Regular, soft).Style(s.Width(24), s.TextAlign(s.Center), s.Margin(0, mark-24, 4, 0), s.NoShrink(true)).AccessHidden(true)
		in := ui.TextInput(a.pages.draft).Placeholder("Add a task").MaxLength(200).OnSubmit(add)
		in.Label("Add a task").Style(s.Grow(1), s.MinWidth(0), s.Height(rowHigh), s.Padding(0), s.Background(s.RGBA(0, 0, 0, 0)), s.BorderWidth(0), s.FontSize(normal))
		if focus {
			in.AutoFocus()
		}
		ui.Show(typed, func() {
			button("Add", add).Style(pillLook, s.Height(rowHigh), s.Radius(22), s.Padding(0, 20), s.Margin(0, 0, 0, 8), s.NoShrink(true)).
				Children(func() { say("Add", small, s.Regular, cream) })
		})
	})
}

// notAdded gives back the text of a task that the hub did not take, unless the user already types another.
func (a *App) notAdded(text string, err error) {
	a.pages.unsent.Set("")
	if err == nil {
		return
	}
	a.pages.unsent.Set("The task was not added. Try again")
	if a.pages.draft.Peek() == "" {
		a.pages.draft.Set(text)
		a.pages.adding.Set(true)
	}
}

// calendar is a month one can turn. Six weeks share the height of five.
func (a *App) calendar() {
	turn := func(by int) {
		a.pages.day.Set("")
		a.pages.turn.Set(a.pages.turn.Peek() + by)
	}
	ui.Row().Style(s.Height(rowHigh), s.Margin(0, -10, 0, 0), s.NoShrink(true)).Children(func() {
		side := s.Of(s.Width(hit), s.Height(rowHigh), s.Justify(s.Center), s.NoShrink(true))
		say(func() string { return a.month().Format("January 2006") }, normal, s.Medium, cream).Style(s.Grow(1))
		ui.Show(func() bool { return a.pages.failed.Get() == a.month().Format(monthForm) }, func() {
			say("No answer", small, s.Regular, alarm)
		}, func() {
			ui.Show(func() bool { return a.pages.turn.Get() != 0 }, func() {
				button("Back to this month", func() { turn(-a.pages.turn.Peek()) }).Style(s.Height(rowHigh), s.Padding(0, 8), s.NoShrink(true)).
					Children(func() { say("Today", small, s.Regular, soft) })
			})
		})
		button("Earlier month", func() { turn(-1) }).Style(side).Children(func() { icon(iconBack, 26, soft) })
		button("Later month", func() { turn(1) }).Style(side).Children(func() { icon(iconGo, 26, soft) })
	})
	month, today := derive(a.month), derive(a.today) // each date reads them many times
	monday := pick(a, func(v *view.View) bool { return v.Monday })
	// before counts the empty places before the first of the month.
	before := derive(func() int {
		n := int(month().Weekday())
		if monday() {
			n = (n + 6) % 7
		}
		return n
	})
	weeks := func() int { return (before() + month().AddDate(0, 1, -1).Day() + 6) / 7 }
	busy := derive(func() map[string]bool {
		out := map[string]bool{}
		if m := a.pages.months.Get()[month().Format(monthForm)]; m != nil {
			for _, i := range m.Items {
				out[i.Date] = true
			}
		}
		return out
	})

	const cell = (inner + 20) / 7
	ui.Row().Style(s.Margin(0, -10), s.NoShrink(true)).Children(func() {
		for i := range 7 {
			say(func() string {
				if monday() {
					return "MTWTFSS"[i : i+1]
				}
				return "SMTWTFS"[i : i+1]
			}, small, s.Regular, soft).Style(s.Width(cell), s.TextAlign(s.Center), s.FixedLineHeight(weekdays))
		}
	})
	ui.DynamicOn(weeks, func(n int) {
		high := rowHigh
		if n > 5 {
			high = rowHigh * 5 / 6
		}
		for week := range n {
			ui.Row().Style(s.Margin(0, -10), s.NoShrink(true)).Children(func() {
				for column := range 7 {
					a.date(func() time.Time { return month().AddDate(0, 0, week*7+column-before()) }, month, today, busy, cell, high)
				}
			})
		}
	})
}

// showDay turns the calendar to a date and chooses it.
func (a *App) showDay(date string) {
	t, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return
	}
	now := a.today()
	a.pages.turn.Set((t.Year()-now.Year())*12 + int(t.Month()-now.Month()))
	a.pages.day.Set(date)
}

func (a *App) date(at, month, today func() time.Time, busy func() map[string]bool, wide, high float64) {
	name := func() string { return at().Format(time.DateOnly) }
	outside := func() bool { return at().Month() != month().Month() }
	now := func() bool { return at().Equal(today()) }
	past := func() bool { return at().Before(today()) }
	picked := func() bool { return a.pages.day.Get() == name() }
	planned := func() bool { return busy()[name()] }
	busyOrNow := func() bool { return planned() || now() }
	round := min(40, high-3)
	button(func() string { return at().Format("2 January") }, func() {
		if picked() {
			a.pages.day.Set("")
			return
		}
		a.pages.all.Set(false)
		a.pages.day.Set(name())
	}).Disabled(outside).Style(s.Width(px(wide)), s.Height(px(high)), s.Justify(s.Center), s.When(outside, s.Invisible(true))).Children(func() {
		ui.Box().Style(s.Width(px(round)), s.Height(px(round)), s.Radius(px(round/2)), s.Align(s.Center), s.Justify(s.Center),
			s.When(now, s.Background(quiet)), s.When(picked, s.Background(cream))).Children(func() {
			say(func() string { return strconv.Itoa(at().Day()) }, small, s.Regular, soft).Style(
				tinted(busyOrNow, cream), s.When(busyOrNow, s.FontWeight(s.Medium)),
				tinted(past, faint), s.When(past, s.FontWeight(s.Regular)),
				s.When(func() bool { return now() || picked() }, s.FontWeight(650)),
				tinted(picked, dark))
			ui.Box().Style(s.Position(s.Absolute), s.Bottom(2), s.Left(px(round/2-2.5)), s.Width(5), s.Height(5), s.Radius(2.5), s.Background(cream),
				s.When(past, s.Background(faint)), s.When(picked, s.Background(dark))).
				Hidden(func() bool { return !planned() })
		})
	})
}

// fetchMonths loads each month the calendar turns to, and loads it again when what comes up changes.
func (a *App) fetchMonths() {
	type want struct {
		month string
		items int
		first string
	}
	ui.Watch(func() want {
		w := want{month: a.month().Format(monthForm)}
		for _, i := range a.view.Get().Day.Items {
			if i.TaskID == "" {
				w.items++
				w.first += i.Date + i.Title + i.End
			}
		}
		return w
	}, func(w, _ want) {
		a.host.Month(w.month, func(m *view.MonthDays, err error) {
			a.c.Post(func() {
				if err != nil {
					a.pages.failed.Set(w.month)
					return
				}
				if a.pages.failed.Peek() == w.month {
					a.pages.failed.Set("")
				}
				a.pages.months.Update(func(all map[string]*view.MonthDays) map[string]*view.MonthDays {
					out := map[string]*view.MonthDays{w.month: m}
					for k, v := range all {
						if k != w.month {
							out[k] = v
						}
					}
					return out
				})
			})
		})
	})
}
