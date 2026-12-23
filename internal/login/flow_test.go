package login_test

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestStateAndVerifierMustMatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := start(t)
		approve := func(address string) url.Values {
			q, err := s.services.Approve(address)
			if err != nil {
				t.Fatal(err)
			}
			return q
		}
		refused := func(name, id string, q url.Values) {
			t.Helper()
			err := s.Finish(t.Context(), id, q)
			if err == nil || !strings.Contains(err.Error(), "too old or was already used") {
				t.Errorf("%s: %v", name, err)
			}
			if a := s.account(id); a.SignedIn || a.Ever {
				t.Errorf("%s: it signed in", name)
			}
		}
		q := approve(s.begin("spotify"))
		q.Set("state", "another")
		asked := len(s.services.Requests())
		refused("another state", "spotify", q)
		q.Del("state")
		refused("no state", "spotify", q)
		refused("the state of another account", "google", approve(s.begin("spotify")))
		if len(s.services.Requests()) != asked {
			t.Error("a code was sent on although its state does not match")
		}

		other, _ := url.Parse(s.begin("spotify"))
		mixed, _ := url.Parse(s.begin("spotify"))
		in := mixed.Query()
		in.Set("code_challenge", other.Query().Get("code_challenge"))
		mixed.RawQuery = in.Encode()
		refused("the challenge of another sign-in", "spotify", approve(mixed.String()))

		q = approve(s.begin("spotify"))
		time.Sleep(10*time.Minute + time.Second)
		refused("after ten minutes", "spotify", q)

		first := approve(s.begin("spotify"))
		for range 5 {
			time.Sleep(time.Second)
			s.begin("spotify")
		}
		refused("pushed out by newer ones", "spotify", first)

		q = approve(s.begin("google"))
		if err := s.Finish(t.Context(), "google", q); err != nil {
			t.Fatal(err)
		}
		asked = len(s.services.Requests())
		if err := s.Finish(t.Context(), "google", q); err == nil || len(s.services.Requests()) != asked {
			t.Errorf("a sign-in was used twice: %v", err)
		}
	})
}

func TestMissingScopeSavesNothing(t *testing.T) {
	s := start(t)
	s.services.GrantOnly("calendar")
	q, err := s.services.Approve(s.begin("google"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(t.Context(), "google", q); err == nil || !strings.Contains(err.Error(), "every permission") {
		t.Errorf("a partial consent gives %v", err)
	}
	if a := s.account("google"); a.SignedIn || a.Ever || len(s.told) != 0 {
		t.Errorf("something was kept: %+v, %+v", a, s.told)
	}
	if _, err := os.Stat(s.file); !os.IsNotExist(err) {
		t.Errorf("a file was written: %v", err)
	}
}

func TestRefusalIsExplained(t *testing.T) {
	s := start(t)
	q, err := s.services.Decline(s.begin("google"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(t.Context(), "google", q); err == nil || err.Error() != "Google was not signed in, because access was refused." {
		t.Errorf("a refusal gives %v", err)
	}
	for sent, want := range map[string]string{
		"server_error":              "Spotify could not sign in: server error. Try again.",
		"<b>anything</b> from away": "Spotify could not sign in. Try again.",
		"":                          "Spotify could not sign in. Try again.",
	} {
		u, _ := url.Parse(s.begin("spotify"))
		if err := s.Finish(t.Context(), "spotify", url.Values{"state": {u.Query().Get("state")}, "error": {sent}}); err == nil || err.Error() != want {
			t.Errorf("%q gives %v", sent, err)
		}
	}
	for body, want := range map[string]string{
		`{"error":"invalid_client"}`: "Spotify does not accept Hearth's client id or secret. Check them in the config.",
		`busy`:                       "Spotify did not finish the sign-in. Try again in a moment.",
	} {
		q, _ := s.services.Approve(s.begin("spotify"))
		s.between = func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 400, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		}
		if err := s.Finish(t.Context(), "spotify", q); err == nil || err.Error() != want || errors.Unwrap(err) == nil {
			t.Errorf("%s gives %v", body, err)
		}
		s.between = nil
	}
	if _, err := s.Start("unknown", back, ""); err == nil {
		t.Error("an unknown account could start")
	}
}
