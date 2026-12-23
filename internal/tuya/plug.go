package tuya

import (
	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/tuya/wire"
)

// The data points of a plug.
const (
	pointSwitch  = 1
	pointCurrent = 18
	pointPower   = 19
	pointVoltage = 20
)

// meters says what each data point measures, and how many of its steps make one unit.
var meters = []struct {
	point    int
	quantity home.Quantity
	steps    float64
}{
	{pointPower, home.Power, 10},
	{pointCurrent, home.Current, 1000},
	{pointVoltage, home.Voltage, 10},
}

// socket is a switched socket, some with a meter.
type socket struct{ meter bool }

func (s socket) Caps() home.Caps {
	caps := home.Caps{Class: home.Plug, Switch: true}
	if s.meter {
		for _, m := range meters {
			caps.Readings = append(caps.Readings, m.quantity)
		}
	}
	return caps
}

func (s socket) points() []int { return append([]int{pointSwitch}, s.refresh()...) }

func (s socket) refresh() []int {
	if !s.meter {
		return nil
	}
	return []int{pointCurrent, pointPower, pointVoltage}
}

func (s socket) state(now wire.Points) home.State {
	var state home.State
	if on, ok := wire.As[bool](now, pointSwitch); ok {
		state.On = &on
	}
	if !s.meter {
		return state
	}
	state.Readings = map[home.Quantity]float64{}
	for _, m := range meters {
		if steps, ok := wire.As[int](now, m.point); ok {
			state.Readings[m.quantity] = float64(steps) / m.steps
		}
	}
	return state
}

func (s socket) command(ask home.Settings, now wire.Points) (wire.Points, error) {
	if len(s.unmet(ask, now)) == 0 {
		return nil, nil
	}
	return wire.Points{pointSwitch: wire.Of(*ask.On)}, nil
}

func (s socket) unmet(ask home.Settings, now wire.Points) []string {
	return unmetSwitch(ask, s.state(now).Settings)
}

func unmetSwitch(ask, seen home.Settings) []string {
	switch {
	case ask.On == nil || seen.On != nil && *seen.On == *ask.On:
		return nil
	case seen.On == nil:
		return []string{"nothing about its switch"}
	case *seen.On:
		return []string{"on"}
	}
	return []string{"off"}
}
