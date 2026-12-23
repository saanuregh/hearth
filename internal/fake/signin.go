package fake

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

type oauth struct {
	made    int
	codes   map[string]code
	access  map[string]access
	refresh map[string]refresh
	only    []string // granted instead of everything asked for
	partly  bool
}

type code struct {
	service                     Service
	client, redirect, challenge string
	scopes                      []string
	offline                     bool
	until                       time.Time
}

type access struct {
	service Service
	until   time.Time
}

type refresh struct {
	service Service
	client  string
	scopes  []string
}

func newOAuth() oauth {
	return oauth{codes: map[string]code{}, access: map[string]access{}, refresh: map[string]refresh{}}
}

func (o *oauth) name(service Service, what string) string {
	o.made++
	return fmt.Sprintf("fake-%s-%s-%d", service, what, o.made)
}

func (o *oauth) accepts(service Service, header string, now time.Time) bool {
	token, bearer := strings.CutPrefix(header, "Bearer ")
	a, known := o.access[token]
	return bearer && known && a.service == service && now.Before(a.until)
}

// SignOut withdraws every sign-in to a service, as an owner can do on the service's own page.
func (s *Services) SignOut(service Service) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for token, r := range s.oauth.refresh {
		if r.service == service {
			delete(s.oauth.refresh, token)
		}
	}
	s.withdraw(service)
}

// EndAccess makes a service refuse the access tokens it gave so far. The sign-ins stay.
func (s *Services) EndAccess(service Service) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.withdraw(service)
}

func (s *Services) withdraw(service Service) {
	for token, a := range s.oauth.access {
		if a.service == service {
			delete(s.oauth.access, token)
		}
	}
}

// GrantOnly makes the next sign-ins grant just these scopes, as if the owner left the other boxes empty.
func (s *Services) GrantOnly(scopes ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.oauth.only, s.oauth.partly = scopes, true
}

// Approve plays the owner who agrees on the sign-in page at an address. It gives the query that the browser would bring
// back to Hearth, so a demo signs in with login.Start, Approve and login.Finish.
func (s *Services) Approve(address string) (url.Values, error) { return s.decide(address, true) }

// Decline is Approve for an owner who does not agree.
func (s *Services) Decline(address string) (url.Values, error) { return s.decide(address, false) }

func (s *Services) decide(address string, agree bool) (url.Values, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.signInPage(u, agree)
}

func (s *Services) signInPage(u *url.URL, agree bool) (url.Values, error) {
	var service Service
	switch u.Scheme + "://" + u.Host + u.Path {
	case "https://accounts.google.com/o/oauth2/v2/auth":
		service = Google
	case "https://accounts.spotify.com/authorize":
		service = Spotify
	default:
		return nil, fmt.Errorf("fake: %s%s is not a sign-in page", u.Host, u.Path)
	}
	q := u.Query()
	for _, name := range []string{"client_id", "redirect_uri", "scope", "code_challenge"} {
		if q.Get(name) == "" {
			return nil, fmt.Errorf("fake: the sign-in address has no %s", name)
		}
	}
	if q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" {
		return nil, errors.New("fake: the sign-in must ask for a code, with an S256 challenge")
	}
	back := url.Values{}
	if state := q.Get("state"); state != "" {
		back.Set("state", state)
	}
	if !agree {
		back.Set("error", "access_denied")
		return back, nil
	}
	scopes := strings.Fields(q.Get("scope"))
	if s.oauth.partly {
		scopes = slices.DeleteFunc(scopes, func(scope string) bool { return !slices.Contains(s.oauth.only, scope) })
	}
	name := s.oauth.name(service, "code")
	s.oauth.codes[name] = code{
		service: service, client: q.Get("client_id"), redirect: q.Get("redirect_uri"), challenge: q.Get("code_challenge"),
		scopes: scopes, offline: service == Spotify || q.Get("access_type") == "offline", until: s.now().Add(10 * time.Minute),
	}
	back.Set("code", name)
	return back, nil
}

// answerSignInPage sends a real browser or client straight back, as if the owner agreed.
func (s *Services) answerSignInPage(r request) *http.Response {
	back, err := s.signInPage(r.URL, true)
	if err != nil {
		return reply(http.StatusBadRequest, []byte(err.Error()))
	}
	to, err := url.Parse(r.query.Get("redirect_uri"))
	if err != nil {
		return reply(http.StatusBadRequest, []byte("redirect_uri_mismatch"))
	}
	to.RawQuery = back.Encode()
	out := reply(http.StatusFound, nil)
	out.Header.Set("Location", to.String())
	return out
}

func (s *Services) answerSpotifyAccounts(r request) *http.Response {
	if r.URL.Path == "/authorize" {
		return s.answerSignInPage(r)
	}
	return s.answerToken(r)
}

func (s *Services) answerToken(r request) *http.Response {
	refuse := func(reason, text string) *http.Response {
		return reply(http.StatusBadRequest, object{"error": reason, "error_description": text})
	}
	service, path := Google, "/token"
	if r.URL.Host == "accounts.spotify.com" {
		service, path = Spotify, "/api/token"
	}
	if r.URL.Path != path {
		return reply(http.StatusNotFound, nil)
	}
	form, err := url.ParseQuery(string(r.body))
	if err != nil || r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
		return refuse("invalid_request", "The request must be a posted form")
	}
	if form.Get("client_id") == "" || service == Google && form.Get("client_secret") == "" {
		return refuse("invalid_client", "The client id or secret is missing")
	}
	var grant refresh
	token, offline := "", true
	switch form.Get("grant_type") {
	case "authorization_code":
		c, known := s.oauth.codes[form.Get("code")]
		delete(s.oauth.codes, form.Get("code"))
		sum := sha256.Sum256([]byte(form.Get("code_verifier")))
		if !known || c.service != service || !s.now().Before(c.until) || c.client != form.Get("client_id") ||
			c.redirect != form.Get("redirect_uri") || c.challenge != base64.RawURLEncoding.EncodeToString(sum[:]) {
			return refuse("invalid_grant", "Authorization code expired")
		}
		grant, offline = refresh{service, c.client, c.scopes}, c.offline
	case "refresh_token":
		token = form.Get("refresh_token")
		known := false
		if grant, known = s.oauth.refresh[token]; !known || grant.service != service || grant.client != form.Get("client_id") {
			return refuse("invalid_grant", "Refresh token revoked")
		}
	default:
		return refuse("unsupported_grant_type", "grant_type is missing or not known")
	}

	const lasts = time.Hour
	name := s.oauth.name(service, "access")
	s.oauth.access[name] = access{service, s.now().Add(lasts)}
	out := object{
		"access_token": name, "token_type": "Bearer", "expires_in": int(lasts / time.Second),
		"scope": strings.Join(grant.scopes, " "),
	}
	// Spotify may replace a refresh token each time, and the old one then stops working. Google keeps it.
	if offline && (token == "" || service == Spotify) {
		delete(s.oauth.refresh, token)
		next := s.oauth.name(service, "refresh")
		s.oauth.refresh[next] = grant
		out["refresh_token"] = next
	}
	return reply(http.StatusOK, out)
}
