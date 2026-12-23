package fake

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Calendar is one calendar of the Google account.
type Calendar struct {
	ID, Name string
	Renamed  string // the name the owner gave it in their own list, if any
	Primary  bool
	Broken   bool           // it is listed, but its events cannot be read
	Busy     bool           // its events give a failure that passes
	Zone     *time.Location // in which its all-day events begin; nil is the home's
	Events   []Event
}

// Event is one event. An all-day one starts and ends at midnight, and the end is not part of it.
type Event struct {
	UID        string // the same in every calendar that holds the event; made from the title and start when empty
	Title      string
	Notes      string
	Start, End time.Time
	AllDay     bool
	Declined   bool
}

func defaultCalendars(now time.Time) []Calendar {
	on := func(day, hour, minute int) time.Time {
		return time.Date(now.Year(), now.Month(), day, hour, minute, 0, 0, now.Location())
	}
	last := on(1, 0, 0).AddDate(0, 1, -1).Day()
	rent := min(30, last)
	return []Calendar{
		{ID: "home@example.com", Name: "Home", Primary: true, Events: []Event{
			{Title: "Dinner", Start: on(now.Day(), 20, 30), End: on(now.Day(), 22, 0)},
			{Title: "Dentist", Start: on(now.Day()+1, 9, 0), End: on(now.Day()+1, 10, 0)},
			{Title: "Year end party", Start: on(last, 20, 0), End: on(last, 23, 30)},
		}},
		{ID: "bills@example.com", Name: "Bills", Events: []Event{
			{Title: "Rent due", Start: on(rent, 0, 0), End: on(rent+1, 0, 0), AllDay: true},
		}},
	}
}

// SetCalendars replaces every calendar.
func (s *Services) SetCalendars(all ...Calendar) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calendar = all
}

// Calendars are the present ones, to change a part of them.
func (s *Services) Calendars() []Calendar {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := slices.Clone(s.calendar)
	for i := range all {
		all[i].Events = slices.Clone(all[i].Events)
	}
	return all
}

func (s *Services) answerCalendar(r request) *http.Response {
	parts := r.parts()
	missing := apiError(Google, http.StatusNotFound, "notFound", "Not Found")
	if r.Method != http.MethodGet || len(parts) != 5 || parts[0] != "calendar" || parts[1] != "v3" {
		return missing
	}
	if parts[2] == "users" && parts[3] == "me" && parts[4] == "calendarList" {
		page, next := pageOf(s, r, s.calendar, 100, 250)
		items := []object{}
		for _, c := range page {
			item := object{"kind": "calendar#calendarListEntry", "id": c.ID, "summary": c.Name, "accessRole": "owner"}
			if c.Renamed != "" {
				item["summaryOverride"] = c.Renamed
			}
			if c.Primary {
				item["primary"] = true
			}
			items = append(items, item)
		}
		return reply(http.StatusOK, listing("calendar#calendarList", items, next))
	}
	i := slices.IndexFunc(s.calendar, func(c Calendar) bool { return c.ID == unescape(parts[3]) })
	if parts[2] != "calendars" || parts[4] != "events" || i < 0 {
		return missing
	}
	if s.calendar[i].Broken {
		return apiError(Google, http.StatusForbidden, "forbidden", "Forbidden")
	}
	if s.calendar[i].Busy {
		return apiError(Google, http.StatusInternalServerError, "backendError", "Backend Error")
	}
	return s.events(r, s.calendar[i])
}

func listing(kind string, items []object, next string) object {
	out := object{"kind": kind, "items": items}
	if next != "" {
		out["nextPageToken"] = next
	}
	return out
}

func (s *Services) events(r request, c Calendar) *http.Response {
	bad := func(text string) *http.Response { return apiError(Google, http.StatusBadRequest, "badRequest", text) }
	from, err := bound(r, "timeMin")
	if err != nil {
		return bad(err.Error())
	}
	to, err := bound(r, "timeMax")
	if err != nil {
		return bad(err.Error())
	}
	if !from.IsZero() && !to.IsZero() && !to.After(from) {
		return apiError(Google, http.StatusBadRequest, "timeRangeEmpty", "The specified time range is empty.")
	}
	if r.query.Get("orderBy") == "startTime" && r.query.Get("singleEvents") != "true" {
		return bad("The requested ordering is not available for the particular query.")
	}
	items := []object{}
	for _, e := range c.Events {
		start, end := e.Start, e.End
		if e.AllDay && c.Zone != nil {
			start = time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, c.Zone)
			end = time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, c.Zone)
		}
		if !from.IsZero() && !end.After(from) || !to.IsZero() && !start.Before(to) {
			continue
		}
		uid := e.UID
		if uid == "" {
			uid = fmt.Sprintf("%x@example.com", e.Title+e.Start.UTC().Format("20060102T1504"))
		}
		item := object{"kind": "calendar#event", "id": fmt.Sprintf("%x", uid+c.ID), "iCalUID": uid, "status": "confirmed", "summary": e.Title}
		if e.AllDay {
			item["start"], item["end"] = object{"date": e.Start.Format(time.DateOnly)}, object{"date": e.End.Format(time.DateOnly)}
		} else {
			item["start"], item["end"] = object{"dateTime": e.Start.Format(time.RFC3339)}, object{"dateTime": e.End.Format(time.RFC3339)}
		}
		if e.Declined {
			item["attendees"] = []object{{"email": "guest@example.com", "responseStatus": "accepted"}, {"email": c.ID, "self": true, "responseStatus": "declined"}}
		}
		if e.Notes != "" {
			item["description"] = e.Notes
		}
		items = append(items, partly(r, item))
	}
	page, next := pageOf(s, r, items, 250, 2500)
	return reply(http.StatusOK, partly(r, listing("calendar#events", page, next)))
}

// partly leaves out what the parameter fields does not name.
func partly(r request, all object) object {
	named := strings.FieldsFunc(r.query.Get("fields"), func(c rune) bool { return !unicode.IsLetter(c) })
	if len(named) > 0 {
		maps.DeleteFunc(all, func(name string, _ any) bool { return !slices.Contains(named, name) })
	}
	return all
}

func bound(r request, name string) (time.Time, error) {
	text := r.query.Get(name)
	if text == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return t, fmt.Errorf("%s must be an RFC3339 timestamp with a time zone offset", name)
	}
	return t, nil
}

// TaskList is one list of Google Tasks, in the owner's order.
type TaskList struct {
	ID, Name string
	Tasks    []Task
}

// Task is one task.
type Task struct {
	ID, Title string
	Parent    string    // the id of the task above it, if any
	Due       time.Time // only its date counts
	Done      time.Time // when it was ticked; zero is open
	Hidden    bool      // ticked in Google's own app
}

func defaultTasks() []TaskList {
	return []TaskList{{ID: "list-1", Name: "My Tasks", Tasks: []Task{{ID: "task-1", Title: "Buy a purifier filter"}}}}
}

// SetTaskLists replaces every list.
func (s *Services) SetTaskLists(all ...TaskList) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lists = all
}

func (s *Services) answerTasks(r request) *http.Response {
	parts := r.parts()
	missing := apiError(Google, http.StatusNotFound, "notFound", "Task not found.")
	if len(parts) < 5 || parts[0] != "tasks" || parts[1] != "v1" {
		return missing
	}
	if r.Method == http.MethodGet && parts[2] == "users" && parts[3] == "@me" && parts[4] == "lists" {
		page, next := pageOf(s, r, s.lists, 1000, 1000)
		items := []object{}
		for _, l := range page {
			items = append(items, object{"kind": "tasks#taskList", "id": l.ID, "title": l.Name})
		}
		return reply(http.StatusOK, listing("tasks#taskLists", items, next))
	}
	i := slices.IndexFunc(s.lists, func(l TaskList) bool { return l.ID == unescape(parts[3]) })
	if parts[2] != "lists" || parts[4] != "tasks" || i < 0 {
		return missing
	}
	list := &s.lists[i]
	switch {
	case r.Method == http.MethodGet && len(parts) == 5:
		return s.tasks(r, *list)
	case r.Method == http.MethodPost && len(parts) == 5:
		var in struct{ Title string }
		if json.Unmarshal(r.body, &in) != nil {
			return apiError(Google, http.StatusBadRequest, "parseError", "Parse Error")
		}
		s.added++
		list.Tasks = slices.Insert(slices.Clone(list.Tasks), 0, Task{ID: fmt.Sprintf("added-%d", s.added), Title: in.Title})
		return reply(http.StatusOK, taskJSON(list.Tasks[0], 0))
	case r.Method == http.MethodPatch && len(parts) == 6:
		n := slices.IndexFunc(list.Tasks, func(t Task) bool { return t.ID == unescape(parts[5]) })
		if n < 0 {
			return missing
		}
		var in struct{ Title, Status *string }
		if json.Unmarshal(r.body, &in) != nil {
			return apiError(Google, http.StatusBadRequest, "parseError", "Parse Error")
		}
		list.Tasks = slices.Clone(list.Tasks)
		t := &list.Tasks[n]
		if in.Title != nil {
			t.Title = *in.Title
		}
		if in.Status != nil {
			switch *in.Status {
			case "completed":
				if t.Done.IsZero() {
					t.Done = s.now()
				}
			case "needsAction":
				t.Done, t.Hidden = time.Time{}, false
			default:
				return apiError(Google, http.StatusBadRequest, "invalid", "Invalid Value")
			}
		}
		return reply(http.StatusOK, taskJSON(*t, n))
	}
	return missing
}

func (s *Services) tasks(r request, list TaskList) *http.Response {
	since, err := bound(r, "completedMin")
	if err != nil {
		return apiError(Google, http.StatusBadRequest, "invalid", err.Error())
	}
	items := []object{}
	for n, t := range list.Tasks {
		done := !t.Done.IsZero()
		if done && r.query.Get("showCompleted") == "false" || t.Hidden && r.query.Get("showHidden") != "true" ||
			!since.IsZero() && (!done || t.Done.Before(since)) {
			continue
		}
		items = append(items, taskJSON(t, n))
	}
	page, next := pageOf(s, r, items, 20, 100)
	return reply(http.StatusOK, listing("tasks#tasks", page, next))
}

func taskJSON(t Task, place int) object {
	out := object{"kind": "tasks#task", "id": t.ID, "title": t.Title, "position": fmt.Sprintf("%020d", place), "status": "needsAction"}
	if t.Parent != "" {
		out["parent"] = t.Parent
	}
	if !t.Due.IsZero() {
		out["due"] = t.Due.Format(time.DateOnly) + "T00:00:00.000Z"
	}
	if !t.Done.IsZero() {
		out["status"], out["completed"] = "completed", t.Done.UTC().Format("2006-01-02T15:04:05.000Z")
	}
	if t.Hidden {
		out["hidden"] = true
	}
	return out
}
