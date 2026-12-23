// Package miio speaks to Xiaomi devices over the local network.
package miio

import (
	"errors"
	"fmt"
	"net/netip"

	"github.com/saanuregh/hearth/internal/home"
)

// Purifier is the Xiaomi Smart Air Purifier 4.
var Purifier = home.Kind{Name: "xiaomi-purifier", Title: "Purifier", Secret: true, New: newPurifier}

type settings struct {
	Address string // on the local network
}

func newPurifier(o home.Options) (home.Driver, error) {
	var s settings
	wrong := []error{o.Decode(&s)}
	if _, err := netip.ParseAddr(s.Address); err != nil {
		wrong = append(wrong, fmt.Errorf("address %q is not an IP address", s.Address))
	}
	if err := errors.Join(wrong...); err != nil {
		return nil, err
	}
	return &driver{settings: s, options: o, dial: dialUDP}, nil
}

type driver struct {
	settings settings
	options  home.Options
	dial     dialer
}

func (d *driver) Caps() home.Caps {
	return home.Caps{
		Class: home.Other, Switch: true, Modes: []home.Mode{quiet, auto, fast},
		Readings: []home.Quantity{home.Temperature, home.Humidity, home.PM25, home.Filter, home.FanSpeed},
	}
}
