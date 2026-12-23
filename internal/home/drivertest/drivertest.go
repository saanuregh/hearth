// Package drivertest checks what the hub expects of every driver, against that driver's own fake device or service.
package drivertest

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

// Case is one driver under test.
type Case struct {
	Kind home.Kind
	// New replaces Kind.New, for a driver whose test gives it another way to connect.
	New func(home.Options) (home.Driver, error)
	// Start makes a fresh fake for each check.
	Start func(testing.TB) Fake
	// Refused is what Run returns for a credential the fake refuses: home.ErrWrongKey or home.ErrSignIn.
	Refused error
	// Changes are made in this order, on one connection. Leave them out for a driver without commands.
	Changes []Step
	// Bubble runs each check with a virtual clock (testing/synctest). The fake must then live in memory.
	Bubble bool
	// Patience is how long one step may take; 10 seconds when it is zero.
	Patience time.Duration
}

// Fake is a device or service that answers a driver.
type Fake struct {
	Options   home.Options // reaches the fake with the right credential
	Wrong     home.Options // the same with a credential the fake refuses
	Contacted func() bool  // whether anything reached the fake
	Silence   func()       // the fake stops answering from now on
}

// Step is a change and the state it must lead to.
type Step struct {
	Change home.Change
	Shows  func(home.State) bool
}

// Run runs every check that fits the driver.
func Run(t *testing.T, c Case) {
	for _, name := range slices.Sorted(maps.Keys(checks)) {
		t.Run(name, func(t *testing.T) {
			check := func(t *testing.T) {
				if err := checks[name](t, c); err != nil {
					t.Error(err)
				}
			}
			if c.Bubble {
				synctest.Test(t, check)
				return
			}
			check(t)
		})
	}
}

var checks = map[string]func(testing.TB, Case) error{
	"new contacts nothing":            newContactsNothing,
	"publishes only what it declares": publishesOnlyWhatItDeclares,
	"names a refused credential":      namesRefusedCredential,
	"notices silence":                 noticesSilence,
	"ends when cancelled":             endsWhenCancelled,
	"confirms after publishing":       confirmsAfterPublishing,
	"setting the same succeeds":       settingTheSameSucceeds,
}

func (c Case) patience() time.Duration {
	if c.Patience > 0 {
		return c.Patience
	}
	return 10 * time.Second
}

func (c Case) make(o home.Options) (home.Driver, error) {
	if c.New != nil {
		return c.New(o)
	}
	return c.Kind.New(o)
}

// connection is a running driver and what it did.
type connection struct {
	states   chan home.State
	commands chan home.Command
	ended    chan error
	cancel   context.CancelFunc
	patience time.Duration
}

func (c Case) connect(t testing.TB, d home.Driver) *connection {
	ctx, cancel := context.WithCancel(t.Context())
	n := &connection{
		states: make(chan home.State, 1000), commands: make(chan home.Command),
		ended: make(chan error, 1), cancel: cancel, patience: c.patience(),
	}
	go func() {
		n.ended <- d.Run(ctx, home.Session{Publish: func(s home.State) { n.states <- s }, Commands: n.commands})
	}()
	return n
}

// close ends the connection and waits, so that nothing is left running.
func (n *connection) close() {
	n.cancel()
	select {
	case <-n.ended:
	case <-time.After(n.patience):
	}
}

func (n *connection) state() (home.State, error) {
	select {
	case s := <-n.states:
		return s, nil
	case err := <-n.ended:
		n.ended <- err
		return home.State{}, fmt.Errorf("Run ended before it published a state: %w", err)
	case <-time.After(n.patience):
		return home.State{}, errors.New("it published no state")
	}
}

// ask sends a change and returns the last state published before the driver called it done.
func (n *connection) ask(c home.Change, last home.State) (home.State, error) {
	done := make(chan error, 2)
	select {
	case n.commands <- home.Command{Change: c, Done: func(err error) { done <- err }}:
	case err := <-n.ended:
		n.ended <- err
		return last, fmt.Errorf("Run ended: %w", err)
	case <-time.After(n.patience):
		return last, errors.New("it took no command")
	}
	select {
	case err := <-done:
		if err != nil {
			return last, fmt.Errorf("the command failed: %w", err)
		}
	case err := <-n.ended:
		n.ended <- err
		return last, fmt.Errorf("Run ended during a command: %w", err)
	case <-time.After(n.patience):
		return last, errors.New("the command was never done")
	}
	for {
		select {
		case last = <-n.states:
		default:
			return last, nil
		}
	}
}

func newContactsNothing(t testing.TB, c Case) error {
	fake := c.Start(t)
	o := fake.Options
	o.Key = ""
	d, err := c.make(o)
	if err != nil {
		return fmt.Errorf("New fails without the secret: %w", err)
	}
	d.Caps()
	time.Sleep(20 * time.Millisecond)
	if fake.Contacted() {
		return errors.New("New or Caps contacted the device")
	}
	return nil
}

func publishesOnlyWhatItDeclares(t testing.TB, c Case) error {
	d, err := c.make(c.Start(t).Options)
	if err != nil {
		return err
	}
	n := c.connect(t, d)
	defer n.close()
	s, err := n.state()
	if err != nil {
		return err
	}
	caps := d.Caps()
	var wrong []error
	no := func(published, declared bool, what string) {
		if published && !declared {
			wrong = append(wrong, fmt.Errorf("it published %s, which Caps does not declare", what))
		}
	}
	no(s.On != nil, caps.Switch, "on")
	no(s.Level != nil, caps.Dim, "a level")
	no(s.Color != nil && s.Color.White, caps.White, "a white")
	no(s.Color != nil && !s.Color.White, caps.Color, "a colour")
	no(s.Mode != nil && *s.Mode != "", s.Mode != nil && slices.Contains(caps.Modes, *s.Mode), "a mode")
	for q := range s.Readings {
		no(true, slices.Contains(caps.Readings, q), string(q))
	}
	no(s.Media != nil, caps.Media, "media")
	no(s.Forecast != nil, caps.Forecast, "a forecast")
	no(s.Agenda != nil, caps.Agenda, "an agenda")
	no(s.Tasks != nil, caps.Tasks, "tasks")
	return errors.Join(wrong...)
}

func namesRefusedCredential(t testing.TB, c Case) error {
	d, err := c.make(c.Start(t).Wrong)
	if err != nil {
		return err
	}
	n := c.connect(t, d)
	defer n.close()
	select {
	case err := <-n.ended:
		n.ended <- err
		if !errors.Is(err, c.Refused) {
			return fmt.Errorf("Run returned %v for a refused credential, not %v", err, c.Refused)
		}
		return nil
	case <-time.After(c.patience()):
		return errors.New("Run did not end for a refused credential")
	}
}

func noticesSilence(t testing.TB, c Case) error {
	fake := c.Start(t)
	d, err := c.make(fake.Options)
	if err != nil {
		return err
	}
	n := c.connect(t, d)
	defer n.close()
	if _, err := n.state(); err != nil {
		return err
	}
	fake.Silence()
	select {
	case err := <-n.ended:
		n.ended <- err
		if err == nil {
			return errors.New("Run ended without a reason")
		}
		return nil
	case <-time.After(c.patience()):
		return errors.New("Run went on although the device stopped answering")
	}
}

func endsWhenCancelled(t testing.TB, c Case) error {
	d, err := c.make(c.Start(t).Options)
	if err != nil {
		return err
	}
	n := c.connect(t, d)
	if _, err := n.state(); err != nil {
		n.cancel()
		return err
	}
	n.cancel()
	select {
	case <-n.ended:
		return nil
	case <-time.After(c.patience()):
		return errors.New("Run went on after it was cancelled")
	}
}

func confirmsAfterPublishing(t testing.TB, c Case) error {
	d, err := c.make(c.Start(t).Options)
	if err != nil {
		return err
	}
	if len(c.Changes) == 0 {
		if caps := d.Caps(); caps.Settable() || caps.Media || caps.Tasks {
			return errors.New("the driver takes commands, but the case lists none")
		}
		return nil
	}
	n := c.connect(t, d)
	defer n.close()
	last, err := n.state()
	if err != nil {
		return err
	}
	for i, step := range c.Changes {
		if err := d.Caps().Check(step.Change); err != nil {
			return fmt.Errorf("change %d does not fit the driver: %w", i+1, err)
		}
		step.Change.Settings = step.Change.Settings.Implied()
		if last, err = n.ask(step.Change, last); err != nil {
			return fmt.Errorf("change %d: %w", i+1, err)
		}
		if !step.Shows(last) {
			return fmt.Errorf("change %d was called done, but the published state does not show it: %+v", i+1, last)
		}
	}
	return nil
}

func settingTheSameSucceeds(t testing.TB, c Case) error {
	d, err := c.make(c.Start(t).Options)
	if err != nil {
		return err
	}
	if !d.Caps().Settable() {
		return nil
	}
	n := c.connect(t, d)
	defer n.close()
	last, err := n.state()
	if err != nil {
		return err
	}
	same := last.Settings
	if same.Mode != nil && *same.Mode == "" {
		same.Mode = nil
	}
	if same.On != nil && !*same.On {
		same = home.Settings{On: same.On}
	}
	if _, err := n.ask(home.Change{Settings: same}, last); err != nil {
		return fmt.Errorf("setting what is already set: %w", err)
	}
	return nil
}
