package main

import (
	"github.com/saanuregh/hearth/internal/google"
	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/miio"
	"github.com/saanuregh/hearth/internal/spotify"
	"github.com/saanuregh/hearth/internal/tuya"
	"github.com/saanuregh/hearth/internal/weather"
)

// kinds lists every driver. A new one needs its package and one line here.
var kinds = []home.Kind{
	tuya.Light,
	tuya.Plug,
	miio.Purifier,
	weather.PirateWeather,
	google.Calendar,
	google.Tasks,
	spotify.Player,
}
