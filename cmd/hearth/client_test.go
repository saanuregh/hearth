package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/saanuregh/hearth/internal/view"
)

// written collects what several goroutines write.
type written struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (w *written) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.text.Write(p)
}

func (w *written) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.text.String()
}

// browser asks a running Hearth, over TCP or a socket.
type browser struct {
	*testing.T
	client *http.Client
	base   string
	seen   *written // everything Hearth sent
}

func newBrowser(t *testing.T, network, address string) *browser {
	wires := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, network, address)
	}}
	t.Cleanup(wires.CloseIdleConnections)
	base := "http://hearth"
	if network == "tcp" {
		base = "http://" + address
	}
	stay := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &browser{t, &http.Client{Transport: wires, CheckRedirect: stay}, base, &written{}}
}

func (b *browser) ask(method, path, body string) (*http.Response, string) {
	b.Helper()
	r, err := http.NewRequestWithContext(b.Context(), method, b.base+path, strings.NewReader(body))
	if err != nil {
		b.Fatal(err)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	a, err := b.client.Do(r)
	if err != nil {
		b.Fatal(err)
	}
	defer a.Body.Close()
	data, err := io.ReadAll(io.TeeReader(a.Body, b.seen))
	if err != nil {
		b.Fatal(err)
	}
	a.Header.Write(b.seen)
	return a, string(data)
}

// until reads the event stream up to a view that fits.
func (b *browser) until(what string, fits func(view.View) bool) view.View {
	b.Helper()
	ctx, cancel := context.WithTimeout(b.Context(), 20*time.Second)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, b.base+"/api/live", nil)
	if err != nil {
		b.Fatal(err)
	}
	a, err := b.client.Do(r)
	if err != nil {
		b.Fatal(err)
	}
	defer a.Body.Close()
	lines := bufio.NewScanner(io.TeeReader(a.Body, b.seen))
	lines.Buffer(nil, 1<<20)
	last := ""
	for lines.Scan() {
		data, ok := strings.CutPrefix(lines.Text(), "data: ")
		if !ok || data == "{}" {
			continue
		}
		var v view.View
		if err := json.Unmarshal([]byte(data), &v); err != nil {
			b.Fatal(err)
		}
		if last = data; fits(v) {
			return v
		}
	}
	b.Fatalf("never seen: %s (%v). The last view: %s", what, lines.Err(), last)
	return view.View{}
}
