package miiotest

import (
	"fmt"
	"net"
	"os"
	"sync"
	"time"
)

// Network carries packets in memory, so that a device and its driver can run inside testing/synctest. It is the
// device's end; Dial makes a driver's end. Like UDP, it drops packets nobody has room for.
type Network struct {
	in     chan datagram
	closed chan struct{}
	close  func()

	mu      sync.Mutex
	clients map[client]*end
}

type datagram struct {
	from net.Addr
	data []byte
}

type client int

func (client) Network() string  { return "memory" }
func (c client) String() string { return fmt.Sprintf("client %d", int(c)) }

// NewNetwork makes a network for one device.
func NewNetwork() *Network {
	n := &Network{in: make(chan datagram, 64), closed: make(chan struct{}), clients: map[client]*end{}}
	n.close = sync.OnceFunc(func() { close(n.closed) })
	return n
}

// Dial connects to the device. Nothing is sent.
func (n *Network) Dial() net.Conn {
	n.mu.Lock()
	defer n.mu.Unlock()
	e := &end{network: n, address: client(len(n.clients) + 1), in: make(chan []byte, 64), closed: make(chan struct{})}
	e.close = sync.OnceFunc(func() { close(e.closed) })
	n.clients[e.address] = e
	return e
}

// ReadFrom returns the next packet from any driver.
func (n *Network) ReadFrom(p []byte) (int, net.Addr, error) {
	select {
	case d := <-n.in:
		return copy(p, d.data), d.from, nil
	case <-n.closed:
		return 0, nil, net.ErrClosed
	}
}

// WriteTo sends a packet to one driver.
func (n *Network) WriteTo(p []byte, to net.Addr) (int, error) {
	c, _ := to.(client)
	n.mu.Lock()
	e := n.clients[c]
	n.mu.Unlock()
	if e == nil {
		return 0, fmt.Errorf("nobody is at %v", to)
	}
	select {
	case e.in <- append([]byte(nil), p...):
	default:
	}
	return len(p), nil
}

// Close ends ReadFrom.
func (n *Network) Close() error { n.close(); return nil }

// LocalAddr is the device's address.
func (n *Network) LocalAddr() net.Addr { return client(0) }

// SetDeadline does nothing: a device waits for ever.
func (n *Network) SetDeadline(time.Time) error { return nil }

// SetReadDeadline does nothing.
func (n *Network) SetReadDeadline(time.Time) error { return nil }

// SetWriteDeadline does nothing.
func (n *Network) SetWriteDeadline(time.Time) error { return nil }

// end is a driver's end of the network.
type end struct {
	network *Network
	address client
	in      chan []byte
	closed  chan struct{}
	close   func()

	mu       sync.Mutex
	deadline time.Time // for the next Read; one that already waits does not see a change
}

func (e *end) Read(p []byte) (int, error) {
	e.mu.Lock()
	deadline := e.deadline
	e.mu.Unlock()
	var late <-chan time.Time
	if !deadline.IsZero() {
		late = time.After(time.Until(deadline))
	}
	select {
	case d := <-e.in:
		return copy(p, d), nil
	case <-e.closed:
		return 0, net.ErrClosed
	case <-late:
		return 0, os.ErrDeadlineExceeded
	}
}

func (e *end) Write(p []byte) (int, error) {
	select {
	case <-e.closed:
		return 0, net.ErrClosed
	default:
	}
	select {
	case e.network.in <- datagram{e.address, append([]byte(nil), p...)}:
	default:
	}
	return len(p), nil
}

func (e *end) Close() error         { e.close(); return nil }
func (e *end) LocalAddr() net.Addr  { return e.address }
func (e *end) RemoteAddr() net.Addr { return e.network.LocalAddr() }

func (e *end) SetDeadline(t time.Time) error { return e.SetReadDeadline(t) }

func (e *end) SetReadDeadline(t time.Time) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.deadline = t
	return nil
}

func (e *end) SetWriteDeadline(time.Time) error { return nil }
