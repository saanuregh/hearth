package hub

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"slices"
	"time"

	"github.com/saanuregh/hearth/internal/config"
	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
)

const (
	silentAfter   = 10 * time.Second // of not being connected
	firstRetry    = time.Second
	lastRetry     = 15 * time.Second
	lastOnline    = time.Minute
	wrongKeyRetry = time.Minute

	// whiteTolerance is how far a colour may look from a white and still be shown as that white (look.Difference). A
	// lamp without a white channel reports its whites as colours, rounded in its own way.
	whiteTolerance = 0.02

	// countTolerance is how far a poll may be from the music's own count, in seconds, before the place is new.
	countTolerance = 2
)

// thing is one device or service with everything the hub remembers about it.
type thing struct {
	home.Thing // what the snapshot shows
	secret     bool
	driver     home.Driver
	facts      []factName // what the history keeps

	conn   *connection   // nil while the driver does not run
	next   time.Time     // when to run it; zero is not until something changes
	delay  time.Duration // before the last retry
	lost   time.Time     // since when it is not connected
	reason error         // why

	flight *command // the driver has it
	queue  []*command

	energy float64  // of a plug, in kilowatt hours since the start
	before int      // the level to return to when it is switched on after a fade; 0 is none
	white  *float64 // the last white asked for, on a lamp that can only show it as a colour
}

type connection struct {
	cancel   context.CancelFunc
	commands chan home.Command // holds one, so that the hub never waits for a driver
	ready    time.Time         // when it published its first state; zero is not yet
	over     bool              // the hub ended it, and the driver is about to return
}

func (h *Hub) newThing(c *config.Thing, clients map[string]*http.Client, now time.Time) (*thing, error) {
	client := clients[c.Kind.Account]
	if client == nil && (c.Kind.Account != "" || c.Kind.Online) {
		return nil, fmt.Errorf("there is no HTTP client for the account %q", c.Kind.Account)
	}
	driver, err := c.Kind.New(home.Options{
		Decode: c.Decode, Key: c.Key, HTTP: client, Place: h.config.House.Place, Log: h.log.With("thing", c.ID),
	})
	if err != nil {
		return nil, err
	}
	t := &thing{
		Thing: home.Thing{
			ID: c.ID, Name: c.Name, Room: c.Room, Kind: c.Kind, Caps: c.Caps, Confirm: c.Confirm, Locked: c.Locked, Since: now,
			Private: c.Private,
		},
		secret: c.Key != "", driver: driver, next: now, lost: now, facts: factNames(c.ID, c.Caps),
	}
	if t.noKey() {
		t.Problem, t.Condition, t.next = home.NoKey, home.Silent, time.Time{}
	}
	return t, nil
}

func (t *thing) noKey() bool { return t.Kind.Secret && !t.secret }

// begin counts the time to connect from the start of Run, not from New.
func (h *Hub) begin(now time.Time) {
	for _, t := range h.things {
		t.Since = now
		if !t.noKey() {
			t.next, t.lost = now, now
		}
	}
}

// supervise runs the driver when it is time, and notices when a thing was away for too long.
func (h *Hub) supervise(t *thing, now time.Time) {
	if t.Condition == home.Connecting && !now.Before(t.lost.Add(silentAfter)) {
		h.stands(t, home.Silent, now)
	}
	if t.conn == nil && !t.next.IsZero() && !now.Before(t.next) {
		h.connect(t)
	}
}

func (t *thing) limits(next *soonest) {
	if t.Condition == home.Connecting {
		next.add(t.lost.Add(silentAfter))
	}
	if t.conn == nil {
		next.add(t.next)
	}
	if !t.Asked.Empty() {
		next.add(t.AskedAt.Add(settingAfter))
	}
	if !t.FailedAt.IsZero() {
		next.add(t.FailedAt.Add(failedFor))
	}
	if t.flight != nil {
		next.add(t.deadline(t.flight))
	}
	for _, c := range t.queue {
		next.add(t.deadline(c))
	}
}

func (h *Hub) connect(t *thing) {
	ctx, cancel := context.WithCancel(h.ctx)
	conn := &connection{cancel: cancel, commands: make(chan home.Command, 1)}
	t.conn, t.next = conn, time.Time{}
	session := home.Session{
		Commands: conn.commands,
		Publish: func(s home.State) {
			s = copied(s)
			h.post(func(now time.Time) { h.reported(t, conn, s, now) })
		},
	}
	h.drivers.Go(func() {
		err := t.driver.Run(ctx, session)
		cancel()
		h.post(func(now time.Time) { h.ended(t, conn, err, now) })
	})
}

// ended decides when a driver that returned runs again.
func (h *Hub) ended(t *thing, conn *connection, err error, now time.Time) {
	t.conn = nil
	if conn.over {
		return
	}
	if err == nil {
		err = errors.New("the connection ended without a reason")
	}
	wrongKey := errors.Is(err, home.ErrWrongKey)
	if unproven, ok := errors.AsType[*home.UnprovenKey](err); ok && t.Known {
		wrongKey, err = false, unproven.Err // the key worked before, so the device is more likely busy or starting
	}
	stable := !conn.ready.IsZero() && now.Sub(conn.ready) >= silentAfter
	h.disconnected(t, conn, err, now)

	switch {
	case errors.Is(err, home.ErrSignIn) && t.Kind.Account != "":
		h.signedOut(t.Kind.Account, now)
	case wrongKey:
		t.Problem = home.WrongKey
		h.stands(t, home.Silent, now)
		t.next = now.Add(jitter(wrongKeyRetry))
	default:
		t.Problem = home.NoProblem
		longest := lastRetry
		if t.Kind.Online {
			longest = lastOnline
		}
		if stable {
			t.delay = 0
		}
		t.delay = min(longest, max(firstRetry, 2*t.delay))
		t.next = now.Add(jitter(t.delay))
		if retry, ok := errors.AsType[*home.RetryAt](err); ok && retry.At.After(t.next) {
			t.next = retry.At
		}
	}
}

// jitter keeps several things that failed together from asking together again.
func jitter(d time.Duration) time.Duration { return d + rand.N(d/10) }

func (h *Hub) disconnected(t *thing, conn *connection, reason error, now time.Time) {
	t.reason = reason
	if c := t.flight; c != nil {
		t.flight = nil
		h.failed(t, c, reason, now)
	}
	if !conn.ready.IsZero() {
		t.lost = now
		h.stands(t, home.Connecting, now)
	}
}

// stop ends a connection. The driver runs again only after it returned, because it holds one connection at a time.
func (h *Hub) stop(t *thing, reason error, now time.Time) {
	t.next = time.Time{}
	if conn := t.conn; conn != nil && !conn.over {
		conn.over = true
		conn.cancel()
		h.disconnected(t, conn, reason, now)
	}
}

func (h *Hub) startAfresh(t *thing, now time.Time) {
	t.next, t.lost, t.delay = now, now, 0
	if t.Condition == home.Silent {
		h.stands(t, home.Connecting, now)
	}
}

func (h *Hub) signedOut(account string, now time.Time) {
	a, known := h.accounts[account]
	if !known {
		a = home.Account{ID: account, Title: account}
	}
	a.SignedIn = false
	h.accounts[account] = a
	for _, t := range h.things {
		if t.Kind.Account == account {
			h.stop(t, home.ErrSignIn, now)
		}
	}
}

func (h *Hub) stands(t *thing, c home.Condition, now time.Time) {
	if t.Condition == c {
		return
	}
	t.Condition, t.Since = c, now
	if t.reason == nil && c != home.Ready {
		t.reason = errNoAnswer
	}
	h.record(t, now)
	switch c {
	case home.Ready:
		h.log.Info("connected", "thing", t.ID)
	case home.Connecting:
		h.log.Info("connecting", "thing", t.ID, "reason", t.reason)
	case home.Silent:
		h.log.Warn("no answer", "thing", t.ID, "reason", t.reason)
	}
}

// copied keeps a driver that goes on working with its lists from changing what was published.
func copied(s home.State) home.State {
	s.Readings, s.Agenda, s.Tasks = maps.Clone(s.Readings), slices.Clone(s.Agenda), slices.Clone(s.Tasks)
	if s.Media != nil {
		s.Media = new(*s.Media)
		s.Media.Devices = slices.Clone(s.Media.Devices)
	}
	return s
}

// reported takes a state from a driver.
func (h *Hub) reported(t *thing, conn *connection, s home.State, now time.Time) {
	if t.conn != conn || conn.over {
		return
	}
	if conn.ready.IsZero() {
		conn.ready = now
		t.Problem, t.reason = home.NoProblem, nil
		h.stands(t, home.Ready, now)
	}
	t.Known = true
	s.Color = t.asWhite(s.Color)
	s.Media = counted(t.State.Media, s.Media)
	t.State = s
	t.Alarms = alarms(t.Alarms, s.Readings)
	if watts, ok := s.Readings[home.Power]; ok && t.Caps.Metered() && !t.Private {
		t.energy = h.energy.reading(t.ID, watts, now)
	}
	h.record(t, now)
}

// asWhite finds the white behind a colour on a lamp that has no white of its own, first the one that was asked for, so
// that its place on the strip stays where the finger left it.
func (t *thing) asWhite(c *home.Color) *home.Color {
	if c == nil || c.White || t.Caps.White || !t.Caps.Color {
		return c
	}
	if t.white != nil && look.Difference(look.White(*t.white), c.RGB) < whiteTolerance {
		return &home.Color{White: true, Warmth: *t.white}
	}
	if warmth, distance := look.Warmth(c.RGB); distance < whiteTolerance {
		return &home.Color{White: true, Warmth: warmth}
	}
	return c
}

// counted keeps the place of the music while a poll only confirms the count, so that no screen moves for it.
func counted(old, now *home.Media) *home.Media {
	if old == nil || now == nil || old.Title != now.Title || old.Artist != now.Artist || old.Album != now.Album ||
		old.Playing != now.Playing || old.Length != now.Length {
		return now
	}
	at := float64(old.Position)
	if old.Playing {
		at += now.At.Sub(old.At).Seconds()
	}
	if off := float64(now.Position) - at; off >= -countTolerance && off <= countTolerance {
		now.Position, now.At = old.Position, old.At
	}
	return now
}

// alarms are the readings that are too high. One that rang goes on until it is below the lower limit.
func alarms(before []home.Quantity, readings map[home.Quantity]float64) (ringing []home.Quantity) {
	for _, q := range slices.Sorted(maps.Keys(readings)) {
		limits := home.Quantities[q].Alarm
		if limits == nil {
			continue
		}
		if v := readings[q]; v > limits.On || v >= limits.Off && slices.Contains(before, q) {
			ringing = append(ringing, q)
		}
	}
	return ringing
}
