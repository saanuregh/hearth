package history

import (
	"fmt"
	"time"
)

// Export gives every change as a moment, a name and a value, which is empty while nothing is known. from and to are days
// such as "2026-12-23"; "" is no limit. It keeps the times as they were written, so it needs no time zone.
func (s *Store) Export(from, to string, want func(name string) bool, write func([]string) error) error {
	days, err := s.days()
	if err != nil {
		return err
	}
	for _, day := range days {
		if day < from || to != "" && day > to {
			continue
		}
		l, err := s.read(day, want)
		if err != nil {
			return fmt.Errorf("the day %s: %w", day, err)
		}
		for _, name := range l.sorted() {
			var failed error
			zone := s.zone
			l.each(name, func(at int64, e *entry) {
				row := []string{"", name, ""}
				switch {
				case failed != nil || e != nil && l.dropped(*e):
					return
				case e == nil:
					row[0] = time.Unix(at, 0).In(zone).Format(stamp)
				default:
					row[0] = string(l.text[e.from:][:len(stamp)])
					if value := string(l.text[e.value:e.end]); value != unknown {
						row[2] = value
					}
					if t, err := time.Parse(stamp, row[0]); err == nil {
						zone = t.Location()
					}
				}
				failed = write(row)
			})
			if failed != nil {
				return failed
			}
		}
	}
	return nil
}
