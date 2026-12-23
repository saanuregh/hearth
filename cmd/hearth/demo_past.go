package main

import (
	"errors"
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/saanuregh/hearth/internal/config"
	"github.com/saanuregh/hearth/internal/history"
	"github.com/saanuregh/hearth/internal/home"
)

const (
	pastDays = 430 // more than a year, so that a year can be compared
	fineDays = 40  // the newest ones, with a value every few minutes
)

// writePast invents what the home did until now.
func writePast(folder string, c *config.Config, now time.Time) error {
	now = now.In(c.House.Zone)
	const writers = 4
	var all sync.WaitGroup
	failed := make([]error, writers)
	for w := range writers {
		all.Go(func() {
			var days []time.Time
			for back := w; back < pastDays; back += writers {
				days = append(days, home.Midnight(now, c.House.Zone, -back))
			}
			failed[w] = history.Invent(folder, days, now, func(day time.Time) []history.Invented {
				step := time.Hour
				if now.Sub(day) < fineDays*24*time.Hour {
					step = 10 * time.Minute
				}
				return pastDay(c, day, min(24*time.Hour, now.Sub(day)), step)
			})
		})
	}
	all.Wait()
	return errors.Join(failed...)
}

// pastDay invents one day. The same day is always the same.
func pastDay(c *config.Config, day time.Time, length, step time.Duration) (all []history.Invented) {
	n := float64(day.Unix() / 86400)
	season := math.Sin((float64(day.YearDay()) - 110) * 2 * math.Pi / 365)
	used := map[string]float64{}
	for after := time.Duration(0); after < length; after += step {
		at, hour := day.Add(after), after.Hours()
		sun := math.Sin((hour - 9) * math.Pi / 12)
		swing := 0.3*math.Sin(hour*1.7+n) + 0.4*math.Sin(n*1.3)
		word := func(id, fact, value string) {
			all = append(all, history.Invented{At: at, Name: id + "." + fact, Value: value})
		}
		add := func(id, fact string, value float64) {
			word(id, fact, strconv.FormatFloat(value, 'f', home.Quantities[home.Quantity(fact)].Decimals, 64))
		}
		awake := hour >= 9.5+swing && hour < 22.5+swing
		for i := range c.Things {
			t := &c.Things[i]
			switch {
			case t.Caps.Metered():
				watts := usualWatts[t.ID]
				if watts > 200 { // a PC, which sleeps at night
					if watts *= 0.8 + 0.1*swing + 0.05*math.Sin(hour*9); !awake {
						watts = 3
					}
				}
				add(t.ID, string(home.Power), watts)
				add(t.ID, string(home.EnergyUsed), used[t.ID])
				used[t.ID] += watts * step.Hours() / 1000
				word(t.ID, home.FactOn, "1")
			case t.Caps.Class == home.Light:
				lit := hour >= 18+swing && hour < 23+swing || hour >= 7+swing && hour < 8+swing
				if !lit {
					word(t.ID, home.FactOn, "0")
					continue
				}
				word(t.ID, home.FactOn, "1")
				word(t.ID, home.FactLevel, strconv.Itoa(int(60-20*sun)))
				word(t.ID, home.FactColor, home.Color{White: true, Warmth: 0.2 + 0.2*max(0, sun)}.String())
			case t.Caps.Forecast:
				add(t.ID, string(home.Temperature), 24+4*season+4*sun+2*swing)
			default:
				for _, q := range t.Caps.Readings {
					switch q {
					case home.Temperature:
						add(t.ID, string(q), 25.5+2*season+0.8*sun+swing)
					case home.Humidity:
						add(t.ID, string(q), 58+6*season-5*sun+4*swing)
					case home.PM25:
						add(t.ID, string(q), max(1, 8-4*season+3*sun+4*swing))
					}
				}
			}
		}
	}
	return all
}
