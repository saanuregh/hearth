package home

import (
	"testing"
	"time"
)

func TestMidnight(t *testing.T) {
	for _, c := range []struct {
		zone, at string
		days     int
		want     string
	}{
		{"Europe/Berlin", "2026-12-23T23:30:00+01:00", 0, "2026-12-23T00:00:00+01:00"},
		{"Europe/Berlin", "2026-12-23T23:30:00Z", 0, "2026-12-24T00:00:00+01:00"}, // already tomorrow there
		{"Europe/Berlin", "2026-12-31T12:00:00+01:00", 1, "2027-01-01T00:00:00+01:00"},
		{"America/Santiago", "2026-09-06T12:00:00-03:00", 0, "2026-09-06T01:00:00-03:00"}, // no midnight that day
		{"America/Santiago", "2026-09-05T12:00:00-04:00", 1, "2026-09-06T01:00:00-03:00"},
	} {
		zone, err := time.LoadLocation(c.zone)
		if err != nil {
			t.Fatal(err)
		}
		at, err := time.Parse(time.RFC3339, c.at)
		if err != nil {
			t.Fatal(err)
		}
		if got := Midnight(at, zone, c.days).Format(time.RFC3339); got != c.want {
			t.Errorf("%s, %s, %d days on: %s, want %s", c.zone, c.at, c.days, got, c.want)
		}
	}
}
