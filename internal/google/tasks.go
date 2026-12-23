package google

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/login"
)

const (
	tasksPoll   = 2 * time.Minute
	tasksAPI    = "https://" + tasksHost + "/tasks/v1"
	rereads     = 4 // after a command, until the list shows it
	rereadPause = 500 * time.Millisecond
)

// Run publishes the list at each poll and after each command.
func (t *tasks) Run(ctx context.Context, s home.Session) error {
	address, err := t.find(ctx)
	if err != nil {
		return err
	}
	next := time.NewTimer(0)
	defer next.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-next.C:
			list, err := t.read(ctx, address)
			if err != nil {
				return err
			}
			s.Publish(home.State{Tasks: list})
		case c := <-s.Commands:
			err := t.do(ctx, address, c.Change, s.Publish)
			c.Done(err)
			if ctx.Err() != nil || errors.Is(err, home.ErrSignIn) {
				return err
			}
			if err != nil {
				next.Reset(0) // shows whether only the command failed, or the service is gone
				continue
			}
		}
		next.Reset(tasksPoll)
	}
}

// find gives the address of the tasks of the chosen list.
func (t *tasks) find(ctx context.Context) (string, error) {
	type entry struct{ ID, Title string }
	lists, err := all[entry](ctx, t.options, tasksAPI+"/users/@me/lists", url.Values{}, 1000)
	if err != nil {
		return "", fmt.Errorf("reading the task lists: %w", err)
	}
	i := slices.IndexFunc(lists, func(l entry) bool { return t.list == "" || l.Title == t.list })
	if i < 0 {
		return "", unknown("task list", []string{t.list}, lists, func(l entry) string { return l.Title })
	}
	return tasksAPI + "/lists/" + url.PathEscape(lists[i].ID) + "/tasks", nil
}

type taskEntry struct {
	ID, Title, Parent, Position, Status, Due string
	Completed                                time.Time
	Deleted                                  bool
}

func (e taskEntry) done() bool { return e.Status == "completed" }

func (t *tasks) read(ctx context.Context, address string) ([]home.Task, error) {
	today := home.Midnight(time.Now(), t.options.Place.Zone, 0)
	// Two questions, because one for everything would bring every task ever ticked.
	open, err := all[taskEntry](ctx, t.options, address, url.Values{"showCompleted": {"false"}, "showAssigned": {"true"}}, 100)
	if err != nil {
		return nil, fmt.Errorf("reading the tasks: %w", err)
	}
	ticked, err := all[taskEntry](ctx, t.options, address, url.Values{
		"showCompleted": {"true"}, "showAssigned": {"true"},
		"showHidden":   {"true"}, // else the ones ticked in Google's own apps are missing
		"completedMin": {today.UTC().Format(time.RFC3339)},
	}, 100)
	if err != nil {
		return nil, fmt.Errorf("reading the ticked tasks: %w", err)
	}

	byID := map[string]taskEntry{}
	for _, e := range slices.Concat(open, ticked) {
		if !e.Deleted && (!e.done() || !e.Completed.Before(today)) {
			byID[e.ID] = e
		}
	}
	type placed struct {
		place []string
		task  home.Task
	}
	var found []placed
	for id, e := range byID {
		task := home.Task{ID: id, Title: e.Title, Done: e.done()}
		if e.Due != "" {
			// Google writes midnight UTC but means only the date, so it is not converted.
			day, _, _ := strings.Cut(e.Due, "T")
			if task.Due, err = date(day, t.options.Place.Zone); err != nil {
				return nil, fmt.Errorf("the date of %q cannot be read: %w", e.Title, err)
			}
		}
		place := []string{e.Position, id}
		if above, ok := byID[e.Parent]; ok {
			place = []string{above.Position, above.ID, e.Position, id} // a position counts only below the same task
		}
		found = append(found, placed{place, task})
	}
	slices.SortFunc(found, func(a, b placed) int { return slices.Compare(a.place, b.place) })
	list := make([]home.Task, len(found)) // never nil, because nil says that there is no list
	for i, f := range found {
		list[i] = f.task
	}
	return list, nil
}

func (t *tasks) do(ctx context.Context, address string, change home.Change, publish func(home.State)) error {
	var shows func(home.Task) bool
	switch {
	case change.Done != nil:
		want := *change.Done
		body := map[string]any{"status": "completed"}
		if !want.Done {
			body = map[string]any{"status": "needsAction", "completed": nil}
		}
		if err := call(ctx, t.options, login.Call{Method: http.MethodPatch, Address: address + "/" + url.PathEscape(want.ID), JSON: body}, nil); err != nil {
			return fmt.Errorf("changing a task: %w", err)
		}
		shows = func(task home.Task) bool { return task.ID == want.ID && task.Done == want.Done }
	case change.Add != nil:
		var made taskEntry
		body := map[string]any{"title": strings.TrimSpace(*change.Add)}
		if err := call(ctx, t.options, login.Call{Method: http.MethodPost, Address: address, JSON: body}, &made); err != nil {
			return fmt.Errorf("adding a task: %w", err)
		}
		shows = func(task home.Task) bool { return task.ID == made.ID }
	default:
		return errors.New("a task list takes no such change")
	}
	for i := 1; ; i++ {
		list, err := t.read(ctx, address)
		if err != nil {
			return err
		}
		shown := slices.ContainsFunc(list, shows)
		if shown || i == rereads {
			publish(home.State{Tasks: list})
			if !shown {
				return errors.New("the list does not show the change")
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(rereadPause):
		}
	}
}
