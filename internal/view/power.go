package view

import (
	"math"
	"strings"

	"github.com/saanuregh/hearth/internal/home"
)

func (b *builder) power() Power {
	p := Power{Today: b.total(b.s.Energy.Today), Month: b.total(b.s.Energy.Month)}
	var sum float64
	p.Now, sum = b.watts()
	p.Large = sum >= 999.5 || strings.Contains(p.Now, "+")
	if since := b.s.Energy.Since.In(b.zone); !b.s.Energy.Since.IsZero() && since.Year() == b.now.Year() && since.Month() == b.now.Month() {
		p.Since = "since " + since.Format("2 Jan")
	}

	for _, id := range b.screen.Plugs {
		t := b.s.Thing(id)
		if t == nil {
			continue
		}
		plug := Plug{ID: id, Name: b.called(t), Locked: t.Locked, Confirm: t.Confirm, On: t.On(), Dead: !answers(t), Opens: chartOf(t)}
		watts, metered := value(t, home.Power)
		share := 0
		switch {
		case plug.Dead:
			plug.Energy = capital(silence(t))
		case !t.Known:
			plug.Energy = unknown
		case !plug.On && t.Caps.Metered() && !t.Private && b.s.Energy.Today.Plugs[id] > 0:
			plug.Energy = "Off, " + energy(b.s.Energy.Today.Plugs[id]) + " kWh today"
		case !plug.On:
			plug.Energy = "Off"
		case t.Caps.Metered() && !t.Private:
			plug.Energy = energy(b.s.Energy.Today.Plugs[id]) + " today, " + energy(b.s.Energy.Month.Plugs[id]) + " month"
		default:
			plug.Energy = "On"
		}
		if metered {
			plug.Watts, share = b.reading(home.Power, watts), int(math.Round(watts))
		}
		if !t.FailedAt.IsZero() && !plug.Dead {
			plug.Warn = "Still " + onOff(plug.On)
		}
		p.Plugs, p.Shares = append(p.Plugs, plug), append(p.Shares, share)
	}
	return p
}

// total marks a sum that misses something with a plus.
func (b *builder) total(u home.Usage) string {
	if u.Plugs == nil {
		return unknown
	}
	if u.Gap {
		return energy(u.Total()) + "+"
	}
	return energy(u.Total())
}
