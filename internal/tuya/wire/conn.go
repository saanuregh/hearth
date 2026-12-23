package wire

import (
	"bufio"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

// Patience is how long the other side may take for one step.
const Patience = 5 * time.Second

// Conn is one side of a connection. One goroutine may read while another writes.
type Conn struct {
	net    net.Conn
	in     *bufio.Reader
	seal   seal
	device bool
	seq    uint32
}

func newConn(c net.Conn, version, key string, device bool) (*Conn, error) {
	if len(key) != aes.BlockSize {
		return nil, fmt.Errorf("%w: it must have %d characters", home.ErrWrongKey, aes.BlockSize)
	}
	return &Conn{net: c, in: bufio.NewReader(c), seal: seal{version, []byte(key)}, device: device}, nil
}

// Open starts the client's side. From 3.4 on it agrees with the device on a key for this connection, which fails with
// home.ErrWrongKey, inside a home.UnprovenKey when the device did not show that it has another one. The caller closes c
// when Open fails.
func Open(c net.Conn, version, key string) (*Conn, error) {
	conn, err := newConn(c, version, key, false)
	if err != nil || version == V33 {
		return conn, err
	}
	if err := conn.net.SetReadDeadline(time.Now().Add(Patience)); err != nil {
		return nil, err
	}
	if err := conn.negotiate(); err != nil {
		err = fmt.Errorf("agreeing on a session key: %w", err)
		if _, unreadable := errors.AsType[*ErrUnreadable](err); unreadable || errors.Is(err, errOtherKey) {
			return nil, fmt.Errorf("%w: %w", home.ErrWrongKey, err)
		}
		// Devices do not say that a key is wrong: some hang up, some never answer.
		return nil, &home.UnprovenKey{Err: err}
	}
	return conn, conn.net.SetReadDeadline(time.Time{})
}

var errOtherKey = errors.New("the device holds another key")

func (c *Conn) negotiate() error {
	ours := make([]byte, 16)
	rand.Read(ours) // never fails
	if err := c.Write(Frame{Command: KeyStart, Payload: ours}); err != nil {
		return err
	}
	answer, err := c.await(KeyAnswer)
	if err != nil {
		return err
	}
	if len(answer) < len(ours)+sha256.Size {
		return errors.New("the answer is too short")
	}
	theirs, proof := answer[:len(ours)], answer[len(ours):len(ours)+sha256.Size]
	if !hmac.Equal(proof, sign(c.seal.key, ours)) {
		return errOtherKey
	}
	if err := c.Write(Frame{Command: KeyFinish, Payload: sign(c.seal.key, theirs)}); err != nil {
		return err
	}
	c.seal.key, err = sessionKey(c.seal.version, c.seal.key, ours, theirs)
	return err
}

func (c *Conn) await(command Command) ([]byte, error) {
	for {
		f, err := c.Read()
		if err != nil {
			return nil, err
		}
		if f.Command == command {
			return f.Payload, nil
		}
	}
}

func sessionKey(version string, key, client, device []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	mixed := make([]byte, len(client))
	for i := range mixed {
		mixed[i] = client[i] ^ device[i]
	}
	if version == V34 {
		return encrypt(block, mixed), nil
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return gcm.Seal(nil, client[:gcm.NonceSize()], mixed, nil)[:len(mixed)], nil
}

// Accept starts the device's side and waits until a client proved that it has the key. Like a device, it says nothing to
// one that has another.
func Accept(c net.Conn, version, key string) (*Conn, error) {
	conn, err := newConn(c, version, key, true)
	if err != nil || version == V33 {
		return conn, err
	}
	for {
		b, err := next(conn.in)
		if err != nil {
			return nil, err
		}
		start, err := conn.seal.decode(b, false)
		if err != nil || start.Command != KeyStart || len(start.Payload) != 16 {
			continue
		}
		ours := make([]byte, 16)
		rand.Read(ours) // never fails
		if err := conn.Write(Frame{Seq: start.Seq, Command: KeyAnswer, Payload: append(ours[:16:16], sign(conn.seal.key, start.Payload)...)}); err != nil {
			return nil, err
		}
		proof, err := conn.await(KeyFinish)
		if err != nil {
			return nil, err
		}
		if !hmac.Equal(proof, sign(conn.seal.key, ours)) {
			return nil, errors.New("the client holds another key")
		}
		conn.seal.key, err = sessionKey(version, conn.seal.key, start.Payload, ours)
		return conn, err
	}
}

// ErrUnreadable is a whole frame that does not open. The next one still can.
type ErrUnreadable struct{ Err error }

func (e *ErrUnreadable) Error() string { return "reading a frame: " + e.Err.Error() }

func (e *ErrUnreadable) Unwrap() error { return e.Err }

// Read waits for the next frame.
func (c *Conn) Read() (Frame, error) {
	b, err := next(c.in)
	if err != nil {
		return Frame{}, fmt.Errorf("reading: %w", err)
	}
	f, err := c.seal.decode(b, !c.device)
	if err != nil {
		return Frame{}, &ErrUnreadable{err}
	}
	return f, nil
}

// Write sends a frame. It numbers those of a client; a device answers with the number it was asked with.
func (c *Conn) Write(f Frame) error {
	if !c.device {
		c.seq++
		f.Seq = c.seq
	}
	b, err := c.seal.encode(f, c.device)
	if err != nil {
		return err
	}
	if err := c.net.SetWriteDeadline(time.Now().Add(Patience)); err != nil {
		return err
	}
	if _, err := c.net.Write(b); err != nil {
		return fmt.Errorf("writing: %w", err)
	}
	return nil
}

// Discard makes Close throw away what the other side has not received yet, instead of sending it later.
func (c *Conn) Discard() error {
	if tcp, ok := c.net.(interface{ SetLinger(seconds int) error }); ok {
		return tcp.SetLinger(0)
	}
	return nil
}

// Close ends the connection and makes a waiting Read return.
func (c *Conn) Close() error { return c.net.Close() }
