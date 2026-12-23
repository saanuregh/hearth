// Package fake answers as Pirate Weather, Google and Spotify do in their documentation, without a network or an account.
// It serves tests and `hearth demo`, and starts as an invented, ordinary home.
package fake

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Service is one of the online services.
type Service string

// The services.
const (
	PirateWeather Service = "weather"
	Google        Service = "google" // calendar and tasks
	Spotify       Service = "spotify"
)

// WrongKey is a weather key that is always refused. Every other one is accepted.
const WrongKey = "wrong-key"

// Services is all of them. It is an http.RoundTripper for their real host names; any other host is an error.
type Services struct {
	now func() time.Time

	mu       sync.Mutex
	requests []string
	silent   map[Service]bool
	limited  map[Service]limit
	page     int
	oauth    oauth
	forecast Forecast
	calendar []Calendar
	lists    []TaskList
	added    int
	player   player
}

type limit struct {
	until time.Time
	quota bool
}

// New makes the services with their default content around the present day. The location of now is the home's.
func New(now func() time.Time) *Services {
	s := &Services{now: now, silent: map[Service]bool{}, limited: map[Service]limit{}, oauth: newOAuth()}
	today := now()
	s.forecast = defaultForecast()
	s.calendar = defaultCalendars(today)
	s.lists = defaultTasks()
	s.player = defaultPlayer(today)
	return s
}

// Requests lists what was asked so far, such as "GET api.spotify.com/v1/me/player".
func (s *Services) Requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.requests...)
}

// Silence makes a service take requests and never answer them, or ends that.
func (s *Services) Silence(service Service, silent bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.silent[service] = silent
}

// RateLimit makes a service answer 429 for a while, with the time left in Retry-After. Zero ends it.
func (s *Services) RateLimit(service Service, wait time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.limited[service] = limit{until: s.now().Add(wait)}
}

// ExceedQuota is RateLimit with the reason QUOTA_EXCEEDED, which Spotify gives when a developer's quota is used up.
func (s *Services) ExceedQuota(service Service, wait time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.limited[service] = limit{until: s.now().Add(wait), quota: true}
}

// SetPageSize limits every page of Google's answers, so that a few entries need several pages. Zero is no extra limit.
func (s *Services) SetPageSize(most int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.page = most
}

type request struct {
	*http.Request
	query url.Values
	body  []byte
}

type host struct {
	service Service
	signed  bool // needs an access token
	answer  func(*Services, request) *http.Response
}

var hosts = map[string]host{
	"api.pirateweather.net": {PirateWeather, false, (*Services).answerWeather},
	"www.googleapis.com":    {Google, true, (*Services).answerCalendar},
	"tasks.googleapis.com":  {Google, true, (*Services).answerTasks},
	"accounts.google.com":   {Google, false, (*Services).answerSignInPage},
	"oauth2.googleapis.com": {Google, false, (*Services).answerToken},
	"api.spotify.com":       {Spotify, true, (*Services).answerSpotify},
	"accounts.spotify.com":  {Spotify, false, (*Services).answerSpotifyAccounts},
	"i.scdn.co":             {Spotify, false, (*Services).answerArt},
}

// RoundTrip answers one request.
func (s *Services) RoundTrip(r *http.Request) (*http.Response, error) {
	in := request{Request: r, query: r.URL.Query()}
	if r.Body != nil {
		body, err := io.ReadAll(r.Body)
		r.Body.Close()
		if err != nil {
			return nil, err
		}
		in.body = body
	}
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	h, known := hosts[r.URL.Host]
	if !known || r.URL.Scheme != "https" {
		return nil, fmt.Errorf("fake: nothing answers at %s://%s", r.URL.Scheme, r.URL.Host)
	}

	s.mu.Lock()
	s.requests = append(s.requests, r.Method+" "+r.URL.Host+r.URL.Path)
	if s.silent[h.service] {
		s.mu.Unlock()
		<-r.Context().Done()
		return nil, r.Context().Err()
	}
	defer s.mu.Unlock()
	var out *http.Response
	switch l := s.limited[h.service]; {
	case s.now().Before(l.until) && r.URL.Host != "i.scdn.co":
		out = limitedAnswer(h.service, l, l.until.Sub(s.now()))
	case h.signed && !s.oauth.accepts(h.service, r.Header.Get("Authorization"), s.now()):
		out = apiError(h.service, http.StatusUnauthorized, "authError", "Invalid Credentials")
	default:
		out = h.answer(s, in)
	}
	out.Request = r
	return out, nil
}

func limitedAnswer(service Service, l limit, left time.Duration) *http.Response {
	reason := "rateLimitExceeded"
	if service == Spotify {
		if reason = ""; l.quota {
			reason = "QUOTA_EXCEEDED"
		}
	}
	out := apiError(service, http.StatusTooManyRequests, reason, "Too many requests")
	out.Header.Set("Retry-After", strconv.Itoa(int((left+time.Second-1)/time.Second)))
	return out
}

// apiError is a failure in the shape of each service.
func apiError(service Service, status int, reason, message string) *http.Response {
	switch service {
	case Google:
		return reply(status, object{"error": object{
			"code": status, "message": message,
			"errors": []object{{"domain": "global", "reason": reason, "message": message}},
		}})
	case Spotify:
		e := object{"status": status, "message": message}
		if reason != "" && status != http.StatusUnauthorized {
			e["reason"] = reason
		}
		return reply(status, object{"error": e})
	}
	return reply(status, object{"message": message})
}

type object = map[string]any

func reply(status int, body any) *http.Response {
	data := []byte(nil)
	kind := ""
	switch b := body.(type) {
	case nil:
	case []byte:
		data = b
	default:
		var err error
		if data, err = json.Marshal(b); err != nil {
			panic(err) // only this package makes these values
		}
		kind = "application/json"
	}
	out := &http.Response{
		StatusCode: status, Status: strconv.Itoa(status) + " " + http.StatusText(status),
		Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1, Header: http.Header{},
		Body: io.NopCloser(bytes.NewReader(data)), ContentLength: int64(len(data)),
	}
	if kind != "" {
		out.Header.Set("Content-Type", kind)
	}
	return out
}

// pageOf cuts one page out of all entries. The token is the place where the next one starts.
func pageOf[T any](s *Services, r request, all []T, usual, most int) (page []T, next string) {
	size := usual
	if n, err := strconv.Atoi(r.query.Get("maxResults")); err == nil && n > 0 {
		size = min(n, most)
	}
	if s.page > 0 {
		size = min(size, s.page)
	}
	from, _ := strconv.Atoi(r.query.Get("pageToken"))
	from = min(max(from, 0), len(all))
	to := min(from+size, len(all))
	if to < len(all) {
		next = strconv.Itoa(to)
	}
	return all[from:to], next
}

func (r request) parts() []string { return strings.Split(strings.Trim(r.URL.EscapedPath(), "/"), "/") }

func unescape(part string) string {
	text, err := url.PathUnescape(part)
	if err != nil {
		return part
	}
	return text
}
