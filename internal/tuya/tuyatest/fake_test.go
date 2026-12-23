package tuyatest

import (
	"context"
	"errors"
	"maps"
	"net"
	"testing"

	"github.com/saanuregh/hearth/internal/tuya/wire"
)

func TestServe(t *testing.T) {
	const key = "0123456789abcdef"
	fake := New(Options{Version: wire.V35, Key: key, Points: wire.Points{1: wire.Of(true)}})
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ended := make(chan error, 1)
	go func() { ended <- fake.Serve(ctx, l) }()

	c, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	conn, err := wire.Open(c, wire.V35, key)
	if err != nil {
		t.Fatal(err)
	}
	reads := func(want wire.Points) {
		t.Helper()
		f, err := conn.Read()
		if got := wire.Reported(f.Payload); err != nil || !maps.Equal(got, want) {
			t.Errorf("read %v, %v; want %v", got, err, want)
		}
	}
	if err := conn.Write(wire.Frame{Command: wire.QueryNew, Payload: []byte("{}")}); err != nil {
		t.Fatal(err)
	}
	reads(wire.Points{1: wire.Of(true)})
	fake.Set(wire.Points{1: wire.Of(false)})
	reads(wire.Points{1: wire.Of(false)})

	cancel()
	if err := <-ended; !errors.Is(err, context.Canceled) {
		t.Errorf("Serve ended with %v", err)
	}
	if _, err := conn.Read(); err == nil {
		t.Error("the connection outlived Serve")
	}
}
