// Package spotify controls what a Spotify account plays.
package spotify

import (
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/login"
)

// SignIn is Spotify's sign-in. It ends 180 days after the owner agreed, however often it is renewed.
var SignIn = login.Provider{
	ID: "spotify", Title: "Spotify",
	AuthURL: "https://accounts.spotify.com/authorize", TokenURL: "https://accounts.spotify.com/api/token",
	Scopes: []string{"user-read-playback-state", "user-modify-playback-state"},
	Lasts:  180 * 24 * time.Hour,
	Hosts:  []string{"api.spotify.com"},
}

// Player is the account's playback, on whichever device it runs.
var Player = home.Kind{Name: "spotify", Title: "Spotify", Account: "spotify", Online: true, New: newDriver}

func newDriver(o home.Options) (home.Driver, error) {
	if err := o.Decode(&struct{}{}); err != nil {
		return nil, err
	}
	return &driver{options: o}, nil
}

type driver struct {
	options home.Options
	last    string // the device that was active last
}

func (d *driver) Caps() home.Caps { return home.Caps{Class: home.Other, Media: true} }
