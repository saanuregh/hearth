// Package google reads Google Calendar and keeps a Google Tasks list.
package google

import (
	"errors"
	"fmt"
	"net/url"
	"sync"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/login"
)

// SignIn is Google's sign-in, for both kinds. Without offline access and a new consent it gives no refresh token.
var SignIn = login.Provider{
	ID: "google", Title: "Google", NeedsSecret: true,
	AuthURL: "https://accounts.google.com/o/oauth2/v2/auth", TokenURL: "https://oauth2.googleapis.com/token",
	Scopes: []string{
		"https://www.googleapis.com/auth/calendar.calendarlist.readonly",
		"https://www.googleapis.com/auth/calendar.events.readonly",
		"https://www.googleapis.com/auth/tasks",
	},
	Params: url.Values{"access_type": {"offline"}, "prompt": {"consent"}},
	Hosts:  []string{calendarHost, tasksHost},
}

// Calendar shows events, and Tasks one task list.
var (
	Calendar = home.Kind{Name: "google-calendar", Title: "Calendar", Account: "google", Online: true, New: newCalendar}
	Tasks    = home.Kind{Name: "google-tasks", Title: "Tasks", Account: "google", Online: true, New: newTasks}
)

func newCalendar(o home.Options) (home.Driver, error) {
	var s struct {
		Calendars any // "all" or a list of names
	}
	if err := o.Decode(&s); err != nil {
		return nil, err
	}
	c := &calendar{options: o, failed: map[string]bool{}, missing: map[string]bool{}}
	switch v := s.Calendars.(type) {
	case nil:
	case string:
		if v != "all" {
			return nil, fmt.Errorf(`calendars must be "all" or a list of names, not %q`, v)
		}
	case []any:
		for _, n := range v {
			name, ok := n.(string)
			if !ok || name == "" {
				return nil, fmt.Errorf("calendars: %v is not a name", n)
			}
			c.names = append(c.names, name)
		}
		if len(c.names) == 0 {
			return nil, errors.New(`calendars is empty; leave it out or use "all"`)
		}
	default:
		return nil, errors.New(`calendars must be "all" or a list of names`)
	}
	return c, nil
}

func newTasks(o home.Options) (home.Driver, error) {
	var s struct {
		List string // its name; "" is the account's first list
	}
	if err := o.Decode(&s); err != nil {
		return nil, err
	}
	return &tasks{options: o, list: s.List}, nil
}

type calendar struct {
	options home.Options
	names   []string // empty is all

	mu      sync.Mutex
	failed  map[string]bool // calendars that could not be read, by id, so that each is logged once
	missing map[string]bool // names that no calendar has, for the same reason
}

func (c *calendar) Caps() home.Caps { return home.Caps{Class: home.Other, Agenda: true} }

type tasks struct {
	options home.Options
	list    string
}

func (t *tasks) Caps() home.Caps { return home.Caps{Class: home.Other, Tasks: true} }
