// Package login signs Hearth in to online accounts and makes the requests that need it. It knows no service by name.
package login

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

// Provider is a service with a sign-in, as the service documents it.
type Provider struct {
	ID, Title         string
	NeedsSecret       bool
	AuthURL, TokenURL string
	Scopes            []string // all must be granted
	Params            url.Values
	Lasts             time.Duration // how long a sign-in lasts at most; zero is until it is revoked
	Hosts             []string      // of the API; no other host ever gets a token
}

// App is Hearth's own registration with a provider.
type App struct {
	Provider
	ClientID, Secret string
}

// Logins holds every sign-in.
type Logins struct {
	file  string
	apps  map[string]App
	plain *http.Client // unsigned, for the token addresses
	log   *slog.Logger

	mu       sync.Mutex
	saved    map[string]saved
	tokens   map[string]*token
	pending  map[string]pending // by state
	onChange func(home.Account)

	telling sync.Mutex // keeps the last call of onChange the newest
}

// token is what is known about an account's access since the start.
type token struct {
	access  string
	expires time.Time // zero is unknown
	unsaved bool      // the refresh token was replaced, but is not on the disk yet
	running *renewal
}

type renewal struct {
	done   chan struct{}
	access string // empty when a new sign-in came first
	err    error
}

// New reads the saved sign-ins. A nil transport is the normal one.
func New(file string, apps []App, transport http.RoundTripper, log *slog.Logger) (*Logins, error) {
	if transport == nil {
		transport = http.DefaultTransport
	}
	l := &Logins{
		file: file, apps: map[string]App{}, plain: &http.Client{Transport: transport}, log: log,
		tokens: map[string]*token{}, pending: map[string]pending{},
	}
	for _, a := range apps {
		if _, twice := l.apps[a.ID]; twice || a.ID == "" {
			return nil, fmt.Errorf("the sign-in %q is missing its name or named twice", a.ID)
		}
		l.apps[a.ID] = a
		l.tokens[a.ID] = &token{}
	}
	var err error
	l.saved, err = load(file, log)
	return l, err
}

// Accounts lists the sign-ins by id.
func (l *Logins) Accounts() []home.Account {
	l.mu.Lock()
	defer l.mu.Unlock()
	var all []home.Account
	for _, id := range slices.Sorted(maps.Keys(l.apps)) {
		all = append(all, l.account(id))
	}
	return all
}

func (l *Logins) account(id string) home.Account {
	app, s := l.apps[id], l.saved[id]
	a := home.Account{ID: id, Title: app.Title, SignedIn: s.Refresh != "", Ever: !s.SignedIn.IsZero()}
	if a.SignedIn && app.Lasts > 0 {
		a.Ends = s.SignedIn.Add(app.Lasts)
	}
	return a
}

// OnChange names the function that hears of a sign-in and of its end. It replaces the one before.
func (l *Logins) OnChange(f func(home.Account)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.onChange = f
}

func (l *Logins) tell(id string) {
	l.telling.Lock()
	defer l.telling.Unlock()
	l.mu.Lock()
	f, a := l.onChange, l.account(id)
	l.mu.Unlock()
	if f != nil {
		f(a)
	}
}

// Client signs requests to the account's service. Without a sign-in they fail with home.ErrSignIn.
func (l *Logins) Client(id string) *http.Client {
	return &http.Client{Transport: signer{l, id}}
}

type signer struct {
	logins *Logins
	id     string
}

func (s signer) RoundTrip(r *http.Request) (*http.Response, error) {
	app, known := s.logins.apps[s.id]
	if !known {
		closeBody(r)
		return nil, fmt.Errorf("no sign-in is called %q", s.id)
	}
	base := s.logins.plain.Transport
	if r.URL.Scheme != "https" || !slices.Contains(app.Hosts, r.URL.Host) {
		return base.RoundTrip(r)
	}
	access, err := s.logins.access(r.Context(), s.id, "")
	if err != nil {
		closeBody(r)
		return nil, err
	}
	answer, err := base.RoundTrip(sign(r, access))
	if err != nil || answer.StatusCode != http.StatusUnauthorized || r.Body != nil && r.GetBody == nil {
		return answer, err
	}

	// The token may have been withdrawn before its time, so a new one gets one try.
	answer.Body.Close()
	if access, err = s.logins.access(r.Context(), s.id, access); err != nil {
		return nil, err
	}
	again := sign(r, access)
	if r.GetBody != nil {
		if again.Body, err = r.GetBody(); err != nil {
			return nil, err
		}
	}
	return base.RoundTrip(again)
}

func sign(r *http.Request, access string) *http.Request {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+access)
	return r
}

func closeBody(r *http.Request) {
	if r.Body != nil {
		r.Body.Close()
	}
}

// early is how long before its end an access token is replaced, so that none ends on its way.
const early = time.Minute

// access gives a token that is not the refused one. Many callers share one renewal.
func (l *Logins) access(ctx context.Context, id, refused string) (string, error) {
	for {
		l.mu.Lock()
		t := l.tokens[id]
		if l.saved[id].Refresh == "" {
			l.mu.Unlock()
			return "", fmt.Errorf("%s: %w", l.apps[id].Title, home.ErrSignIn)
		}
		fresh := t.expires.IsZero() || time.Until(t.expires) > early
		if t.access != "" && t.access != refused && fresh && !t.unsaved {
			defer l.mu.Unlock()
			return t.access, nil
		}
		run := t.running
		if run == nil {
			run = &renewal{done: make(chan struct{})}
			t.running = run
			// A caller that gives up must not stop it: the service may already have replaced the refresh token.
			go l.renew(context.WithoutCancel(ctx), id, run)
		}
		l.mu.Unlock()
		select {
		case <-run.done:
			if run.err != nil {
				return "", run.err
			}
			if run.access != "" { // also when the service gave the refused one again, or this would never end
				return run.access, nil
			}
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

// Settle waits for the renewals that run, because a replaced refresh token that is not saved is lost.
func (l *Logins) Settle(ctx context.Context) error {
	for {
		var run *renewal
		l.mu.Lock()
		for _, t := range l.tokens {
			if t.running != nil {
				run = t.running
			}
		}
		l.mu.Unlock()
		if run == nil {
			return nil
		}
		select {
		case <-run.done:
		case <-ctx.Done():
			return fmt.Errorf("a sign-in was still being renewed: %w", ctx.Err())
		}
	}
}

// renew gets a new access token, and saves a replaced refresh token before anyone can use the access token.
func (l *Logins) renew(ctx context.Context, id string, run *renewal) {
	l.mu.Lock()
	app, t, used := l.apps[id], l.tokens[id], l.saved[id].Refresh
	unsaved := t.unsaved
	l.mu.Unlock()

	var got grant
	var err error
	if !unsaved {
		got, err = l.ask(ctx, app, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {used}})
	}

	l.mu.Lock()
	ended := false
	switch refused, _ := errors.AsType[*Refused](err); {
	case l.saved[id].Refresh != used:
		err = nil // a new sign-in came first, and its token counts
	case refused != nil && refused.Reason == "invalid_grant":
		ended = true
		s := l.saved[id]
		s.Refresh = ""
		l.saved[id] = s
		t.access, t.unsaved = "", false
		if failed := l.save(); failed != nil {
			l.log.Error("the end of a sign-in could not be saved", "account", id, "error", failed)
		}
		l.log.Warn("signed out by the service", "account", id)
		err = fmt.Errorf("%s: %w: %w", app.Title, home.ErrSignIn, err)
	case err != nil:
		err = fmt.Errorf("renewing the sign-in to %s: %w", app.Title, err)
	default:
		if !unsaved {
			t.access, t.expires = got.Access, got.expires()
			if got.Refresh != "" && got.Refresh != used {
				s := l.saved[id]
				s.Refresh = got.Refresh
				l.saved[id] = s
				t.unsaved = true
			}
		}
		if t.unsaved {
			if err = l.save(); err == nil {
				t.unsaved = false
			}
		}
		if err == nil {
			run.access = t.access
		}
	}
	t.running, run.err = nil, err
	l.mu.Unlock()
	close(run.done)
	if ended {
		// The caller may be a driver that the listener wants to stop, so neither waits for the other.
		go l.tell(id)
	}
}
