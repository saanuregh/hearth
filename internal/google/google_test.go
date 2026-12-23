package google

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/saanuregh/hearth/internal/fake"
	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/home/drivertest"
	"github.com/saanuregh/hearth/internal/login/logintest"
)

var zone = time.FixedZone("home", 5*3600+1800)

func clock() time.Time { return time.Now().In(zone) }

// options reaches the services as a signed-in owner. Settings are the thing's config, such as a list of calendars.
func options(t testing.TB, services *fake.Services, settings ...any) home.Options {
	return home.Options{
		Decode: decode(settings...), HTTP: logintest.SignIn(t, SignIn, services, services.Approve),
		Place: home.Place{Zone: zone}, Log: slog.New(slog.DiscardHandler),
	}
}

func decode(settings ...any) func(any) error {
	return func(into any) error {
		for _, s := range settings {
			switch in := into.(type) {
			case *struct{ Calendars any }:
				in.Calendars = s
			case *struct{ List string }:
				in.List = s.(string)
			}
		}
		return nil
	}
}

// at moves the clock of the bubble to a moment of the invented home.
func at(month time.Month, day, hour, minute int) time.Time {
	then := time.Date(2026, month, day, hour, minute, 0, 0, zone)
	time.Sleep(time.Until(then))
	return then
}

func start(t testing.TB) drivertest.Fake {
	services := fake.New(clock)
	o := options(t, services)
	wrong := o
	wrong.HTTP = logintest.New(t, SignIn, services).Client(SignIn.ID)
	before := len(services.Requests())
	return drivertest.Fake{
		Options: o, Wrong: wrong, Contacted: func() bool { return len(services.Requests()) > before },
		Silence: func() { services.Silence(fake.Google, true) },
	}
}

func TestDriver(t *testing.T) {
	t.Run("calendar", func(t *testing.T) {
		drivertest.Run(t, drivertest.Case{
			Kind: Calendar, Refused: home.ErrSignIn, Bubble: true, Patience: 6 * time.Minute,
			Start: start,
		})
	})
	t.Run("tasks", func(t *testing.T) {
		has := func(title string, done bool) func(home.State) bool {
			return func(s home.State) bool {
				return slices.ContainsFunc(s.Tasks, func(t home.Task) bool { return t.Title == title && t.Done == done })
			}
		}
		drivertest.Run(t, drivertest.Case{
			Kind: Tasks, Refused: home.ErrSignIn, Bubble: true, Patience: 3 * time.Minute,
			Start: start,
			Changes: []drivertest.Step{
				{Change: home.Change{Done: &home.TaskDone{ID: "task-1", Done: true}}, Shows: has("Buy a purifier filter", true)},
				{Change: home.Change{Done: &home.TaskDone{ID: "task-1"}}, Shows: has("Buy a purifier filter", false)},
				{Change: home.Change{Add: new("Water the plants")}, Shows: has("Water the plants", false)},
			},
		})
	})
}

// Only the token address knows that a sign-in ended. The hub would not try again after home.ErrSignIn.
func TestRefusedTokenIsNotSignedOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		services := fake.New(clock)
		o := options(t, services)
		o.HTTP = &http.Client{Transport: services} // sends no token at all, so every answer is 401
		for _, kind := range []home.Kind{Calendar, Tasks} {
			d, _ := kind.New(o)
			if err := d.Run(t.Context(), home.Session{}); err == nil || errors.Is(err, home.ErrSignIn) || !strings.Contains(err.Error(), "401") {
				t.Errorf("%s: %v", kind.Name, err)
			}
		}
	})
}

func TestRetryAfterIsHonoured(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		services := fake.New(clock)
		o := options(t, services)
		services.RateLimit(fake.Google, 10*time.Minute)
		for _, kind := range []home.Kind{Calendar, Tasks} {
			d, _ := kind.New(o)
			later, ok := errors.AsType[*home.RetryAt](d.Run(t.Context(), home.Session{}))
			if !ok || !later.At.Equal(time.Now().Add(10*time.Minute)) {
				t.Errorf("%s: %+v", kind.Name, later)
			}
		}
	})
}

func read(t *testing.T, o home.Options, from, to time.Time) []string {
	t.Helper()
	d, err := Calendar.New(o)
	if err != nil {
		t.Fatal(err)
	}
	events, err := d.(home.EventReader).Events(t.Context(), from, to)
	if err != nil {
		t.Fatal(err)
	}
	return titles(events)
}

func titles(events []home.Event) []string {
	var all []string
	for _, e := range events {
		all = append(all, e.Title)
	}
	return all
}

func same(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: %q, not %q", what, got, want)
	}
}

func december(day, hour, minute int) time.Time {
	return time.Date(2026, 12, day, hour, minute, 0, 0, zone)
}

func TestAllDayAndTimedEvents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		at(12, 23, 19, 0)
		services := fake.New(clock)
		all := services.Calendars()
		berlin := time.FixedZone("Berlin", 3600)
		all[0].Events = append(all[0].Events,
			fake.Event{Title: "Trip", Start: december(24, 0, 0), End: december(27, 0, 0), AllDay: true},
			fake.Event{Title: "Midnight call", Start: december(24, 0, 0), End: december(24, 0, 30)},
			fake.Event{Title: "Call abroad", Start: time.Date(2026, 12, 25, 20, 0, 0, 0, berlin), End: time.Date(2026, 12, 25, 21, 0, 0, 0, berlin)},
			fake.Event{Title: "Before this month", Start: december(-1, 9, 0), End: december(-1, 10, 0)},
			fake.Event{Title: "Late next month", Start: december(62, 23, 0), End: december(62, 23, 30)},
			fake.Event{Title: "After next month", Start: december(63, 0, 0), End: december(63, 1, 0)},
		)
		services.SetCalendars(all...)
		o := options(t, services)
		d, _ := Calendar.New(o)
		states := make(chan home.State, 10)
		go d.Run(t.Context(), home.Session{Publish: func(s home.State) { states <- s }})
		synctest.Wait()
		agenda := (<-states).Agenda
		same(t, "the agenda", titles(agenda), "Dinner", "Trip", "Midnight call", "Dentist", "Call abroad", "Rent due", "Year end party", "Late next month")
		trip, abroad := agenda[1], agenda[4]
		if !trip.AllDay || !trip.Start.Equal(december(24, 0, 0)) || !trip.End.Equal(december(27, 0, 0)) {
			t.Errorf("all day: %+v", trip)
		}
		if abroad.AllDay || !abroad.Start.Equal(december(26, 0, 30)) || abroad.Start.Location() != zone {
			t.Errorf("another time zone: %+v", abroad)
		}
		time.Sleep(5*time.Minute + time.Second)
		if len(states) != 1 {
			t.Errorf("%d more states after five minutes", len(states))
		}
	})
}

func TestAllCalendarsMerged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		at(12, 23, 19, 0)
		services := fake.New(clock)
		services.SetPageSize(1)
		all := append(services.Calendars(), fake.Calendar{ID: "a/b c@example.com", Name: "Shared", Renamed: "Sports", Events: []fake.Event{
			{Title: "Match", Start: december(28, 18, 0), End: december(28, 20, 0)},
		}})
		services.SetCalendars(all...)
		o := options(t, services)
		log := &bytes.Buffer{}
		o.Log = slog.New(slog.NewTextHandler(log, nil))
		from, to := december(1, 0, 0), december(32, 0, 0)
		same(t, "all", read(t, o, from, to), "Dinner", "Dentist", "Match", "Rent due", "Year end party")

		for _, name := range []string{"Shared", "Sports"} {
			o.Decode = decode([]any{"Bills", name})
			same(t, "named", read(t, o, from, to), "Match", "Rent due")
		}
		log.Reset()
		o.Decode = decode([]any{"Work", "Bills"})
		d, _ := Calendar.New(o)
		reader := d.(home.EventReader)
		for range 2 {
			events, err := reader.Events(t.Context(), from, to)
			if err != nil {
				t.Errorf("one is unknown: %v", err)
			}
			same(t, "one is unknown", titles(events), "Rent due")
		}
		if n := strings.Count(log.String(), "Work"); n != 1 {
			t.Errorf("an unknown name is logged %d times: %s", n, log)
		}
		o.Decode = decode([]any{"Work", "Play"})
		d, _ = Calendar.New(o)
		if _, err := d.(home.EventReader).Events(t.Context(), from, to); err == nil || !strings.Contains(err.Error(), `"Work" or "Play"; it has "Home", "Bills", "Sports"`) {
			t.Errorf("only unknown names give %v", err)
		}
		log.Reset()

		o.Decode = decode("all")
		d, _ = Calendar.New(o)
		reader = d.(home.EventReader)
		all[1].Busy = true
		services.SetCalendars(all...)
		if events, err := reader.Events(t.Context(), from, to); err == nil || !strings.Contains(err.Error(), "500") {
			t.Errorf("a calendar that fails for a moment counts as empty: %q, %v", titles(events), err)
		}
		all[1].Busy = false
		all[1].Broken = true
		services.SetCalendars(all...)
		for range 2 {
			events, err := reader.Events(t.Context(), from, to)
			if err != nil {
				t.Fatal(err)
			}
			same(t, "one is broken", titles(events), "Dinner", "Dentist", "Match", "Year end party")
		}
		if n := strings.Count(log.String(), "Bills"); n != 1 || strings.Contains(log.String(), "@example.com") {
			t.Errorf("logged %d times: %s", n, log)
		}
		for i := range all {
			all[i].Broken = true
		}
		services.SetCalendars(all...)
		if _, err := reader.Events(t.Context(), from, to); err == nil {
			t.Error("no calendar can be read, and nothing says so")
		}
		services.SetCalendars()
		if events, err := reader.Events(t.Context(), from, to); err != nil || events == nil || len(events) != 0 {
			t.Errorf("an account without calendars: %v, %v", events, err)
		}
	})
}

func TestLongNotesAreNotRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		services := fake.New(clock)
		services.SetCalendars(fake.Calendar{ID: "me", Name: "Me", Events: []fake.Event{
			{Title: "Standup", Notes: strings.Repeat("x", 5<<20), Start: december(2, 9, 0), End: december(2, 9, 15)},
		}})
		same(t, "with long notes", read(t, options(t, services), december(1, 0, 0), december(32, 0, 0)), "Standup")
	})
}

func TestSameEventInTwoCalendars(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		services := fake.New(clock)
		one := fake.Event{UID: "shared@example.com", Title: "Standup", Start: december(2, 9, 0), End: december(2, 9, 15)}
		again := one // the same repeated event on its next day
		again.Start, again.End = december(3, 9, 0), december(3, 9, 15)
		declined := fake.Event{UID: "party@example.com", Title: "Party", Start: december(4, 9, 0), End: december(4, 10, 0)}
		mine := declined
		mine.Declined = true
		theirs := fake.Event{UID: "theirs@example.com", Title: "Theirs", Start: december(5, 9, 0), End: december(5, 10, 0)}
		notThem := theirs
		notThem.Declined = true
		services.SetCalendars(
			fake.Calendar{ID: "partner", Name: "Partner", Events: []fake.Event{one, again, declined, notThem}},
			fake.Calendar{ID: "me", Name: "Me", Primary: true, Events: []fake.Event{one, again, mine, theirs}},
		)
		same(t, "merged", read(t, options(t, services), december(1, 0, 0), december(32, 0, 0)), "Standup", "Standup", "Theirs")
	})
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Google leaves cancelled events out unless asked for them, so the fake has none. They need not have a time.
func TestCancelledEventIsLeftOut(t *testing.T) {
	o := home.Options{Decode: decode(), Place: home.Place{Zone: zone}, Log: slog.New(slog.DiscardHandler)}
	o.HTTP = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		body := `{"items":[{"id":"me","summary":"Me"}]}`
		if strings.HasSuffix(r.URL.Path, "/events") {
			body = `{"items":[{"id":"1","status":"cancelled"},{"id":"2","iCalUID":"2","status":"confirmed","summary":"Stays",
				"start":{"date":"2026-12-24"},"end":{"date":"2026-12-25"}}]}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
	same(t, "one of two", read(t, o, december(1, 0, 0), december(32, 0, 0)), "Stays")
}

func TestEventsInAnySpan(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		at(12, 23, 19, 0)
		services := fake.New(clock)
		services.SetCalendars(fake.Calendar{ID: "me", Name: "Me", Events: []fake.Event{
			{Title: "Long ago", Start: time.Date(2024, 2, 29, 9, 0, 0, 0, zone), End: time.Date(2024, 2, 29, 10, 0, 0, 0, zone)},
			{Title: "Across the start", Start: time.Date(2024, 1, 31, 23, 0, 0, 0, zone), End: time.Date(2024, 2, 1, 1, 0, 0, 0, zone)},
			{Title: "Ends at the start", Start: time.Date(2024, 1, 31, 0, 0, 0, 0, zone), End: time.Date(2024, 2, 1, 0, 0, 0, 0, zone), AllDay: true},
			{Title: "A moment", Start: time.Date(2024, 2, 1, 0, 0, 0, 0, zone), End: time.Date(2024, 2, 1, 0, 0, 0, 0, zone)},
			{Title: "At the end", Start: time.Date(2024, 3, 1, 0, 0, 0, 0, zone), End: time.Date(2024, 3, 2, 0, 0, 0, 0, zone), AllDay: true},
		}})
		got := read(t, options(t, services), time.Date(2024, 2, 1, 0, 0, 0, 0, zone), time.Date(2024, 3, 1, 0, 0, 0, 0, zone))
		same(t, "February 2024", got, "Across the start", "A moment", "Long ago")

		// These days begin elsewhere at another moment, but on this home's calendar they are the same dates.
		for _, hours := range []int{-12, 14} {
			day := func(month time.Month, day int) time.Time { return time.Date(2024, month, day, 0, 0, 0, 0, zone) }
			services.SetCalendars(fake.Calendar{ID: "away", Name: "Away", Zone: time.FixedZone("away", hours*3600), Events: []fake.Event{
				{Title: "First", Start: day(2, 1), End: day(2, 2), AllDay: true}, {Title: "Last", Start: day(2, 29), End: day(3, 1), AllDay: true},
				{Title: "Before", Start: day(1, 31), End: day(2, 1), AllDay: true}, {Title: "After", Start: day(3, 1), End: day(3, 2), AllDay: true},
			}})
			same(t, "one day", read(t, options(t, services), day(2, 1), day(2, 2)), "First")
			same(t, "one month", read(t, options(t, services), day(2, 1), day(3, 1)), "First", "Last")
			same(t, "the last day", read(t, options(t, services), day(2, 29), day(3, 1)), "Last")
		}
	})
}

func TestTickUntickAdd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := at(12, 23, 19, 0)
		services := fake.New(clock)
		services.SetPageSize(2)
		services.SetTaskLists(
			fake.TaskList{ID: "other", Name: "Other", Tasks: []fake.Task{{ID: "x", Title: "Elsewhere"}}},
			fake.TaskList{ID: "mine", Name: "Mine", Tasks: []fake.Task{
				{ID: "b", Title: "Second", Due: december(24, 0, 0)},
				{ID: "yesterday", Title: "Ticked yesterday", Done: december(22, 23, 59)},
				{ID: "a", Title: "Third"},
				{ID: "today", Title: "Ticked today in Google's app", Done: december(23, 0, 1), Hidden: true},
				{ID: "sub", Title: "Below the first", Parent: "b"},
			}},
		)
		o := options(t, services, "Mine")
		d, _ := Tasks.New(o)
		states, commands := make(chan home.State, 10), make(chan home.Command)
		go d.Run(t.Context(), home.Session{Publish: func(s home.State) { states <- s }, Commands: commands})
		show := func(tasks []home.Task) (all []string) {
			for _, task := range tasks {
				mark := ""
				if task.Done {
					mark = " ✓"
				}
				all = append(all, task.Title+mark)
			}
			return all
		}
		first := (<-states).Tasks
		same(t, "at first", show(first), "Second", "Below the first", "Third", "Ticked today in Google's app ✓")
		if !first[0].Due.Equal(december(24, 0, 0)) || !first[1].Due.IsZero() {
			t.Errorf("due: %+v", first)
		}
		ask := func(c home.Change) (home.State, error) {
			t.Helper()
			done := make(chan error, 1)
			commands <- home.Command{Change: c, Done: func(err error) { done <- err }}
			err := <-done
			synctest.Wait()
			var last home.State
			for len(states) > 0 {
				last = <-states
			}
			return last, err
		}
		for _, c := range []struct {
			change home.Change
			want   []string
		}{
			{home.Change{Done: &home.TaskDone{ID: "b", Done: true}}, []string{"Second ✓", "Below the first", "Third", "Ticked today in Google's app ✓"}},
			{home.Change{Done: &home.TaskDone{ID: "b"}}, []string{"Second", "Below the first", "Third", "Ticked today in Google's app ✓"}},
			{home.Change{Done: &home.TaskDone{ID: "today"}}, []string{"Second", "Below the first", "Third", "Ticked today in Google's app"}},
			{home.Change{Add: new("  New one ")}, []string{"New one", "Second", "Below the first", "Third", "Ticked today in Google's app"}},
		} {
			s, err := ask(c.change)
			if err != nil {
				t.Error(err)
			}
			same(t, "after a command", show(s.Tasks), c.want...)
		}
		if s, err := ask(home.Change{Done: &home.TaskDone{ID: "gone", Done: true}}); err == nil || len(s.Tasks) != 5 {
			t.Errorf("a task that is gone: %v, %+v", err, s)
		}
		if time.Since(now) > time.Second {
			t.Error("a command waited for the next poll")
		}
		time.Sleep(2*time.Minute + time.Second)
		if len(states) != 1 {
			t.Errorf("%d more states after two minutes", len(states))
		}
	})
}

func TestUnknownTaskList(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		services := fake.New(clock)
		d, _ := Tasks.New(options(t, services, "Work"))
		if err := d.Run(t.Context(), home.Session{}); err == nil || !strings.Contains(err.Error(), `"Work"; it has "My Tasks"`) {
			t.Errorf("%v", err)
		}
		services.SetTaskLists()
		if err := d.Run(t.Context(), home.Session{}); err == nil || err.Error() != "the account has no task list" {
			t.Errorf("%v", err)
		}
	})
}
