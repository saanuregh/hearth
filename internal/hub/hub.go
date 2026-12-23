// Package hub holds the present state of a home. It runs the drivers, passes commands to them, and publishes a snapshot
// after each change. One goroutine owns all of it; everything else hands that goroutine a function to run.
package hub

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/saanuregh/hearth/internal/config"
	"github.com/saanuregh/hearth/internal/history"
	"github.com/saanuregh/hearth/internal/home"
)

// The reasons to refuse a command.
var (
	ErrUnknown = errors.New("there is no such thing")
	ErrInvalid = errors.New("that cannot be done")
	ErrLocked  = errors.New("it is locked")
	ErrConfirm = errors.New("it needs a confirmation")
	ErrSilent  = errors.New("it does not answer")
)

var errStopped = errors.New("the hub has stopped")

// Options is what a hub is made from.
type Options struct {
	Config  *config.Config
	Clients map[string]*http.Client // by account, each signing its requests; "" is the plain one
	Folder  string                  // of the history; "" keeps it in memory only
	Log     *slog.Logger

	clock func() time.Time // nil is time.Now
}

// Hub is one home.
type Hub struct {
	log      *slog.Logger
	clock    func() time.Time
	config   *config.Config
	snapshot atomic.Pointer[home.Snapshot]
	graphs   atomic.Pointer[home.History]
	past     *history.Store
	former   map[string]string // the id that a thing with another one before has now
	stopped  chan struct{}
	wake     chan struct{}
	drivers  sync.WaitGroup

	mu       sync.Mutex
	inbox    []func(now time.Time)
	watchers map[chan struct{}]struct{}

	// Only the goroutine of Run touches what follows.
	ctx      context.Context
	things   []*thing // by id
	byID     map[string]*thing
	accounts map[string]home.Account
	balances map[string]map[string]float64 // of each group: the share of each lamp
	fades    map[string]*fade              // by row id
	energy   *energy
	history  graphs
	minute   time.Time // the last that everyMinute saw
	unsaved  bool      // the history cannot be written
	replies  []func()  // answers that wait until the snapshot shows what they accepted
	changed  bool
	limit    time.Time // when something changes by itself
	run      string
	rev      uint64
}

// New makes a hub. It contacts nothing.
func New(o Options) (*Hub, error) {
	clock := o.clock
	if clock == nil {
		clock = time.Now
	}
	now := clock()
	h := &Hub{
		log: o.Log, clock: clock, config: o.Config,
		stopped: make(chan struct{}), wake: make(chan struct{}, 1),
		watchers: map[chan struct{}]struct{}{},
		byID:     map[string]*thing{}, accounts: map[string]home.Account{},
		former:   map[string]string{},
		balances: map[string]map[string]float64{}, fades: map[string]*fade{},
		run: rand.Text(),
	}
	if h.log == nil {
		h.log = slog.New(slog.DiscardHandler)
	}
	for i := range o.Config.Things {
		t, err := h.newThing(&o.Config.Things[i], o.Clients, now)
		if err != nil {
			return nil, fmt.Errorf("things.%s: %w", o.Config.Things[i].ID, err)
		}
		h.things = append(h.things, t)
		for _, was := range o.Config.Things[i].Was {
			h.former[was] = t.ID
		}
		h.byID[t.ID] = t
	}
	slices.SortFunc(h.things, func(a, b *thing) int { return cmp.Compare(a.ID, b.ID) })

	if o.Config.House.Zone == nil {
		return nil, errors.New("the home has no time zone")
	}
	var err error
	if h.past, err = history.Open(o.Folder, o.Config.House.Zone, h.log); err != nil {
		return nil, err
	}
	h.energy = newEnergy(h.past, h.former, o.Config.House.Zone, h.counted(), h.log, now)
	h.history, h.minute = h.lastDay(now), now.Truncate(time.Minute)
	h.publish()
	return h, nil
}

// Run connects everything and returns when ctx ends, with the error of saving the history. It can run once.
func (h *Hub) Run(ctx context.Context) error {
	h.ctx = ctx
	h.begin(h.clock())
	saving, enough := context.WithCancel(context.Background())
	var saver sync.WaitGroup
	saver.Go(func() { h.past.Run(saving) })
	timer := time.NewTimer(0)
	defer timer.Stop()
	for ctx.Err() == nil {
		h.turn(h.clock())
		timer.Reset(max(0, h.limit.Sub(h.clock())))
		select {
		case <-ctx.Done():
		case <-h.wake:
		case <-timer.C:
		}
	}
	enough()
	saver.Wait()
	err := h.past.Close(h.clock())
	close(h.stopped)
	h.drivers.Wait()
	return err
}

// Discard lets go of a hub that never ran.
func (h *Hub) Discard() error { return h.past.Release() }

// turn handles everything that happened and everything that is due, and publishes once.
func (h *Hub) turn(now time.Time) {
	h.mu.Lock()
	events := h.inbox
	h.inbox = nil
	h.mu.Unlock()
	for _, event := range events {
		event(now)
		h.changed = true
		// The next event may be a command that builds on what this one asked for or confirmed.
		for _, t := range h.things {
			t.showAsked()
		}
	}
	// A screen reads some words from the clock, so a limit that passes is a change even without news.
	if !now.Before(h.limit) {
		h.changed = true
	}

	h.everyMinute(now)
	for _, t := range h.things {
		h.expire(t, now)
		t.showAsked()
		h.supervise(t, now)
	}
	due := h.past.Tick(now)
	h.stepFades(now)
	for _, t := range h.things {
		h.send(t, now)
	}
	h.limit = h.nextLimit(now, due)

	if h.changed {
		h.publish()
		h.changed = false
	}
	for _, reply := range h.replies {
		reply()
	}
	h.replies = nil
}

// post hands the hub's goroutine something to do, in order, and never waits for it.
func (h *Hub) post(event func(now time.Time)) {
	h.mu.Lock()
	h.inbox = append(h.inbox, event)
	h.mu.Unlock()
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// soonest finds the first of several moments after now.
type soonest struct{ now, at time.Time }

func (s *soonest) add(at time.Time) {
	if at.After(s.now) && (s.at.IsZero() || at.Before(s.at)) {
		s.at = at
	}
}

// nextLimit is when something changes by itself. due is when the history wants to be asked again; zero is not.
func (h *Hub) nextLimit(now, due time.Time) time.Time {
	next := soonest{now: now}
	next.add(now.Truncate(time.Minute).Add(time.Minute))
	next.add(due)
	for _, t := range h.things {
		t.limits(&next)
	}
	for _, f := range h.fades {
		next.add(f.next)
	}
	return next.at
}

func (h *Hub) publish() {
	h.rev++
	s := &home.Snapshot{
		Run: h.run, Rev: h.rev,
		House: h.config.House, Rooms: h.config.Rooms, Screens: h.config.Screens, Sources: h.config.Graphs,
		Things: make([]home.Thing, len(h.things)),
		Fades:  make(map[string]home.Fade, len(h.fades)),
		Energy: h.energy.used, Unsaved: h.unsaved,
	}
	for i, t := range h.things {
		s.Things[i] = t.Thing
	}
	for row, f := range h.fades {
		s.Fades[row] = f.Fade
	}
	for _, id := range slices.Sorted(maps.Keys(h.accounts)) {
		s.Accounts = append(s.Accounts, h.accounts[id])
	}
	h.snapshot.Store(s)
	h.graphs.Store(new(h.history.History))

	h.mu.Lock()
	defer h.mu.Unlock()
	for w := range h.watchers {
		select {
		case w <- struct{}{}:
		default:
		}
	}
}

// Snapshot is the newest state. It is never nil and never changes.
func (h *Hub) Snapshot() *home.Snapshot { return h.snapshot.Load() }

// History is the last 24 hours of the graphs.
func (h *Hub) History() home.History { return *h.graphs.Load() }

// Watch signals that there is a newer snapshot. Signals that nobody took yet merge into one.
func (h *Hub) Watch() (changed <-chan struct{}, stop func()) {
	w := make(chan struct{}, 1)
	h.mu.Lock()
	h.watchers[w] = struct{}{}
	h.mu.Unlock()
	return w, func() {
		h.mu.Lock()
		delete(h.watchers, w)
		h.mu.Unlock()
	}
}

// Do asks for a change of a thing, a room, a group, a mood or "off". It returns once the command is accepted and the snapshot
// shows it as asked. Whether the device did it is seen in later snapshots.
func (h *Hub) Do(ctx context.Context, id string, change home.Change, confirmed bool) error {
	reply := make(chan error, 1)
	h.post(func(now time.Time) {
		if ctx.Err() != nil {
			return
		}
		err := h.do(id, change, confirmed, now)
		h.replies = append(h.replies, func() { reply <- err })
	})
	select {
	case err := <-reply:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-h.stopped:
		return errStopped
	}
}

// SetAccount tells how a sign-in stands. The drivers that need it start again when it is signed in, and stop when it is
// not. It may be called before Run and never waits.
func (h *Hub) SetAccount(a home.Account) {
	h.post(func(now time.Time) {
		h.accounts[a.ID] = a
		for _, t := range h.things {
			if t.Kind.Account != a.ID || t.Problem == home.NoKey {
				continue
			}
			h.stop(t, home.ErrSignIn, now)
			if a.SignedIn {
				h.startAfresh(t, now)
			}
		}
	})
}

// Events asks every calendar for a span and merges the answers by start. With an error it still returns what the
// calendars that answered have.
func (h *Hub) Events(ctx context.Context, from, to time.Time) ([]home.Event, error) {
	type answer struct {
		events []home.Event
		err    error
	}
	var waiting []chan answer
	for _, t := range h.things {
		reader, ok := t.driver.(home.EventReader)
		if !ok || t.noKey() {
			continue
		}
		c := make(chan answer, 1)
		waiting = append(waiting, c)
		go func() {
			events, err := reader.Events(ctx, from, to)
			if err != nil {
				err = fmt.Errorf("%s: %w", t.ID, err)
			}
			c <- answer{events, err}
		}()
	}
	var all []home.Event
	var errs []error
	for _, c := range waiting {
		a := <-c
		all, errs = append(all, a.events...), append(errs, a.err)
	}
	slices.SortStableFunc(all, func(a, b home.Event) int { return a.Start.Compare(b.Start) })
	return all, errors.Join(errs...)
}
