package miio

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

const (
	quiet home.Mode = "quiet"
	auto  home.Mode = "auto"
	fast  home.Mode = "fast"
)

const (
	pollEvery  = 10 * time.Second
	topSpeed   = 2300 // rpm
	readsAgain = 2    // after a change that does not show at once
	readAgain  = 500 * time.Millisecond
	readWithin = 3 * time.Second // of the change; the hub gives up after 5 seconds
)

// The values of the property mode, and the fan level that makes the manual mode fast.
const (
	modeAuto   = 0
	modeSleep  = 1
	modeManual = 3
	fastLevel  = 3
)

var polled = []property{power, fault, mode, fanLevel, humidity, pm25, temperature, filterLife, motorSpeed, filterDoor}

var readings = map[property]home.Quantity{
	temperature: home.Temperature, humidity: home.Humidity, pm25: home.PM25, filterLife: home.Filter,
}

// Run polls the purifier and carries out commands between two polls.
func (d *driver) Run(ctx context.Context, s home.Session) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c, err := connect(ctx, d.dial, d.settings.Address, d.options.Key)
	if err != nil {
		return err
	}
	if _, err := c.report(ctx, s.Publish); err != nil {
		return err
	}
	poll := time.NewTicker(pollEvery)
	defer poll.Stop()
	for {
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-poll.C:
			_, err = c.report(ctx, s.Publish)
		case command := <-s.Commands:
			err = c.change(ctx, command.Change.Settings.Implied(), s.Publish)
			command.Done(err)
			poll.Reset(pollEvery)
			if _, kept := errors.AsType[*notTaken](err); kept {
				err = nil // the connection is fine
			}
		}
		if err != nil {
			return err
		}
	}
}

// report reads the purifier and publishes what it says.
func (c *conn) report(ctx context.Context, publish func(home.State)) (home.State, error) {
	values, err := c.get(ctx, polled)
	if err != nil {
		return home.State{}, err
	}
	state, err := stateOf(values)
	if err != nil {
		return home.State{}, err
	}
	publish(state)
	return state, nil
}

// notTaken is a change the purifier did not make, although it can be reached.
type notTaken struct{ reason error }

func (n *notTaken) Error() string {
	if n.reason == nil {
		return "the purifier did not take the change"
	}
	return "the purifier did not take the change: " + n.reason.Error()
}

func (n *notTaken) Unwrap() error { return n.reason }

// change sets and reads back. What the purifier then reports decides, not its answer to the request.
func (c *conn) change(ctx context.Context, want home.Settings, publish func(home.State)) error {
	began := time.Now()
	rejected, err := c.set(ctx, request(want))
	if _, refused := errors.AsType[*refusal](err); refused {
		return &notTaken{err}
	}
	if err != nil {
		return err
	}
	for again := 0; ; again++ {
		state, err := c.report(ctx, publish)
		if err != nil {
			return err
		}
		if (want.On == nil || *want.On == *state.On) && (want.Mode == nil || *want.Mode == *state.Mode) {
			return nil
		}
		if rejected != nil || again == readsAgain || time.Since(began)+readAgain > readWithin {
			return &notTaken{rejected}
		}
		select {
		case <-time.After(readAgain):
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
}

// request is what to set, power first, because a purifier that is off may ignore a mode.
func request(want home.Settings) []setting {
	var all []setting
	if want.On != nil {
		all = append(all, setting{power, *want.On})
	}
	if want.Mode != nil {
		switch *want.Mode {
		case quiet:
			all = append(all, setting{mode, modeSleep})
		case auto:
			all = append(all, setting{mode, modeAuto})
		case fast:
			all = append(all, setting{mode, modeManual}, setting{fanLevel, fastLevel})
		}
	}
	return all
}

func stateOf(values map[property]any) (home.State, error) {
	on, known := values[power].(bool)
	if !known {
		return home.State{}, fmt.Errorf("the purifier did not say whether it is on (property %v)", power)
	}
	number, known := values[mode].(float64)
	if !known {
		return home.State{}, fmt.Errorf("the purifier did not say its mode (property %v)", mode)
	}
	state := home.State{
		Settings: home.Settings{On: &on, Mode: new(modeOf(number, values[fanLevel]))},
		Readings: map[home.Quantity]float64{},
		Fault:    faultOf(values),
	}
	for p, quantity := range readings {
		if v, known := values[p].(float64); known {
			state.Readings[quantity] = v
		}
	}
	if rpm, known := values[motorSpeed].(float64); known {
		state.Readings[home.FanSpeed] = min(100, rpm*100/topSpeed)
	}
	return state, nil
}

func modeOf(number float64, level any) home.Mode {
	switch {
	case number == modeSleep:
		return quiet
	case number == modeAuto:
		return auto
	case number == modeManual && level == float64(fastLevel):
		return fast
	}
	return ""
}

func faultOf(values map[property]any) string {
	if values[filterDoor] == true {
		return "filter door is open"
	}
	switch values[fault] {
	case 1.0, 2.0, 3.0:
		return "sensor fault"
	case 4.0:
		return "no filter"
	}
	return ""
}
