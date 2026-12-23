package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/saanuregh/hearth/internal/config"
	"github.com/saanuregh/hearth/internal/fake"
	"github.com/saanuregh/hearth/internal/google"
	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/home/drivertest"
	"github.com/saanuregh/hearth/internal/hub"
	"github.com/saanuregh/hearth/internal/login"
	"github.com/saanuregh/hearth/internal/spotify"
	"github.com/saanuregh/hearth/internal/view"
)

// pipes is a network in memory without any buffer, so that a client that does not read is felt at once.
type pipes struct {
	network string
	calls   chan net.Conn
	closed  chan struct{}
	close   func()
}

func newPipes(network string) *pipes {
	p := &pipes{network: network, calls: make(chan net.Conn), closed: make(chan struct{})}
	p.close = sync.OnceFunc(func() { close(p.closed) })
	return p
}

func (p *pipes) Accept() (net.Conn, error) {
	select {
	case c := <-p.calls:
		return c, nil
	case <-p.closed:
		return nil, net.ErrClosed
	}
}

func (p *pipes) Close() error   { p.close(); return nil }
func (p *pipes) Addr() net.Addr { return &net.UnixAddr{Name: "pipes", Net: p.network} }

func (p *pipes) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	ours, theirs := net.Pipe()
	select {
	case p.calls <- theirs:
		return ours, nil
	case <-p.closed:
		return nil, net.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// rig is a hub with scripted lamps and plugs, the real drivers of Google and Spotify on the fake services, and a server.
type rig struct {
	*testing.T
	hub      *hub.Hub
	server   *Server
	lamp     *drivertest.Script
	silent   *drivertest.Script
	services *fake.Services
	logins   *login.Logins
	client   *http.Client

	stopHub, stopServer func() error
}

// inBubble runs a test with a clock that only moves when everything waits.
func inBubble(t *testing.T, test func(*testing.T, *rig)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) { test(t, newRig(t)) })
}

func lampAt(level int) home.State {
	return home.State{Settings: home.Settings{On: new(true), Level: &level}}
}

func newRig(t *testing.T) *rig { return newRigOn(t, "unix") }

func newRigOn(t *testing.T, network string) *rig {
	t.Helper()
	r := &rig{T: t, services: fake.New(time.Now), client: &http.Client{}}
	quiet := slog.New(slog.DiscardHandler)
	c := &config.Config{House: home.House{Place: home.Place{Zone: time.UTC}}, Groups: map[string]config.Group{}}
	add := func(id string, kind home.Kind, caps home.Caps, change func(*config.Thing)) {
		thing := config.Thing{ID: id, Name: id, Kind: kind, Caps: caps, Decode: func(any) error { return nil }}
		if change != nil {
			change(&thing)
		}
		c.Things = append(c.Things, thing)
	}
	script := func(id string, caps home.Caps, start home.State, change func(*config.Thing)) *drivertest.Script {
		s := &drivertest.Script{Can: caps, Start: start}
		add(id, s.Kind("script"), caps, change)
		return s
	}
	dims := home.Caps{Class: home.Light, Switch: true, Dim: true}
	plug := home.Caps{Class: home.Plug, Switch: true, Readings: []home.Quantity{home.Power}}
	running := home.State{Settings: home.Settings{On: new(true)}, Readings: map[home.Quantity]float64{home.Power: 60}}
	r.lamp = script("lamp", dims, lampAt(45), nil)
	r.silent = script("far", dims, lampAt(45), nil)
	r.silent.Mute = true
	script("pc", plug, running, func(t *config.Thing) { t.Confirm = "Unsaved work is lost" })
	script("router", plug, running, func(t *config.Thing) { t.Locked = "Always on" })
	add("calendar", google.Calendar, home.Caps{Class: home.Other, Agenda: true}, nil)
	add("music", spotify.Player, home.Caps{Class: home.Other, Media: true}, nil)
	screen := home.Screen{
		Rows:  []home.Row{{ID: "lamp", Name: "lamp", Things: []string{"lamp"}}, {ID: "far", Name: "far", Things: []string{"far"}}},
		Moods: []home.Mood{{ID: "late-film", Name: "Film", Sets: map[string]home.Settings{"lamp": {Level: new(20)}}}},
		Plugs: []string{"pc", "router"}, Music: "music", Graphs: []home.Source{{Quantity: home.Power}},
	}
	hall := home.Screen{ID: "hall", Name: "Hall", Rows: screen.Rows[:1], Plugs: screen.Plugs, Kiosk: true}
	c.Screens, c.Moods, c.Graphs = []home.Screen{screen, hall}, screen.Moods, screen.Graphs

	var err error
	apps := []login.App{{Provider: google.SignIn, ClientID: "id", Secret: "secret"}, {Provider: spotify.SignIn, ClientID: "id"}}
	if r.logins, err = login.New(filepath.Join(t.TempDir(), "logins.json"), apps, r.services, quiet); err != nil {
		t.Fatal(err)
	}
	clients := map[string]*http.Client{
		"": {Transport: r.services}, "google": r.logins.Client("google"), "spotify": r.logins.Client("spotify"),
	}
	if r.hub, err = hub.New(hub.Options{Config: c, Clients: clients, Log: quiet}); err != nil {
		t.Fatal(err)
	}
	r.logins.OnChange(r.hub.SetAccount)
	for _, a := range r.logins.Accounts() {
		r.hub.SetAccount(a)
	}
	r.server, err = New(Options{Name: "home.example.com", Hub: r.hub, SignIns: r.logins, HTTP: clients[""], Log: quiet})
	if err != nil {
		t.Fatal(err)
	}
	line := newPipes(network)
	r.stopHub = inBackground(r.hub.Run)
	r.stopServer = inBackground(func(ctx context.Context) error { return r.server.Run(ctx, line) })
	wires := &http.Transport{DialContext: line.dial, DisableCompression: true}
	r.client = &http.Client{Transport: wires, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	t.Cleanup(func() {
		wires.CloseIdleConnections()
		if err := errors.Join(r.stopServer(), r.stopHub()); err != nil {
			t.Error(err)
		}
	})
	synctest.Wait()
	return r
}

// inBackground starts something and gives the function that ends it and waits.
func inBackground(run func(context.Context) error) func() error {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- run(ctx) }()
	return sync.OnceValue(func() error { cancel(); return <-done })
}

type reply struct {
	*http.Response
	body string
}

func (r *rig) ask(method, path, body string, headers ...string) reply {
	r.Helper()
	q, err := http.NewRequestWithContext(r.Context(), method, "http://hearth.example.com"+path, strings.NewReader(body))
	if err != nil {
		r.Fatal(err)
	}
	if method == http.MethodPost {
		q.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i < len(headers); i += 2 {
		q.Header.Set(headers[i], headers[i+1])
		if headers[i] == "Host" {
			q.Host = headers[i+1]
		}
	}
	a, err := r.client.Do(q)
	if err != nil {
		r.Fatalf("%s %s: %v", method, path, err)
	}
	defer a.Body.Close()
	text, err := io.ReadAll(a.Body)
	if err != nil {
		r.Fatalf("%s %s: %v", method, path, err)
	}
	return reply{a, string(text)}
}

func (r *rig) wants(status int, method, path, body string, headers ...string) reply {
	r.Helper()
	a := r.ask(method, path, body, headers...)
	if a.StatusCode != status {
		r.Errorf("%s %s %s gives %d, want %d: %s", method, path, body, a.StatusCode, status, a.body)
	}
	return a
}

func decoded[T any](t testing.TB, text string) (v T) {
	t.Helper()
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatalf("%v in %q", err, text)
	}
	return v
}

// stream is an open event stream.
type stream struct {
	t     testing.TB
	lines *bufio.Reader
	close func()
}

func (r *rig) live() *stream { r.Helper(); return r.liveAt("/api/live") }

func (r *rig) liveAt(path string) *stream {
	r.Helper()
	a, err := r.client.Get("http://hearth.example.com" + path)
	if err != nil {
		r.Fatal(err)
	}
	if kind := a.Header.Get("Content-Type"); a.StatusCode != http.StatusOK || kind != "text/event-stream" {
		r.Fatalf("the stream answers %s with %q", a.Status, kind)
	}
	s := &stream{r.T, bufio.NewReader(a.Body), func() { a.Body.Close() }}
	r.Cleanup(s.close)
	return s
}

func (s *stream) next() (event, data string, err error) {
	for {
		line, err := s.lines.ReadString('\n')
		if err != nil {
			return "", "", err
		}
		switch line = strings.TrimSuffix(line, "\n"); {
		case line == "":
			return event, data, nil
		case strings.HasPrefix(line, "event: "):
			event = line[len("event: "):]
		case strings.HasPrefix(line, "data: "):
			data = line[len("data: "):]
		default:
			s.t.Fatalf("a strange line in the stream: %q", line)
		}
	}
}

// view reads up to the next view.
func (s *stream) view() view.View {
	s.t.Helper()
	for {
		event, data, err := s.next()
		if err != nil {
			s.t.Fatal(err)
		}
		if event == "view" {
			return decoded[view.View](s.t, data)
		}
	}
}

func level(v view.View) int { return v.Rows[0].Level }
