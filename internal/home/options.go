//go:build !js

package home

import (
	"log/slog"
	"net/http"
)

// Options is what a driver gets from its surroundings.
type Options struct {
	Decode func(any) error // the thing's own config keys into the driver's struct; an unknown key is an error
	Key    string          // "" when the config is only checked
	HTTP   *http.Client    // signs requests when the kind has an account, and fails with ErrSignIn when signed out
	Place  Place
	Log    *slog.Logger
}
