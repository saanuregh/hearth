package google

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/login"
)

const (
	calendarPoll = 5 * time.Minute
	atOnce       = 4 // calendars read side by side
)

// Run publishes the events of this month and the next at each poll.
func (c *calendar) Run(ctx context.Context, s home.Session) error {
	for {
		now := time.Now().In(c.options.Place.Zone)
		month := func(n int) time.Time {
			return time.Date(now.Year(), now.Month()+time.Month(n), 1, 0, 0, 0, 0, now.Location())
		}
		events, err := c.Events(ctx, month(0), month(2))
		if err != nil {
			return err
		}
		s.Publish(home.State{Agenda: events})
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(calendarPoll):
		}
	}
}

type calendarEntry struct {
	ID, Summary, SummaryOverride string
	Primary, Deleted             bool
}

func (e calendarEntry) name() string { return cmp.Or(e.SummaryOverride, e.Summary) }

type eventEntry struct {
	ICalUID, Summary, Status string
	Start, End               moment
	Attendees                []struct {
		Self           bool
		ResponseStatus string
	}
}

type moment struct{ Date, DateTime string }

func (e eventEntry) declined() bool {
	for _, a := range e.Attendees {
		if a.Self {
			return a.ResponseStatus == "declined"
		}
	}
	return false
}

// Events reads every chosen calendar from one moment to another. It implements home.EventReader.
func (c *calendar) Events(ctx context.Context, from, to time.Time) ([]home.Event, error) {
	calendars, err := c.calendars(ctx)
	if err != nil {
		return nil, err
	}
	copies := make([][]copied, len(calendars))
	failed := make([]error, len(calendars))
	free := make(chan struct{}, atOnce)
	var reading sync.WaitGroup
	for i, entry := range calendars {
		reading.Go(func() {
			free <- struct{}{}
			defer func() { <-free }()
			copies[i], failed[i] = c.read(ctx, entry.ID, from, to)
		})
	}
	reading.Wait()
	if err := c.judge(calendars, failed); err != nil {
		return nil, err
	}
	return merge(calendars, copies, from, to), nil
}

func (c *calendar) calendars(ctx context.Context) ([]calendarEntry, error) {
	query := url.Values{}
	if len(c.names) > 0 {
		query.Set("showHidden", "true") // a name in the config counts more than the list in Google's app
	}
	found, err := all[calendarEntry](ctx, c.options, "https://"+calendarHost+"/calendar/v3/users/me/calendarList", query, 250)
	if err != nil {
		return nil, fmt.Errorf("reading the list of calendars: %w", err)
	}
	found = slices.DeleteFunc(found, func(e calendarEntry) bool { return e.Deleted })
	if len(c.names) == 0 {
		return found, nil
	}
	is := func(e calendarEntry, name string) bool { return e.Summary == name || e.SummaryOverride == name }
	missing := slices.DeleteFunc(slices.Clone(c.names), func(name string) bool {
		return slices.ContainsFunc(found, func(e calendarEntry) bool { return is(e, name) })
	})
	if len(missing) == len(c.names) {
		return nil, unknown("calendar", missing, found, calendarEntry.name)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	maps.DeleteFunc(c.missing, func(name string, _ bool) bool { return !slices.Contains(missing, name) })
	for _, name := range missing {
		if !c.missing[name] {
			c.missing[name] = true
			c.options.Log.Warn("a calendar of the config is not there; the others are shown", "error", unknown("calendar", []string{name}, found, calendarEntry.name))
		}
	}
	return slices.DeleteFunc(found, func(e calendarEntry) bool {
		return !slices.ContainsFunc(c.names, func(name string) bool { return is(e, name) })
	}), nil
}

func unknown[T any](what string, wanted []string, found []T, nameOf func(T) string) error {
	if len(found) == 0 {
		return fmt.Errorf("the account has no %s", what)
	}
	var names, has []string
	for _, name := range wanted {
		names = append(names, strconv.Quote(name))
	}
	for _, f := range found {
		has = append(has, strconv.Quote(nameOf(f)))
	}
	return fmt.Errorf("the account has no %s called %s; it has %s", what, strings.Join(names, " or "), strings.Join(has, ", "))
}

func (c *calendar) read(ctx context.Context, id string, from, to time.Time) ([]copied, error) {
	// Google places an all-day event in the calendar's own time zone, which may be a day away from the home's.
	entries, err := all[eventEntry](ctx, c.options, "https://"+calendarHost+"/calendar/v3/calendars/"+url.PathEscape(id)+"/events", url.Values{
		"singleEvents": {"true"},
		// What eventEntry holds. Descriptions and long lists of guests can fill megabytes.
		"fields":  {"nextPageToken,items(iCalUID,summary,status,start,end,attendees(self,responseStatus))"},
		"timeMin": {from.AddDate(0, 0, -1).UTC().Format(time.RFC3339)},
		"timeMax": {to.AddDate(0, 0, 1).UTC().Format(time.RFC3339)},
	}, 2500)
	if err != nil {
		return nil, err
	}
	var copies []copied
	for _, e := range entries {
		if e.Status == "cancelled" {
			continue // it may have no times
		}
		event, err := c.event(e)
		if err != nil {
			return nil, err
		}
		copies = append(copies, copied{event, occurrence{e.ICalUID, event.Start.Unix(), event.AllDay}, e.declined()})
	}
	return copies, nil
}

// judge decides whether the calendars that answered are enough. One that the account may not read must not hide the others,
// but any other failure may pass, and until then the events of that calendar are unknown, not gone.
func (c *calendar) judge(calendars []calendarEntry, failed []error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	bad := 0
	for i, err := range failed {
		if err == nil {
			delete(c.failed, calendars[i].ID)
			continue
		}
		bad++
		if !lasting(err) {
			return fmt.Errorf("reading events: %w", err)
		}
	}
	if bad > 0 && bad == len(failed) {
		return fmt.Errorf("reading events: %w", errors.Join(failed...))
	}
	for i, err := range failed {
		if e := calendars[i]; err != nil && !c.failed[e.ID] {
			c.failed[e.ID] = true
			c.options.Log.Warn("a calendar cannot be read; the others are shown", "calendar", e.name(), "error", err)
		}
	}
	return nil
}

// lasting reports a refusal of one calendar. Google may also answer 403 for a limit of the whole account.
func lasting(err error) bool {
	refused, ok := errors.AsType[*login.Refused](err)
	if !ok || refused.Status != http.StatusForbidden && refused.Status != http.StatusNotFound {
		return false
	}
	switch refused.Reason {
	case "rateLimitExceeded", "userRateLimitExceeded", "quotaExceeded":
		return false
	}
	return true
}

// occurrence tells the copies of one event apart from the other days of a repeated one.
type occurrence struct {
	uid    string
	start  int64
	allDay bool
}

type copied struct {
	home.Event
	key      occurrence
	declined bool
}

// merge joins the copies of an event. One that the owner declined goes, also where someone else's calendar holds it.
func merge(calendars []calendarEntry, copies [][]copied, from, to time.Time) []home.Event {
	seen := map[occurrence]bool{}
	for i, list := range copies {
		for _, e := range list {
			if e.declined && calendars[i].Primary {
				seen[e.key] = true
			}
		}
	}
	events := []home.Event{} // never nil, because nil says that there is no calendar
	for _, e := range slices.Concat(copies...) {
		inside := e.Start.Before(to) && (e.End.After(from) || !e.Start.Before(from))
		if e.declined || !inside || e.key.uid != "" && seen[e.key] {
			continue
		}
		seen[e.key] = true
		events = append(events, e.Event)
	}
	slices.SortStableFunc(events, func(a, b home.Event) int {
		first := 0
		if a.AllDay != b.AllDay {
			if first = 1; a.AllDay {
				first = -1
			}
		}
		return cmp.Or(a.Start.Compare(b.Start), first, a.End.Compare(b.End), strings.Compare(a.Title, b.Title))
	})
	return events
}

func (c *calendar) event(e eventEntry) (home.Event, error) {
	zone := c.options.Place.Zone
	out := home.Event{Title: e.Summary, AllDay: e.Start.Date != ""}
	read := func(m moment) (time.Time, error) {
		if out.AllDay {
			return date(m.Date, zone)
		}
		t, err := time.Parse(time.RFC3339, m.DateTime)
		return t.In(zone), err
	}
	var bad [2]error
	out.Start, bad[0] = read(e.Start)
	out.End, bad[1] = read(e.End)
	if err := errors.Join(bad[:]...); err != nil {
		return out, fmt.Errorf("the times of %q cannot be read: %w", e.Summary, err)
	}
	return out, nil
}
