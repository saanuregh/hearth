package home

import "time"

// Midnight is the first moment of a day at home, counted in days from the day of a moment. Where the clocks change at
// midnight, time.Date may answer with a moment of the day before.
func Midnight(at time.Time, zone *time.Location, days int) time.Time {
	y, m, d := at.In(zone).Date()
	day := time.Date(y, m, d+days, 12, 0, 0, 0, zone).Day()
	first := time.Date(y, m, d+days, 0, 0, 0, 0, zone)
	for first.Day() != day {
		first = first.Add(30 * time.Minute)
	}
	return first
}
