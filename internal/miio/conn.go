package miio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

const (
	port     = "54321"
	attempts = 3 // each waits a second longer than the one before
)

var errSilent = errors.New("the device does not answer")

type dialer func(ctx context.Context, address string) (net.Conn, error)

func dialUDP(ctx context.Context, address string) (net.Conn, error) {
	return new(net.Dialer).DialContext(ctx, "udp", net.JoinHostPort(address, port))
}

// conn is a conversation with one device: one request at a time.
type conn struct {
	raw    net.Conn
	codec  *codec
	device uint32
	stamp  uint32    // of the device, seconds since it started
	at     time.Time // when stamp was true
	id     int
	proven bool // the device answered a request, so the token is right
}

// connect says hello. The end of ctx closes the connection, which also ends a call that waits.
func connect(ctx context.Context, dial dialer, address, token string) (*conn, error) {
	codec, err := newCodec(token)
	if err != nil {
		return nil, err
	}
	raw, err := dial(ctx, address)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	context.AfterFunc(ctx, func() { raw.Close() })
	// A device may take a repeated id for a repeated request, so a new connection does not start at the same one.
	c := &conn{raw: raw, codec: codec, id: rand.IntN(maxID)}
	for try := range attempts {
		if err = c.hello(wait(try)); !errors.Is(err, os.ErrDeadlineExceeded) {
			break
		}
	}
	if err != nil {
		raw.Close()
		return nil, explain(ctx, err)
	}
	return c, nil
}

// maxID keeps ids short; whether a device accepts long ones is not documented.
const maxID = 9999

func wait(try int) time.Duration { return time.Duration(try+1) * time.Second }

// explain puts the reason in front of what the closed or silent socket said.
func explain(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return fmt.Errorf("%w: %w", errSilent, err)
	}
	return err
}

func (c *conn) hello(wait time.Duration) error {
	return c.exchange(helloPacket, wait, func(packet []byte) (bool, error) {
		if !framed(packet) || len(packet) != headerSize {
			return false, nil
		}
		c.sync(packet)
		return true, nil
	})
}

func (c *conn) sync(packet []byte) {
	c.device, c.stamp = identity(packet)
	c.at = time.Now()
}

// exchange sends a packet and reads until one is accepted, or the time is over.
func (c *conn) exchange(packet []byte, wait time.Duration, accept func([]byte) (bool, error)) error {
	if err := c.raw.SetReadDeadline(time.Now().Add(wait)); err != nil {
		return fmt.Errorf("set the time to wait: %w", err)
	}
	if _, err := c.raw.Write(packet); err != nil {
		return fmt.Errorf("send: %w", err)
	}
	buffer := make([]byte, 1<<16)
	for {
		n, err := c.raw.Read(buffer)
		if err != nil {
			return fmt.Errorf("receive: %w", err)
		}
		if ok, err := accept(buffer[:n]); ok || err != nil {
			return err
		}
	}
}

// refusal is a request the device understood and did not carry out. Its message may repeat the request, so only the
// code is kept.
type refusal struct{ code int }

func (r *refusal) Error() string {
	return fmt.Sprintf("the device refused the request with code %d", r.code)
}

// call sends one request and decodes its result.
func (c *conn) call(ctx context.Context, method string, params, result any) error {
	if err := c.request(method, params, result); err != nil {
		return explain(ctx, err)
	}
	return nil
}

func (c *conn) request(method string, params, result any) error {
	c.id = c.id%maxID + 1
	payload, err := json.Marshal(struct {
		ID     int    `json:"id"`
		Method string `json:"method"`
		Params any    `json:"params"`
	}{c.id, method, params})
	if err != nil {
		return fmt.Errorf("write the request: %w", err)
	}
	var answer struct {
		ID     int             `json:"id"`
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	accept := func(packet []byte) (bool, error) {
		text, err := c.codec.open(packet)
		if err != nil {
			return false, nil // the same as no answer: a late hello, or another token
		}
		answer.ID, answer.Result, answer.Error = 0, nil, nil
		if err := json.Unmarshal(text, &answer); err != nil {
			return false, fmt.Errorf("read the answer: %w", err)
		}
		if answer.ID != c.id {
			return false, nil // a late answer to an earlier request
		}
		c.sync(packet)
		return true, nil
	}
	awake := false
	for try := range attempts {
		if try == attempts-1 {
			// After a restart the device counts from zero and ignores the old stamp.
			awake = c.hello(wait(0)) == nil
		}
		stamp := c.stamp + uint32(time.Since(c.at)/time.Second)
		err = c.exchange(c.codec.seal(c.device, stamp, payload), wait(try), accept)
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			break
		}
	}
	if errors.Is(err, os.ErrDeadlineExceeded) && awake && !c.proven {
		return fmt.Errorf("the device answers a hello but no request: %w", home.ErrWrongKey)
	}
	if err != nil {
		return err
	}
	c.proven = true
	if answer.Error != nil {
		return &refusal{answer.Error.Code}
	}
	if err := json.Unmarshal(answer.Result, result); err != nil {
		return fmt.Errorf("read the result: %w", err)
	}
	return nil
}
