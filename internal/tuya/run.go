package tuya

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"strings"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/tuya/wire"
)

const (
	beatEvery    = 10 * time.Second
	deadAfter    = 25 * time.Second
	repairEvery  = 60 * time.Second // finds what a lost report left out
	refreshEvery = 30 * time.Second // many meters report only when asked
	commandEvery = 300 * time.Millisecond
	reportWithin = 500 * time.Millisecond // of a command; then the driver asks
	askAgain     = 500 * time.Millisecond // after an answer that does not show the change yet
	answerWithin = 3 * time.Second        // of asking, so that a failure is known before the hub gives up after 5 seconds
)

// model is what a kind of device makes of its data points.
type model interface {
	Caps() home.Caps
	// points are the data points it reads.
	points() []int
	// refresh are the ones to ask for between reports.
	refresh() []int
	state(now wire.Points) home.State
	// command is what to send for a change; what the device already reported is left out.
	command(ask home.Settings, now wire.Points) (wire.Points, error)
	// unmet says, for each setting that is not as asked, what the device reports instead.
	unmet(ask home.Settings, now wire.Points) []string
}

type driver struct {
	model
	settings settings
	key      string
	dial     dialer
}

func newDriver(s settings, key string, m model) *driver {
	return &driver{model: m, settings: s, key: key, dial: (&net.Dialer{}).DialContext}
}

// Run is one connection.
func (d *driver) Run(ctx context.Context, s home.Session) error {
	l, err := open(ctx, d.dial, d.settings, d.key, d.points())
	if err != nil {
		return err
	}
	defer l.close()
	r := &connection{driver: d, link: l, session: s, now: wire.Points{}, due: time.NewTimer(wire.Patience)}
	defer r.due.Stop()
	err = r.run()
	if ctx.Err() != nil { // it closed the connection, so err is only a consequence
		return ctx.Err()
	}
	if r.phase >= sent {
		// The command may still wait in this machine, and must not switch anything after it was called failed.
		if e := l.conn.Discard(); e != nil {
			err = errors.Join(err, fmt.Errorf("throwing away the unsent command: %w", e))
		}
		r.finish(err)
	}
	return err
}

// phase is what the connection waits for. Its timer, due, says for how long.
type phase int

const (
	starting phase = iota // the first answer
	idle                  // a command
	holding               // the end of the pause between two commands
	sent                  // from here on the device may have the command: a report of what the command led to
	checking              // the answer to a query, because no report came
	pausing               // the time to ask again, because the answer did not show the change yet
)

type connection struct {
	*driver
	link    *link
	session home.Session
	now     wire.Points // as last reported

	phase  phase
	due    *time.Timer
	order  home.Command // from holding on
	sentAt time.Time
	asked  time.Time // the last query of checking
	until  time.Time // when checking and pausing end
	seen   []string  // what the last answer to them showed instead
}

func (r *connection) run() error {
	if err := r.link.ask(); err != nil {
		return err
	}
	beat, repair := time.NewTicker(beatEvery), time.NewTicker(repairEvery)
	defer beat.Stop()
	defer repair.Stop()
	var refresh <-chan time.Time
	if len(r.refresh()) > 0 {
		t := time.NewTicker(refreshEvery)
		defer t.Stop()
		refresh = t.C
	}
	dead := time.NewTimer(deadAfter)
	defer dead.Stop()
	for {
		var commands <-chan home.Command
		if r.phase == idle {
			commands = r.session.Commands
		}
		var err error
		select {
		case f, more := <-r.link.frames:
			if !more {
				return r.link.err
			}
			dead.Reset(deadAfter)
			err = r.take(f)
		case r.order = <-commands:
			err = r.start()
		case <-r.due.C:
			err = r.late()
		case <-beat.C:
			err = r.link.beat()
		case <-repair.C:
			err = r.link.ask()
		case <-refresh:
			err = r.link.refresh(r.refresh())
		case <-dead.C:
			err = fmt.Errorf("the device said nothing for %v", deadAfter)
		}
		if err != nil {
			return err
		}
	}
}

func (r *connection) wait(p phase, d time.Duration) {
	r.phase = p
	r.due.Reset(d)
}

func (r *connection) publish() { r.session.Publish(r.state(r.now)) }

func (r *connection) take(f wire.Frame) error {
	points, answered, err := r.link.take(f)
	if err != nil {
		return err
	}
	if len(points) == 0 {
		if r.phase == sent && f.Command == r.link.control() {
			r.due.Reset(reportWithin) // it was slow to acknowledge, so the report gets its full time
		}
		return nil
	}
	maps.Copy(r.now, points)
	if r.phase == starting {
		if !answered {
			return nil
		}
		r.phase = idle
		r.due.Stop()
	}
	r.publish()
	if r.phase >= sent {
		unmet := r.unmet(r.order.Change.Settings, r.now)
		switch {
		case len(unmet) == 0:
			r.finish(nil)
		case r.phase == checking && answered:
			r.seen = unmet
			r.wait(pausing, min(askAgain-time.Since(r.asked), time.Until(r.until)))
		}
	}
	return nil
}

// start sends the command, once the pause after the one before is over.
func (r *connection) start() error {
	if r.order.Change.Settings.Empty() {
		r.finish(errors.New("the device has settings only"))
		return nil
	}
	points, err := r.command(r.order.Change.Settings, r.now)
	if err != nil {
		r.finish(err)
		return nil
	}
	if len(points) == 0 {
		r.publish() // a colour may differ from the reported one by less than the device can tell apart
		r.finish(nil)
		return nil
	}
	if pause := commandEvery - time.Since(r.sentAt); pause > 0 {
		r.wait(holding, pause)
		return nil
	}
	r.sentAt = time.Now()
	r.wait(sent, reportWithin)
	return r.link.set(points)
}

// late is called when the time for a phase is over.
func (r *connection) late() error {
	switch r.phase {
	case starting:
		return errUnanswered
	case holding:
		return r.start()
	case sent:
		r.until, r.seen = time.Now().Add(answerWithin), nil
		return r.check()
	case pausing:
		if time.Now().Before(r.until) {
			return r.check()
		}
		r.refused()
	case checking:
		if r.seen == nil {
			return errors.New("the device did not say whether it took the change")
		}
		r.refused()
	case idle:
	}
	return nil
}

// check asks whether the device took the change.
func (r *connection) check() error {
	r.asked = time.Now()
	r.wait(checking, time.Until(r.until))
	return r.link.ask()
}

func (r *connection) refused() {
	r.finish(fmt.Errorf("the device did not take the change; it reports %s", strings.Join(r.seen, ", ")))
}

func (r *connection) finish(err error) {
	done := r.order.Done
	r.phase, r.order = idle, home.Command{}
	r.due.Stop()
	done(err)
}
