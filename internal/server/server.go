// Package server is the only way in from the network: the event stream, the commands, album art, the sign-ins and the
// files of the web app.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/saanuregh/hearth/internal/hub"
)

const (
	headerWithin  = 10 * time.Second
	requestWithin = 15 * time.Second
	answerWithin  = time.Minute      // the event stream sets its own
	programWithin = 10 * time.Minute // for the 4 MB of the app on a slow device
	idleFor       = 2 * time.Minute
	stopWithin    = 2 * time.Second // also for connections that a browser opened ahead and never used
)

// SignIns starts and finishes a sign-in. *login.Logins does it with the real services.
type SignIns interface {
	// Start gives the address to send the browser to. from comes back from From, by the state in that address.
	Start(account, redirect, from string) (string, error)
	From(state string) (from string, found bool)
	Finish(ctx context.Context, account string, query url.Values) error
}

// Options is what a server is made from.
type Options struct {
	Hub     *hub.Hub
	SignIns SignIns
	HTTP    *http.Client // for album art, without any sign-in
	Name    string       // the host name it answers to on an address, besides localhost; "" is none
	Log     *slog.Logger
}

// Server is Hearth on the network.
type Server struct {
	Options
	web *web
	art pictures

	stopping chan struct{}
	heard    atomic.Pointer[time.Time] // when the hub last published

	building sync.Mutex
	rev      uint64
	screens  map[string]*atomic.Pointer[frame] // the newest of each screen, by its id
}

// New makes a server. It answers once Run is called.
func New(o Options) (*Server, error) {
	files, err := embeddedApp()
	if err != nil {
		return nil, err
	}
	s := &Server{Options: o, web: files, art: pictures{client: o.HTTP}, stopping: make(chan struct{}), screens: map[string]*atomic.Pointer[frame]{}}
	for _, screen := range o.Hub.Snapshot().Screens {
		s.screens[screen.ID] = new(atomic.Pointer[frame])
	}
	if err := s.update(); err != nil {
		return nil, err
	}
	return s, nil
}

// Run answers on a listener until ctx ends, and closes it. It can run once.
func (s *Server) Run(ctx context.Context, l net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	var follower sync.WaitGroup
	follower.Go(func() { s.follow(ctx) })
	defer follower.Wait()
	defer cancel()

	web := &http.Server{
		Handler:           s.handler(l.Addr().Network() == "unix"),
		ReadHeaderTimeout: headerWithin, ReadTimeout: requestWithin, WriteTimeout: answerWithin, IdleTimeout: idleFor,
		ErrorLog: slog.NewLogLogger(s.Log.Handler(), slog.LevelWarn),
	}
	ended := make(chan error, 1)
	go func() { ended <- web.Serve(l) }()
	select {
	case err := <-ended:
		return fmt.Errorf("the web server ended: %w", err)
	case <-ctx.Done():
	}
	close(s.stopping)
	patience, enough := context.WithTimeout(context.Background(), stopWithin)
	defer enough()
	if err := web.Shutdown(patience); errors.Is(err, context.DeadlineExceeded) {
		web.Close() // whoever is left had their time
	} else if err != nil {
		return fmt.Errorf("stopping the web server: %w", err)
	}
	return nil
}

// handler answers on a socket, or on an address that any program and any web page on the network may try.
func (s *Server) handler(socket bool) http.Handler {
	routes := http.NewServeMux()
	routes.HandleFunc("GET /api/live", fromHere(s.live))
	routes.HandleFunc("POST /api/things/{id}", fromHere(s.change))
	routes.HandleFunc("GET /api/days/{month}", fromHere(s.days))
	routes.HandleFunc("GET /api/history", fromHere(s.history))
	routes.HandleFunc("GET /api/chart/{name}", fromHere(s.chart))
	routes.HandleFunc("GET /api/art/{id}", fromHere(s.picture))
	routes.HandleFunc("GET /manifest.webmanifest", s.manifest)
	routes.HandleFunc("GET /health", s.health)
	routes.HandleFunc("GET /login/{account}", fromHere(s.startSignIn))
	routes.HandleFunc("GET /login/{account}/callback", s.finishSignIn)
	routes.HandleFunc("GET /", s.app)

	sameSite := http.NewCrossOriginProtection()
	sameSite.SetDenyHandler(http.HandlerFunc(elsewhere))
	all := sameSite.Handler(routes)
	if !socket {
		all = s.named(all)
	}
	return secured(all)
}

func elsewhere(w http.ResponseWriter, _ *http.Request) {
	refuse(w, http.StatusForbidden, "requests from other sites are not accepted")
}

// fromHere also refuses what http.CrossOriginProtection lets through: a GET that another site makes, such as an image.
func fromHere(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			elsewhere(w, r)
			return
		}
		next(w, r)
	}
}

// named refuses names that nobody gave Hearth. A web page can point its own name at this address, and a browser then takes
// the page and Hearth for one site. No header can vouch for a name, because such a page can send any.
func (s *Server) named(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := (&url.URL{Host: r.Host}).Hostname()
		known := net.ParseIP(host) != nil || strings.EqualFold(host, "localhost") || s.Name != "" && strings.EqualFold(host, s.Name)
		if !known {
			http.Error(w, "Hearth does not answer to this name. Use its IP address, or start it with --name and this name.", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

var policy = strings.Join([]string{
	"default-src 'self'",
	"script-src 'self' 'wasm-unsafe-eval'",
	"style-src 'self' 'unsafe-inline'",
	"img-src 'self' blob: data:",
	"font-src 'self' data: blob:",
	"connect-src 'self'",
	"frame-ancestors 'none'",
	"base-uri 'none'",
	"form-action 'self'",
}, "; ")

func secured(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", policy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		if strings.HasPrefix(r.URL.Path, "/login/") {
			h.Set("Referrer-Policy", "no-referrer") // the address may hold a code
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// answer sends JSON that only counts now.
func answer(w http.ResponseWriter, status int, body any) {
	data, err := json.Marshal(body)
	if err != nil {
		panic(err) // every body is one of our own types; net/http logs it and ends this one request
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(data)
}

func refuse(w http.ResponseWriter, status int, reason string) {
	answer(w, status, map[string]string{"error": reason})
}
