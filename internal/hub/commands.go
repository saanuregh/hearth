package hub

import (
	"errors"
	"slices"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
)

const (
	settingAfter = 300 * time.Millisecond // a screen says "setting"
	answerWithin = 5 * time.Second
	failedFor    = 10 * time.Second // a screen says what is still true
)

var errNoAnswer = errors.New("no answer in time")

// command is a change on its way to a driver.
type command struct {
	change home.Change
	step   bool // of a fade, which shows neither as asked nor as failed
	asked  time.Time
	sent   time.Time
}

func (c *command) sets() bool { return !c.change.Settings.Empty() }

// ask queues what a user wants of a thing.
func (h *Hub) ask(t *thing, change home.Change, now time.Time) {
	if on := change.On; on != nil && *on && change.Level == nil && t.before > 0 && t.Caps.Dim {
		change.Level = new(t.before)
	}
	if c := change.Color; c != nil {
		t.white = nil
		if c.White {
			t.white = new(c.Warmth)
		}
	}
	t.FailedAt = time.Time{}
	t.enqueue(&command{change: change, asked: now})
	t.showAsked()
}

// enqueue merges a setting into one that still waits, because only the newest value counts. Everything else keeps its
// turn, because two skips are two skips; only a newer volume or place replaces the one just before it.
func (t *thing) enqueue(c *command) {
	if c.sets() {
		i := slices.IndexFunc(t.queue, func(w *command) bool { return w.sets() && w.step == c.step })
		if i >= 0 {
			c.change.Settings = lay(c.change.Settings, t.queue[i].change.Settings)
			t.queue[i] = c
			return
		}
	} else if n := len(t.queue); n > 0 {
		last := t.queue[n-1].change
		if c.change.Volume != nil && last.Volume != nil || c.change.Seek != nil && last.Seek != nil {
			t.queue[n-1] = c
			return
		}
	}
	t.queue = append(t.queue, c)
}

// lay puts newer settings over older ones. Off leaves nothing of them.
func lay(newer, older home.Settings) home.Settings {
	if newer.On != nil && !*newer.On {
		return newer
	}
	return newer.Over(older)
}

// send gives the driver its next command, one at a time and only after it knows the state it changes.
func (h *Hub) send(t *thing, now time.Time) {
	if t.Condition != home.Ready || t.flight != nil || len(t.queue) == 0 {
		return
	}
	c := t.queue[0]
	t.queue = t.queue[1:]
	t.flight, c.sent = c, now
	t.conn.commands <- home.Command{Change: t.inItsWords(c.change), Done: func(err error) {
		h.post(func(now time.Time) { h.finished(t, c, err, now) })
	}}
}

// inItsWords turns a white into a colour for a lamp that has no white, so that no driver needs to know.
func (t *thing) inItsWords(change home.Change) home.Change {
	if c := change.Color; c != nil && c.White && !t.Caps.White {
		change.Color = &home.Color{RGB: look.White(c.Warmth)}
	}
	return change
}

// finished takes the driver's answer. One that comes after the hub gave up on the command, or on its connection, finds
// another command in flight, or none.
func (h *Hub) finished(t *thing, c *command, err error, now time.Time) {
	if t.flight != c {
		return
	}
	t.flight = nil
	if err != nil {
		h.failed(t, c, err, now)
		return
	}
	if on := c.change.On; on != nil && *on && !c.step {
		t.before = 0
	}
}

// failed marks a thing whose command came to nothing. A newer setting that still waits decides instead.
func (h *Hub) failed(t *thing, c *command, reason error, now time.Time) {
	h.log.Debug("command failed", "thing", t.ID, "reason", reason)
	if c.step || c.sets() && slices.ContainsFunc(t.queue, func(w *command) bool { return w.sets() && !w.step && w != c }) {
		return
	}
	t.FailedAt = now
}

// deadline is when the hub gives up on a command; zero is not yet. A setting is worth something only while its user
// still looks. Anything else has its full time once it is sent, or a slow service would lose the last of three tasks.
func (t *thing) deadline(c *command) time.Time {
	switch {
	case c.sets():
		return c.asked.Add(answerWithin)
	case c == t.flight:
		return c.sent.Add(answerWithin)
	case t.Condition == home.Ready:
		return time.Time{}
	case t.lost.After(c.asked):
		return t.lost.Add(answerWithin)
	}
	return c.asked.Add(answerWithin)
}

// expire gives up on commands without an answer, and forgets failures that were shown for long enough.
func (h *Hub) expire(t *thing, now time.Time) {
	if !t.FailedAt.IsZero() && !now.Before(t.FailedAt.Add(failedFor)) {
		t.FailedAt = time.Time{}
	}
	due := func(c *command) bool {
		at := t.deadline(c)
		return !at.IsZero() && !now.Before(at)
	}
	if c := t.flight; c != nil && due(c) {
		select {
		case <-t.conn.commands: // the driver never took it, and must not find it later
		default:
		}
		t.flight = nil
		h.failed(t, c, errNoAnswer, now)
	}
	var late []*command
	t.queue = slices.DeleteFunc(t.queue, func(c *command) bool {
		if due(c) {
			late = append(late, c)
			return true
		}
		return false
	})
	for _, c := range late {
		h.failed(t, c, errNoAnswer, now)
	}
}

// showAsked shows what is not confirmed yet, the newest over the older.
func (t *thing) showAsked() {
	t.Asked, t.AskedAt = home.Settings{}, time.Time{}
	for _, c := range append([]*command{t.flight}, t.queue...) {
		if c != nil && c.sets() && !c.step {
			t.Asked, t.AskedAt = lay(c.change.Settings, t.Asked), c.asked
		}
	}
}
