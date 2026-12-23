package drivertest

import (
	"context"
	"sync"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

// Script is a driver without a device. It confirms every setting it is asked for, unless told otherwise.
type Script struct {
	Can   home.Caps
	Start home.State              // published on each connection
	Delay time.Duration           // before a command is confirmed
	Reply func(home.Change) error // nil accepts everything; the change is not made when it fails
	Mute  bool                    // connected, but it publishes nothing and answers no command

	mu      sync.Mutex
	state   home.State
	session *home.Session
	seen    []home.Change
	runs    int
	ended   chan error
}

// Kind makes the script usable as a driver.
func (s *Script) Kind(name string) home.Kind {
	return home.Kind{Name: name, Title: name, New: func(home.Options) (home.Driver, error) { return s, nil }}
}

// Caps is what the script was given.
func (s *Script) Caps() home.Caps { return s.Can }

// Seen lists the changes it was asked for.
func (s *Script) Seen() []home.Change {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]home.Change(nil), s.seen...)
}

// Runs counts its connections.
func (s *Script) Runs() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runs
}

// Report publishes a state the device came to by itself. It is kept for the next connection when there is none.
func (s *Script) Report(state home.State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state, s.Start = state, state
	if s.session != nil {
		s.session.Publish(state)
	}
}

// Drop ends the current connection.
func (s *Script) Drop(reason error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended != nil {
		s.ended <- reason
		s.ended = nil
	}
}

// Run is one connection.
func (s *Script) Run(ctx context.Context, session home.Session) error {
	ended := make(chan error, 1)
	s.mu.Lock()
	s.runs++
	s.state, s.session, s.ended = s.Start, &session, ended
	mute := s.Mute
	if !mute {
		session.Publish(s.state)
	}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.session = nil
		s.mu.Unlock()
	}()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-ended:
			return err
		case c := <-session.Commands:
			s.mu.Lock()
			s.seen = append(s.seen, c.Change)
			reply, delay, mute := s.Reply, s.Delay, s.Mute
			s.mu.Unlock()
			if mute {
				continue
			}
			if delay > 0 {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case err := <-ended:
					return err
				case <-time.After(delay):
				}
			}
			if reply != nil {
				if err := reply(c.Change); err != nil {
					c.Done(err)
					continue
				}
			}
			s.mu.Lock()
			s.state = apply(s.state, c.Change)
			s.Start = s.state
			session.Publish(s.state)
			s.mu.Unlock()
			c.Done(nil)
		}
	}
}

func apply(state home.State, c home.Change) home.State {
	state.Settings = c.Settings.Over(state.Settings)
	return state
}
