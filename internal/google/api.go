package google

import (
	"context"
	"net/url"
	"strconv"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/login"
)

const (
	calendarHost = "www.googleapis.com"
	tasksHost    = "tasks.googleapis.com"
)

func call(ctx context.Context, o home.Options, c login.Call, into any) error {
	_, err := c.Do(ctx, o.HTTP, into)
	return err
}

// all reads every page of a list.
func all[T any](ctx context.Context, o home.Options, address string, query url.Values, size int) ([]T, error) {
	query.Set("maxResults", strconv.Itoa(size))
	var items []T
	for {
		var page struct {
			Items         []T
			NextPageToken string
		}
		if err := call(ctx, o, login.Call{Address: address, Query: query}, &page); err != nil {
			return nil, err
		}
		items = append(items, page.Items...)
		if page.NextPageToken == "" || page.NextPageToken == query.Get("pageToken") {
			return items, nil
		}
		query.Set("pageToken", page.NextPageToken)
	}
}

// date is the midnight at home of a day such as "2026-12-24".
func date(text string, zone *time.Location) (time.Time, error) {
	day, err := time.ParseInLocation(time.DateOnly+" 15", text+" 12", zone)
	if err != nil {
		return time.Time{}, err
	}
	return home.Midnight(day, zone, 0), nil
}
