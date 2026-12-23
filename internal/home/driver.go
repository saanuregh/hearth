package home

import (
	"context"
	"errors"
	"time"
)

// Kind describes a driver. Each driver package exports one per name that a config may use as `driver`.
type Kind struct {
	Name    string // "spotify"
	Title   string // "Spotify"
	Secret  bool   // needs a key in the secrets file
	Account string // the sign-in it needs, such as "google"; "" is none
	Online  bool   // an internet service, which is retried less often than a device

	// New reads and checks the thing's own config. It contacts nothing and does not need the secret.
	New func(Options) (Driver, error)
}

// Place is where the home is.
type Place struct {
	Latitude, Longitude float64
	Zone                *time.Location
}

// Driver connects one thing.
type Driver interface {
	// Caps says what the thing can do, without contacting it.
	Caps() Caps
	// Run holds one connection and publishes every state it learns. Returning ends the connection, always with a reason.
	// The hub runs it again.
	Run(ctx context.Context, s Session) error
}

// Session is one connection of a driver to the hub.
type Session struct {
	Publish  func(State)
	Commands <-chan Command
}

// Command asks for a change that Caps accepted.
type Command struct {
	Change Change
	// Done reports the result, once. A driver calls it with nil only after it published the state the change led to.
	Done func(error)
}

// EventReader is a driver with a calendar that can be asked for any span. It knows no months.
type EventReader interface {
	Events(ctx context.Context, from, to time.Time) ([]Event, error)
}

// The reasons for the end of a connection that a screen explains.
var (
	ErrSignIn   = errors.New("signed out")
	ErrWrongKey = errors.New("the key is wrong")
)

// UnprovenKey is an ErrWrongKey that the device did not confirm: it hung up or said nothing. That is how some refuse a
// key, but one that is starting does the same.
type UnprovenKey struct{ Err error }

func (u *UnprovenKey) Error() string { return ErrWrongKey.Error() + ": " + u.Err.Error() }

func (u *UnprovenKey) Unwrap() []error { return []error{ErrWrongKey, u.Err} }

// RetryAt says when a service wants to be asked again.
type RetryAt struct {
	At  time.Time
	Err error
}

func (r *RetryAt) Error() string { return r.Err.Error() }

func (r *RetryAt) Unwrap() error { return r.Err }
