package tuya

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/saanuregh/hearth/internal/tuya/wire"
)

const port = "6668"

// dialer has the shape of net.Dialer.DialContext.
type dialer func(ctx context.Context, network, address string) (net.Conn, error)

// link is an open connection and what was asked on it.
type link struct {
	conn    *wire.Conn
	release func() bool
	version string
	device  string
	points  []int // the data points that matter; a query by list names them

	listed  bool // the device refused the normal query
	owed    int  // queries without an answer
	acked   bool // the last query was acknowledged without values, which then follow as a report
	askedAt time.Time

	frames chan wire.Frame // closed at the end of the connection
	err    error           // why it ended, once frames is closed
}

func open(ctx context.Context, dial dialer, s settings, key string, points []int) (*link, error) {
	dialing, cancel := context.WithTimeout(ctx, wire.Patience)
	defer cancel()
	c, err := dial(dialing, "tcp", net.JoinHostPort(s.Address, port))
	if err != nil {
		return nil, &unreachable{err}
	}
	release := context.AfterFunc(ctx, func() { c.Close() })
	conn, err := wire.Open(c, s.Version, key)
	if err != nil {
		release()
		c.Close()
		if ctx.Err() != nil { // closing it looks like a refused key otherwise
			return nil, ctx.Err()
		}
		return nil, err
	}
	l := &link{conn: conn, release: release, version: s.Version, device: s.Device, points: points, frames: make(chan wire.Frame, 16)}
	go func() {
		defer close(l.frames)
		for {
			f, err := conn.Read()
			if err != nil {
				l.err = err
				return
			}
			l.frames <- f
		}
	}()
	return l, nil
}

// unreachable is a device that takes no connection, whatever the version and key.
type unreachable struct{ err error }

func (u *unreachable) Error() string { return "connecting: " + u.err.Error() }

func (u *unreachable) Unwrap() error { return u.err }

// close ends the connection and waits for the reader.
func (l *link) close() {
	l.release()
	l.conn.Close()
	for range l.frames {
	}
}

func (l *link) send(command wire.Command, body any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	return l.conn.Write(wire.Frame{Command: command, Payload: b})
}

// addressed is the body of the older commands. Devices want every field, though the id is known to both sides.
type addressed struct {
	Gateway string      `json:"gwId,omitempty"`
	Device  string      `json:"devId"`
	User    string      `json:"uid"`
	Time    string      `json:"t"`
	Points  wire.Points `json:"dps,omitempty"`
}

func (l *link) addressed(p wire.Points) addressed {
	return addressed{Device: l.device, User: l.device, Time: strconv.FormatInt(time.Now().Unix(), 10), Points: p}
}

// query is the command that asks for all values.
func (l *link) query() wire.Command {
	switch {
	case l.listed:
		return wire.ControlNew
	case l.version == wire.V33:
		return wire.Query
	}
	return wire.QueryNew
}

func (l *link) control() wire.Command {
	if l.version == wire.V33 {
		return wire.Control
	}
	return wire.ControlNew
}

// ask asks for all values. take tells when they are there.
func (l *link) ask() error {
	if time.Since(l.askedAt) >= wire.Patience {
		l.owed = 0 // an answer that late never comes
	}
	l.owed++
	l.acked = false
	l.askedAt = time.Now()
	switch {
	case l.listed:
		list := wire.Points{}
		for _, id := range l.points {
			list[id] = "null"
		}
		return l.send(l.query(), l.addressed(list))
	case l.version == wire.V33:
		body := l.addressed(nil)
		body.Gateway = l.device
		return l.send(l.query(), body)
	}
	return l.send(l.query(), struct{}{})
}

// set asks the device to change values, all in one frame.
func (l *link) set(p wire.Points) error {
	if l.version == wire.V33 {
		return l.send(l.control(), l.addressed(p))
	}
	var body struct {
		Protocol int   `json:"protocol"`
		Time     int64 `json:"t"`
		Data     struct {
			Points wire.Points `json:"dps"`
		} `json:"data"`
	}
	body.Protocol, body.Time, body.Data.Points = 5, time.Now().Unix(), p
	return l.send(l.control(), body)
}

// refresh asks the device to measure again and report.
func (l *link) refresh(points []int) error {
	return l.send(wire.Refresh, struct {
		Points []int `json:"dpId"`
	}{points})
}

func (l *link) beat() error {
	return l.send(wire.Heartbeat, struct {
		Gateway string `json:"gwId"`
		Device  string `json:"devId"`
	}{l.device, l.device})
}

// take reads the values in a frame, and whether they answer every query so far. Sequence numbers do not help: 3.5 counts
// its own. When the device refuses the normal query, take asks again by list.
func (l *link) take(f wire.Frame) (points wire.Points, answered bool, err error) {
	points = wire.Reported(f.Payload)
	if l.owed == 0 {
		return points, false, nil
	}
	if len(points) == 0 {
		if f.Command != l.query() {
			return nil, false, nil
		}
		if !bytes.Contains(f.Payload, []byte("data unvalid")) {
			l.acked = true
			return nil, false, nil
		}
		if l.listed {
			l.owed = 0
			return nil, false, errRefused
		}
		l.listed, l.owed = true, 0
		return nil, false, l.ask()
	}
	if f.Command != l.query() && !l.acked && !l.whole(points) {
		return points, false, nil // a report that came between
	}
	l.owed--
	l.acked = false
	return points, l.owed == 0, nil
}

func (l *link) whole(p wire.Points) bool {
	for _, id := range l.points {
		if _, has := p[id]; !has {
			return false
		}
	}
	return true
}

// values asks and waits for the answer. It is for a link that nothing else reads from.
func (l *link) values() (wire.Points, error) {
	if err := l.ask(); err != nil {
		return nil, err
	}
	late := time.NewTimer(wire.Patience)
	defer late.Stop()
	for {
		select {
		case f, more := <-l.frames:
			if !more {
				return nil, l.err
			}
			if points, answered, err := l.take(f); err != nil || answered {
				return points, err
			}
		case <-late.C:
			return nil, errUnanswered
		}
	}
}

var (
	errUnanswered = fmt.Errorf("the device did not answer a query within %v", wire.Patience)
	errRefused    = errors.New("the device refuses both kinds of query")
)
