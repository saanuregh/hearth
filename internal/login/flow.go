package login

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	startLasts = 10 * time.Minute
	startsKept = 5
)

// pending is a sign-in between Start and Finish.
type pending struct {
	id, redirect, verifier string
	from                   string // what From gives back
	until                  time.Time
}

// ErrNoAccount is the answer to a name that no sign-in has. It does not repeat the name, which may come from anyone.
var ErrNoAccount = errors.New("Hearth has no such account")

// Failure is why a sign-in did not work, as a sentence for the owner. The cause is wrapped.
type Failure struct {
	Text string
	Err  error
}

func (f *Failure) Error() string { return f.Text }

func (f *Failure) Unwrap() error { return f.Err }

// grant is what a token address answers.
type grant struct {
	Access  string  `json:"access_token"`
	Refresh string  `json:"refresh_token"`
	Scope   *string `json:"scope"`
	Seconds int     `json:"expires_in"`
}

func (g grant) expires() time.Time {
	if g.Seconds <= 0 {
		return time.Time{}
	}
	return time.Now().Add(time.Duration(g.Seconds) * time.Second)
}

// covers reports whether everything asked for was granted. A service that names no scopes granted all of them (RFC 6749, 5.1).
func (g grant) covers(scopes []string) bool {
	if g.Scope == nil {
		return true
	}
	granted := strings.Fields(*g.Scope)
	return !slices.ContainsFunc(scopes, func(s string) bool { return !slices.Contains(granted, s) })
}

// Start gives the address of the service's own sign-in page. The service sends the browser back to redirect. from is where
// the sign-in was started, for From.
func (l *Logins) Start(id, redirect, from string) (string, error) {
	app, known := l.apps[id]
	if !known {
		return "", ErrNoAccount
	}
	if app.ClientID == "" || app.NeedsSecret && app.Secret == "" {
		return "", &Failure{Text: app.Title + " needs a client id in Hearth's config, and its secret in the secrets file."}
	}
	if u, err := url.Parse(redirect); err != nil || !u.IsAbs() || u.Host == "" {
		return "", fmt.Errorf("%q is not a whole address to come back to", redirect)
	}
	address, err := url.Parse(app.AuthURL)
	if err != nil {
		return "", fmt.Errorf("the sign-in address of %s: %w", app.Title, err)
	}
	state, verifier := random(), random()
	challenge := sha256.Sum256([]byte(verifier))
	query := url.Values{}
	maps.Copy(query, app.Params)
	for k, v := range map[string]string{
		"response_type": "code", "client_id": app.ClientID, "redirect_uri": redirect, "state": state,
		"scope": strings.Join(app.Scopes, " "), "code_challenge_method": "S256",
		"code_challenge": base64.RawURLEncoding.EncodeToString(challenge[:]),
	} {
		query.Set(k, v)
	}
	address.RawQuery = query.Encode()

	l.mu.Lock()
	defer l.mu.Unlock()
	maps.DeleteFunc(l.pending, func(_ string, p pending) bool { return !time.Now().Before(p.until) })
	for len(l.pending) >= startsKept {
		delete(l.pending, slices.MinFunc(slices.Collect(maps.Keys(l.pending)), func(a, b string) int {
			return l.pending[a].until.Compare(l.pending[b].until)
		}))
	}
	l.pending[state] = pending{id: id, redirect: redirect, verifier: verifier, from: from, until: time.Now().Add(startLasts)}
	return address.String(), nil
}

// From tells where the sign-in with a state was started, until Finish ends it. It is not found when it is too old, or when
// Hearth was started again.
func (l *Logins) From(state string) (from string, found bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	p, found := l.pending[state]
	return p.from, found
}

func random() string {
	b := make([]byte, 32)
	rand.Read(b) // never fails, by its documentation
	return base64.RawURLEncoding.EncodeToString(b)
}

// codes are the error names a service may send back; anything else in the address is not repeated.
var codes = regexp.MustCompile(`^[a-z_]{1,40}$`)

// Finish ends a sign-in with what the service sent back in the address. Its errors are sentences for the owner, or
// ErrNoAccount.
func (l *Logins) Finish(ctx context.Context, id string, query url.Values) error {
	app, known := l.apps[id]
	if !known {
		return ErrNoAccount
	}
	if err := l.finish(ctx, app, query); err != nil {
		l.log.Warn("sign-in failed", "account", id, "reason", err, "cause", errors.Unwrap(err))
		return err
	}
	l.log.Info("signed in", "account", id)
	l.tell(id)
	return nil
}

func (l *Logins) finish(ctx context.Context, app App, query url.Values) error {
	id, state := app.ID, query.Get("state")
	l.mu.Lock()
	p, found := l.pending[state]
	delete(l.pending, state)
	l.mu.Unlock()
	if !found || p.id != id || !time.Now().Before(p.until) {
		return &Failure{Text: "This sign-in to " + app.Title + " is too old or was already used. Start it again."}
	}
	switch reason := query.Get("error"); {
	case reason == "access_denied":
		return &Failure{Text: app.Title + " was not signed in, because access was refused."}
	case codes.MatchString(reason):
		return &Failure{Text: app.Title + " could not sign in: " + strings.ReplaceAll(reason, "_", " ") + ". Try again."}
	case reason != "" || query.Get("code") == "":
		return &Failure{Text: app.Title + " could not sign in. Try again."}
	}

	got, err := l.ask(ctx, app, url.Values{
		"grant_type": {"authorization_code"}, "code": {query.Get("code")},
		"redirect_uri": {p.redirect}, "code_verifier": {p.verifier},
	})
	if err != nil {
		text := app.Title + " did not finish the sign-in. Try again in a moment."
		if refused, ok := errors.AsType[*Refused](err); ok {
			switch refused.Reason {
			case "invalid_grant":
				text = "This sign-in to " + app.Title + " is too old or was already used. Start it again."
			case "invalid_client", "unauthorized_client":
				text = app.Title + " does not accept Hearth's client id or secret. Check them in the config."
			}
		}
		return &Failure{Text: text, Err: err}
	}
	if !got.covers(app.Scopes) {
		return &Failure{Text: app.Title + " did not get every permission Hearth needs. Sign in again and allow all of them."}
	}
	if got.Refresh == "" {
		return &Failure{Text: app.Title + " gave no lasting sign-in. Try again."}
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	before, had := l.saved[id]
	l.saved[id] = saved{Refresh: got.Refresh, SignedIn: time.Now().UTC().Truncate(time.Second)}
	if err := l.save(); err != nil {
		if l.saved[id] = before; !had {
			delete(l.saved, id)
		}
		return &Failure{Text: "The sign-in to " + app.Title + " could not be saved. Try again.", Err: err}
	}
	t := l.tokens[id]
	t.access, t.expires, t.unsaved = got.Access, got.expires(), false
	return nil
}

// ask posts to the token address as the app.
func (l *Logins) ask(ctx context.Context, app App, form url.Values) (grant, error) {
	form.Set("client_id", app.ClientID)
	hide := []string{form.Get("code"), form.Get("code_verifier"), form.Get("refresh_token")}
	if app.NeedsSecret {
		form.Set("client_secret", app.Secret)
		hide = append(hide, app.Secret)
	}
	var got grant
	_, err := Call{Method: http.MethodPost, Address: app.TokenURL, Form: form, Hide: hide}.Do(ctx, l.plain, &got)
	if err == nil && got.Access == "" {
		err = errors.New("the answer holds no access token")
	}
	return got, err
}
