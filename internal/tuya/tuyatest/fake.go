// Package tuyatest is a Tuya device in software, for tests and the demo. It speaks 3.3, 3.4 and 3.5 and can be as awkward
// as real devices are.
//
// In memory, also inside testing/synctest, use Dial. For real clients use Serve. The driver always asks for port 6668, so
// several fakes on one machine each need an address of their own, such as 127.0.0.2:6668 and 127.0.0.3:6668.
package tuyatest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/tuya/wire"
)

// Options is what the device is and which habits it has.
type Options struct {
	Version string // wire.V33, wire.V34 or wire.V35
	Key     string // 16 characters
	Points  wire.Points

	Listed      bool                                      // refuses the normal query with "data unvalid" and wants a list of data points
	Quiet       bool                                      // acknowledges a command without reporting what it led to
	OnlyChanges bool                                      // reports only values that a command changed, not every value it named
	Bytewise    bool                                      // sends one byte at a time
	Delay       time.Duration                             // before each answer
	Stuck       []int                                     // data points that never change by command
	Slow        time.Duration                             // between acknowledging a command and carrying it out
	Rounds      func(id int, asked wire.Value) wire.Value // what it makes of a value; nil keeps it
}

// Received is one frame a client sent after the exchange of keys.
type Received struct {
	At      time.Time
	Command wire.Command
	Points  wire.Points // the ones it named; those of a query by list are null
}

// Fake is the device.
type Fake struct {
	options Options

	mu        sync.Mutex
	points    wire.Points
	received  []Received
	clients   map[*client]bool
	contacted bool
	silent    bool
	seq       uint32
}

// client is one connection. A device never waits for a slow client, so its answers go through a queue.
type client struct {
	conn *wire.Conn
	out  chan wire.Frame
}

// New makes a device that nobody has contacted.
func New(o Options) *Fake {
	return &Fake{options: o, points: maps.Clone(o.Points), clients: map[*client]bool{}}
}

// Serve answers on a listener until the context ends, and closes it.
func (f *Fake) Serve(ctx context.Context, l net.Listener) error {
	var open sync.WaitGroup
	defer open.Wait()
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("fake device: %w", err)
		}
		open.Go(func() {
			defer context.AfterFunc(ctx, func() { c.Close() })()
			f.serve(c)
		})
	}
}

// Dial connects in memory. It has the shape of net.Dialer.DialContext; the network and address do not matter. The
// connection lives until the client closes it.
func (f *Fake) Dial(ctx context.Context, _, _ string) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ours, theirs := net.Pipe()
	go f.serve(theirs)
	return ours, nil
}

// Get returns the present values.
func (f *Fake) Get() wire.Points {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.points)
}

// Set changes values as somebody at the device would, and reports them to every client.
func (f *Fake) Set(p wire.Points) {
	f.mu.Lock()
	defer f.mu.Unlock()
	maps.Copy(f.points, p)
	f.report(p)
}

// Silence makes the device stop answering for good. Its connections stay open.
func (f *Fake) Silence() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.silent = true
}

// Contacted tells whether anybody ever connected.
func (f *Fake) Contacted() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.contacted
}

// Received lists the frames so far, without those of the exchange of keys.
func (f *Fake) Received() []Received {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.received)
}

type bytewise struct{ net.Conn }

func (b bytewise) Write(p []byte) (int, error) {
	for i := range p {
		if _, err := b.Conn.Write(p[i : i+1]); err != nil {
			return i, err
		}
	}
	return len(p), nil
}

func (f *Fake) serve(c net.Conn) {
	defer c.Close()
	f.mu.Lock()
	f.contacted = true
	f.mu.Unlock()
	if f.options.Bytewise {
		c = bytewise{c}
	}
	conn, err := wire.Accept(c, f.options.Version, f.options.Key)
	if err != nil {
		return // the client left, or has another key; a device keeps no record either
	}
	me := &client{conn, make(chan wire.Frame, 256)}
	f.mu.Lock()
	f.clients[me] = true
	f.mu.Unlock()
	var writer sync.WaitGroup
	writer.Go(func() {
		for frame := range me.out {
			if conn.Write(frame) != nil {
				c.Close()
			}
		}
	})
	defer writer.Wait()
	defer func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		delete(f.clients, me)
		close(me.out)
	}()
	for {
		frame, err := conn.Read()
		var unreadable *wire.ErrUnreadable
		switch {
		case errors.Is(err, home.ErrWrongKey):
			f.answer(me, wire.Frame{Seq: frame.Seq, Command: wire.Status, Code: 1, Payload: []byte("parse data error")})
			continue
		case errors.As(err, &unreadable):
			continue
		case err != nil:
			return
		}
		f.handle(me, frame)
	}
}

func (f *Fake) handle(me *client, frame wire.Frame) {
	named := wire.Reported(frame.Payload)
	if frame.Command == wire.Refresh {
		var body struct{ DpID []int }
		if json.Unmarshal(frame.Payload, &body) == nil {
			named = wire.Points{}
			for _, id := range body.DpID {
				named[id] = "null"
			}
		}
	}
	f.mu.Lock()
	f.received = append(f.received, Received{time.Now(), frame.Command, named})
	f.mu.Unlock()
	time.Sleep(f.options.Delay)

	done := wire.Frame{Seq: frame.Seq, Command: frame.Command}
	switch frame.Command {
	case wire.Heartbeat:
		f.answer(me, done)
	case wire.Query, wire.QueryNew:
		if f.options.Listed {
			done.Code, done.Payload = 1, []byte("json obj data unvalid")
		} else {
			done.Payload = body(map[string]any{"dps": f.Get()})
		}
		f.answer(me, done)
	case wire.Refresh:
		f.answer(me, done)
		f.reportKnown(named)
	case wire.Control, wire.ControlNew:
		f.answer(me, done)
		if asksOnly(named) {
			f.reportKnown(named)
			return
		}
		if f.options.Slow > 0 {
			time.AfterFunc(f.options.Slow, func() { f.command(named) })
			return
		}
		f.command(named)
	}
}

func asksOnly(p wire.Points) bool {
	for _, v := range p {
		if v != "null" {
			return false
		}
	}
	return true
}

// command changes the values a device like this has; others are ignored without a word, as devices do.
func (f *Fake) command(asked wire.Points) {
	f.mu.Lock()
	defer f.mu.Unlock()
	tell := wire.Points{}
	for id, v := range asked {
		old, has := f.points[id]
		if !has || slices.Contains(f.options.Stuck, id) || f.silent {
			continue
		}
		if f.options.Rounds != nil {
			v = f.options.Rounds(id, v)
		}
		f.points[id] = v
		if v != old || !f.options.OnlyChanges {
			tell[id] = v
		}
	}
	if !f.options.Quiet {
		f.report(tell)
	}
}

func (f *Fake) reportKnown(ids wire.Points) {
	f.mu.Lock()
	defer f.mu.Unlock()
	known := wire.Points{}
	for id := range ids {
		if v, has := f.points[id]; has {
			known[id] = v
		}
	}
	f.report(known)
}

// report pushes values to every client. The caller holds the lock.
func (f *Fake) report(p wire.Points) {
	if len(p) == 0 {
		return
	}
	text := map[string]any{"dps": p, "t": time.Now().Unix()}
	if f.options.Version != wire.V33 {
		text = map[string]any{"protocol": 4, "t": time.Now().Unix(), "data": map[string]any{"dps": p}}
	}
	for c := range f.clients {
		f.send(c, wire.Frame{Command: wire.Status, Payload: body(text)})
	}
}

func (f *Fake) answer(c *client, frame wire.Frame) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.send(c, frame)
}

func (f *Fake) send(c *client, frame wire.Frame) {
	if f.silent {
		return
	}
	if f.options.Version == wire.V35 { // it counts its own frames instead of repeating the client's number
		f.seq++
		frame.Seq = 1000 + f.seq
	}
	select {
	case c.out <- frame:
	default: // the client reads nothing; it finds the values with its next query
	}
}

func body(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // the values are JSON already
	}
	return b
}
