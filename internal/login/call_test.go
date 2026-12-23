package login_test

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/login"
)

func answering(status int, header http.Header, body string) *http.Client {
	return &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
}

func TestRetryAfterIsHonoured(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		for name, c := range map[string]struct {
			status int
			header http.Header
			after  time.Duration // zero: no time is known
		}{
			"seconds":                        {429, http.Header{"Retry-After": {"90"}}, 90 * time.Second},
			"a date":                         {429, http.Header{"Retry-After": {start.Add(time.Hour).UTC().Format(http.TimeFormat)}}, time.Hour},
			"maintenance":                    {503, http.Header{"Retry-After": {"120"}}, 2 * time.Minute},
			"a quota":                        {429, http.Header{"Ratelimit-Reset": {"7200"}}, 2 * time.Hour},
			"the end of a month":             {429, http.Header{"Ratelimit-Reset": {"2419200"}}, 6 * time.Hour},
			"a far date":                     {503, http.Header{"Retry-After": {start.AddDate(1, 0, 0).UTC().Format(http.TimeFormat)}}, 6 * time.Hour},
			"a huge number":                  {429, http.Header{"Retry-After": {"1e30"}}, 6 * time.Hour},
			"a quota beside another failure": {503, http.Header{"Ratelimit-Reset": {"2419200"}}, 0},
			"nothing":                        {429, nil, 0},
			"nonsense":                       {429, http.Header{"Retry-After": {"soon"}}, 0},
			"another failure":                {500, http.Header{"Retry-After": {"90"}}, 0},
		} {
			_, err := login.Call{Address: "https://api.example.com/x"}.Do(t.Context(), answering(c.status, c.header, `{"message":"slow down"}`), nil)
			later, ok := errors.AsType[*home.RetryAt](err)
			if ok != (c.after > 0) || ok && !later.At.Equal(start.Add(c.after)) {
				t.Errorf("%s: %v, %+v", name, err, later)
			}
			if refused, ok := errors.AsType[*login.Refused](err); !ok || refused.Status != c.status || !strings.Contains(err.Error(), "slow down") {
				t.Errorf("%s: the reason is lost: %v", name, err)
			}
		}
		if time.Since(start) != 0 {
			t.Error("a long pause was waited out")
		}

		calls := 0
		client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			if calls++; calls == 1 {
				return answering(429, http.Header{"Retry-After": {"3"}}, "").Transport.RoundTrip(r)
			}
			return answering(200, nil, `{"title":"x"}`).Transport.RoundTrip(r)
		})}
		var into struct{ Title string }
		if _, err := (login.Call{Address: "https://api.example.com/x"}).Do(t.Context(), client, &into); err != nil || into.Title != "x" || time.Since(start) != 3*time.Second {
			t.Errorf("a short pause: %v after %v", err, time.Since(start))
		}

		calls, start = 0, time.Now()
		quota := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			calls++
			return answering(429, http.Header{"Retry-After": {"3"}}, `{"error":{"status":429,"reason":"QUOTA_EXCEEDED"}}`).Transport.RoundTrip(r)
		})}
		if _, err := (login.Call{Address: "https://api.example.com/x"}).Do(t.Context(), quota, nil); err == nil || calls != 1 {
			t.Errorf("a used up quota was asked %d times: %v", calls, err)
		}
	})
}

func TestCallNamesNoAddress(t *testing.T) {
	const key = "very-secret"
	call := login.Call{Address: "https://api.example.com/" + key + "/x", Query: url.Values{"q": {key}}, Hide: []string{key}}
	for name, client := range map[string]*http.Client{
		"no network": {Transport: transport(func(*http.Request) (*http.Response, error) { return nil, errors.New("no route") })},
		"an echo":    answering(400, nil, `{"message":"the key `+key+` is bad"}`),
		"a redirect": answering(302, http.Header{"Location": {"https://elsewhere.example.com/" + key}}, ""),
		"no JSON":    answering(200, nil, key),
		"too large":  answering(200, nil, strings.Repeat("x", 5<<20)),
	} {
		asked, inner := 0, client.Transport
		client.Transport = transport(func(r *http.Request) (*http.Response, error) {
			asked++
			return inner.RoundTrip(r)
		})
		_, err := call.Do(t.Context(), client, &struct{}{})
		if asked != 1 {
			t.Errorf("%s: %d requests", name, asked)
		}
		if err == nil || strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), "api.example.com") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
