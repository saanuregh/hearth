// Package weather reads forecasts from Pirate Weather.
package weather

import "github.com/saanuregh/hearth/internal/home"

// PirateWeather is https://pirateweather.net.
var PirateWeather = home.Kind{Name: "pirate-weather", Title: "Weather", Secret: true, Online: true, New: newDriver}

func newDriver(o home.Options) (home.Driver, error) {
	if err := o.Decode(&struct{}{}); err != nil {
		return nil, err
	}
	return &driver{options: o}, nil
}

type driver struct {
	options home.Options
	unknown string // the last icon that has no meaning here, so that it is logged once
}

func (d *driver) Caps() home.Caps { return home.Caps{Class: home.Other, Forecast: true} }
