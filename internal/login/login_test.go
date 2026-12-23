package login_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/saanuregh/hearth/internal/fake"
	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/login"
)

// The real providers live with their drivers, which this package may not know.
var (
	google = login.Provider{
		ID: "google", Title: "Google", NeedsSecret: true, Scopes: []string{"calendar", "tasks"},
		AuthURL: "https://accounts.google.com/o/oauth2/v2/auth", TokenURL: "https://oauth2.googleapis.com/token",
		Params: url.Values{"access_type": {"offline"}, "prompt": {"consent"}}, Hosts: []string{"www.googleapis.com"},
	}
	spotify = login.Provider{
		ID: "spotify", Title: "Spotify", Scopes: []string{"read", "modify"}, Lasts: 180 * 24 * time.Hour,
		AuthURL: "https://accounts.spotify.com/authorize", TokenURL: "https://accounts.spotify.com/api/token",
		Hosts: []string{"api.spotify.com"},
	}
)

const (
	back   = "https://hearth.example.com/login/callback"
	player = "https://api.spotify.com/v1/me/player"
	secret = "client-secret-value"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type setup struct {
	*testing.T
	*login.Logins
	services *fake.Services
	file     string
	log      *bytes.Buffer
	between  func(*http.Request) (*http.Response, error) // sees each request first; nil answers go to the fake
	told     []home.Account
	renewed  int
	mu       sync.Mutex
}

func start(t *testing.T) *setup {
	s := &setup{T: t, services: fake.New(time.Now), file: filepath.Join(t.TempDir(), "logins.json"), log: &bytes.Buffer{}}
	s.open()
	return s
}

// open reads the file, as a start of Hearth does.
func (s *setup) open() {
	s.Helper()
	l, err := login.New(s.file, []login.App{
		{Provider: spotify, ClientID: "spotify-client"}, {Provider: google, ClientID: "google-client", Secret: secret},
	}, transport(func(r *http.Request) (*http.Response, error) {
		if s.between != nil {
			if out, err := s.between(r); out != nil || err != nil {
				return out, err
			}
		}
		return s.services.RoundTrip(r)
	}), slog.New(slog.NewTextHandler(s.log, nil)))
	if err != nil {
		s.Fatal(err)
	}
	s.Logins = l
	l.OnChange(func(a home.Account) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.told = append(s.told, a)
	})
}

func (s *setup) begin(id string) string {
	s.Helper()
	address, err := s.Start(id, back, "")
	if err != nil {
		s.Fatal(err)
	}
	return address
}

func (s *setup) signIn(id string) {
	s.Helper()
	query, err := s.services.Approve(s.begin(id))
	if err != nil {
		s.Fatal(err)
	}
	if err := s.Finish(s.Context(), id, query); err != nil {
		s.Fatal(err)
	}
}

func (s *setup) account(id string) home.Account {
	i := slices.IndexFunc(s.Accounts(), func(a home.Account) bool { return a.ID == id })
	return s.Accounts()[i]
}

func (s *setup) get(address string) error {
	out, err := s.Client("spotify").Get(address)
	if err != nil {
		return err
	}
	defer out.Body.Close()
	if out.StatusCode >= 300 {
		return errors.New(out.Status)
	}
	return nil
}

func (s *setup) count(request string) int {
	n := 0
	for _, r := range s.services.Requests() {
		if r == request {
			n++
		}
	}
	return n
}

func (s *setup) savedToken(id string) string {
	s.Helper()
	data, err := os.ReadFile(s.file)
	if err != nil {
		s.Fatal(err)
	}
	var in struct {
		Accounts map[string]struct{ Refresh string }
	}
	if err := json.Unmarshal(data, &in); err != nil {
		s.Fatal(err)
	}
	return in.Accounts[id].Refresh
}

const renewals = "POST accounts.spotify.com/api/token"

func TestSignIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := start(t)
		if a := s.account("spotify"); a.SignedIn || a.Ever || a.Title != "Spotify" {
			t.Errorf("before the first sign-in: %+v", a)
		}
		if err := s.get(player); !errors.Is(err, home.ErrSignIn) {
			t.Errorf("a request without a sign-in gives %v", err)
		}
		s.signIn("spotify")
		s.signIn("google")
		if a := s.account("spotify"); !a.SignedIn || !a.Ever || !a.Ends.Equal(time.Now().Add(180*24*time.Hour)) {
			t.Errorf("after a sign-in: %+v", a)
		}
		if a := s.account("google"); !a.SignedIn || !a.Ends.IsZero() {
			t.Errorf("Google's sign-in has an end: %+v", a)
		}
		if len(s.told) != 2 || !s.told[0].SignedIn {
			t.Errorf("the listener heard %+v", s.told)
		}
		if err := s.get(player); err != nil {
			t.Error(err)
		}
		if info, err := os.Stat(s.file); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("the file: %v, %v", info.Mode(), err)
		}
		s.open()
		if err := s.get(player); err != nil {
			t.Errorf("after a restart: %v", err)
		}
		if left, _ := filepath.Glob(s.file + ".*"); len(left) != 0 {
			t.Errorf("files are left over: %v", left)
		}
	})
}

func TestAddressOfTheSignIn(t *testing.T) {
	s := start(t)
	u, err := url.Parse(s.begin("google"))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	for name, want := range map[string]string{
		"client_id": "google-client", "redirect_uri": back, "response_type": "code", "scope": "calendar tasks",
		"code_challenge_method": "S256", "access_type": "offline", "prompt": "consent",
	} {
		if q.Get(name) != want {
			t.Errorf("%s is %q, not %q", name, q.Get(name), want)
		}
	}
	if len(q.Get("state")) < 43 || len(q.Get("code_challenge")) != 43 || strings.Contains(u.String(), secret) {
		t.Errorf("the address is %s", u)
	}
	if other, _ := url.Parse(s.begin("google")); other.Query().Get("state") == q.Get("state") || other.Query().Get("code_challenge") == q.Get("code_challenge") {
		t.Error("two sign-ins share a state or a challenge")
	}
}

func TestReplacedRefreshTokenIsSavedFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := start(t)
		s.signIn("spotify")
		first := s.savedToken("spotify")
		time.Sleep(2 * time.Hour)
		checked := false
		s.between = func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "api.spotify.com" {
				checked = true
				if now := s.savedToken("spotify"); now == first || now == "" {
					t.Error("the new access token is used while the old refresh token is on the disk")
				}
			}
			return nil, nil
		}
		if err := s.get(player); err != nil || !checked {
			t.Fatal(err, checked)
		}

		// Without room on the disk the access token must wait, but the only working refresh token must not be lost.
		time.Sleep(2 * time.Hour)
		kept := s.file + ".kept"
		if err := os.Rename(s.file, kept); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(s.file, "in the way"), 0o700); err != nil {
			t.Fatal(err)
		}
		checked = false
		if err := s.get(player); err == nil || errors.Is(err, home.ErrSignIn) || checked {
			t.Errorf("with a full disk: %v, used %v", err, checked)
		}
		if err := errors.Join(os.RemoveAll(s.file), os.Rename(kept, s.file)); err != nil {
			t.Fatal(err)
		}
		asked := s.count(renewals)
		if err := s.get(player); err != nil {
			t.Errorf("after the disk works again: %v", err)
		}
		if s.count(renewals) != asked {
			t.Error("the token was renewed again instead of saved")
		}
		s.open()
		if err := s.get(player); err != nil {
			t.Errorf("after a restart: %v", err)
		}
	})
}

func TestEndedSignInIsNamed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := start(t)
		s.signIn("spotify")
		s.services.SignOut(fake.Spotify)
		if err := s.get(player); !errors.Is(err, home.ErrSignIn) {
			t.Errorf("a withdrawn sign-in gives %v", err)
		}
		synctest.Wait()
		check := func(when string) {
			t.Helper()
			if a := s.account("spotify"); a.SignedIn || !a.Ever || !a.Ends.IsZero() {
				t.Errorf("%s: %+v", when, a)
			}
		}
		check("after it ended")
		if len(s.told) != 2 || s.told[1].SignedIn || !s.told[1].Ever {
			t.Errorf("the listener heard %+v", s.told)
		}
		if s.savedToken("spotify") != "" {
			t.Error("the dead token is still on the disk")
		}
		asked := s.count(renewals)
		if err := s.get(player); !errors.Is(err, home.ErrSignIn) || s.count(renewals) != asked {
			t.Errorf("the service was asked again: %v", err)
		}
		s.open()
		check("after a restart")
		s.signIn("spotify")
		if err := s.get(player); err != nil {
			t.Error(err)
		}
	})
}

func TestTemporaryFailureKeepsTheSignIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := start(t)
		s.signIn("spotify")
		time.Sleep(2 * time.Hour)
		answer := func(status int, body string) func(*http.Request) (*http.Response, error) {
			return func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			}
		}
		for name, between := range map[string]func(*http.Request) (*http.Response, error){
			"no network":     func(*http.Request) (*http.Response, error) { return nil, errors.New("no route") },
			"server error":   answer(502, "<html>"),
			"wrong client":   answer(400, `{"error":"invalid_client","error_description":"Invalid client"}`),
			"empty answer":   answer(200, `{}`),
			"unreadable one": answer(200, `<html>`),
		} {
			s.between = between
			if err := s.get(player); err == nil || errors.Is(err, home.ErrSignIn) {
				t.Errorf("%s: %v", name, err)
			}
		}
		s.between = nil
		s.services.Silence(fake.Spotify, true)
		began := time.Now()
		if err := s.get(player); err == nil || errors.Is(err, home.ErrSignIn) || time.Since(began) > 20*time.Second {
			t.Errorf("silence: %v after %v", err, time.Since(began))
		}
		s.services.Silence(fake.Spotify, false)
		if a := s.account("spotify"); !a.SignedIn {
			t.Error("the sign-in is gone")
		}
		if err := s.get(player); err != nil {
			t.Error(err)
		}
	})
}

func TestManyCallersShareOneRenewal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := start(t)
		s.signIn("spotify")
		time.Sleep(59*time.Minute + 30*time.Second) // so close to its end that it is replaced early
		s.between = func(r *http.Request) (*http.Response, error) {
			time.Sleep(time.Second)
			return nil, nil
		}
		before := s.count(renewals)
		var all sync.WaitGroup
		for range 20 {
			all.Go(func() {
				if err := s.get(player); err != nil {
					t.Error(err)
				}
			})
		}
		all.Wait()
		if n := s.count(renewals) - before; n != 1 {
			t.Errorf("%d renewals", n)
		}
	})
}

// A caller that gives up during a renewal must not lose the new refresh token.
func TestRenewalSurvivesItsCaller(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := start(t)
		s.signIn("spotify")
		time.Sleep(2 * time.Hour)
		s.between = func(r *http.Request) (*http.Response, error) {
			out, err := s.services.RoundTrip(r)
			select { // the answer is on its way
			case <-time.After(time.Second):
				return out, err
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
		client := s.Client("spotify")
		client.Timeout = 100 * time.Millisecond
		if _, err := client.Get(player); err == nil {
			t.Fatal("the caller did not give up")
		}
		time.Sleep(time.Minute)
		if err := s.get(player); err != nil {
			t.Error(err)
		}
	})
}

func TestShortAccessTokenIsUsedAsItIs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := start(t)
		s.signIn("spotify")
		time.Sleep(2 * time.Hour)
		s.between = func(r *http.Request) (*http.Response, error) {
			body := `{"access_token":"brief","expires_in":30}`
			if r.URL.Host == "api.spotify.com" {
				body = ""
			} else if s.renewed++; s.renewed > 1 {
				return nil, errors.New("it was renewed again before it was used")
			}
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		}
		if err := s.get(player); err != nil {
			t.Error(err)
		}
	})
}

// The end of the old sign-in, told late, must not end the new one.
func TestNewSignInDuringARenewal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := start(t)
		s.signIn("spotify")
		s.services.SignOut(fake.Spotify)
		s.between = func(r *http.Request) (*http.Response, error) {
			if r.Body == nil {
				return nil, nil
			}
			if form, _ := io.ReadAll(r.Body); strings.Contains(string(form), "grant_type=refresh_token") {
				time.Sleep(5 * time.Second)
				return &http.Response{StatusCode: 400, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"error":"invalid_grant"}`)), Request: r}, nil
			} else {
				r.Body = io.NopCloser(bytes.NewReader(form))
			}
			return nil, nil
		}
		s.open()
		got := make(chan error, 1)
		go func() { got <- s.get(player) }()
		time.Sleep(time.Second)
		s.signIn("spotify")
		if err := <-got; err != nil {
			t.Error(err)
		}
		if a := s.account("spotify"); !a.SignedIn {
			t.Errorf("%+v", a)
		}
	})
}

func TestWithdrawnAccessTokenIsReplacedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := start(t)
		s.signIn("spotify")
		s.services.EndAccess(fake.Spotify)
		bodies := 0
		s.between = func(r *http.Request) (*http.Response, error) {
			if r.Method == http.MethodPut {
				if data, _ := io.ReadAll(r.Body); string(data) == `{"device_ids":["device-pc"]}` {
					bodies++
				}
				r.Body = io.NopCloser(strings.NewReader(`{"device_ids":["device-pc"]}`))
			}
			return nil, nil
		}
		r, _ := http.NewRequest(http.MethodPut, player, strings.NewReader(`{"device_ids":["device-pc"]}`))
		out, err := s.Client("spotify").Do(r)
		if err != nil || out.StatusCode != http.StatusNoContent || bodies != 2 {
			t.Errorf("%v, %v, the body was sent %d times", out, err, bodies)
		}

		s.between = func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "api.spotify.com" {
				return &http.Response{StatusCode: 401, Status: "401", Header: http.Header{}, Body: http.NoBody, Request: r}, nil
			}
			return nil, nil
		}
		before := s.count(renewals)
		if err := s.get(player); err == nil || err.Error() != "401" || s.count(renewals) != before+1 {
			t.Errorf("a token that is always refused: %v after %d renewals", err, s.count(renewals)-before)
		}
	})
}

func TestSameTokenAgainIsNoLoop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := start(t)
		s.signIn("spotify")
		s.between = func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "api.spotify.com" {
				return &http.Response{StatusCode: 401, Status: "401", Header: http.Header{}, Body: http.NoBody, Request: r}, nil
			}
			if s.renewed++; s.renewed > 5 {
				return nil, errors.New("it is renewed again and again")
			}
			body := `{"access_token":"always the same","expires_in":3600}`
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		}
		for n := 1; n <= 2; n++ { // the second time, the refused token is also the new one
			if err := s.get(player); err == nil || err.Error() != "401" || s.renewed != n {
				t.Fatalf("%v after %d renewals", err, s.renewed)
			}
		}
	})
}

func TestTokenGoesOnlyToTheService(t *testing.T) {
	s := start(t)
	s.signIn("spotify")
	seen := map[string]bool{}
	s.between = func(r *http.Request) (*http.Response, error) {
		seen[r.URL.Scheme+"://"+r.URL.Host] = r.Header.Get("Authorization") != ""
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: http.NoBody, Request: r}, nil
	}
	for _, host := range []string{"https://api.spotify.com", "http://api.spotify.com", "https://api.spotify.com.example.com", "https://i.scdn.co", "https://api.spotify.com:8443"} {
		if err := s.get(host + "/x"); err != nil {
			t.Error(err)
		}
		if seen[host] != (host == "https://api.spotify.com") {
			t.Errorf("%s got a token: %v", host, seen[host])
		}
	}
}

func TestUnreadableFileIsKept(t *testing.T) {
	for i, text := range []string{`{"version":1,`, `{"version":99,"accounts":{}}`, ``} {
		s := start(t)
		for n := range 2 {
			if err := os.WriteFile(s.file, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			s.open()
			if len(s.Accounts()) != 2 || s.account("google").Ever {
				t.Errorf("file %d: %+v", i, s.Accounts())
			}
			if all, _ := filepath.Glob(s.file + ".unreadable-*"); len(all) != n+1 {
				t.Errorf("file %d: kept %v", i, all)
			}
		}
		s.signIn("google")
		all, _ := filepath.Glob(s.file + ".unreadable-*")
		if data, err := os.ReadFile(all[0]); err != nil || string(data) != text {
			t.Errorf("file %d: the old text is lost: %q, %v", i, data, err)
		}
		if !strings.Contains(s.log.String(), "cannot be read") {
			t.Errorf("file %d: nothing was logged", i)
		}
	}
}

func TestNoSecretInLogsOrErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := start(t)
		var errs []error
		q, _ := s.services.Approve(s.begin("google"))
		hidden := []string{q.Get("code"), q.Get("state"), secret, "fake-spotify-refresh", "fake-spotify-access", "fake-google-code"}
		s.between = func(r *http.Request) (*http.Response, error) {
			data, _ := io.ReadAll(r.Body) // a service that repeats everything
			form, _ := url.ParseQuery(string(data))
			text, _ := json.Marshal(map[string]string{"error": "invalid_request", "error_description": "bad " + form.Get("code") + form.Get("client_secret") + form.Get("refresh_token") + form.Get("code_verifier")})
			return &http.Response{StatusCode: 400, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(text)), Request: r}, nil
		}
		err := s.Finish(t.Context(), "google", q)
		errs = append(errs, err, errors.Unwrap(err))
		repeat := s.between
		s.between = nil
		s.signIn("spotify")
		time.Sleep(2 * time.Hour)
		s.between = repeat
		errs = append(errs, s.get(player))
		s.between = nil
		s.services.SignOut(fake.Spotify)
		errs = append(errs, s.get(player))
		synctest.Wait()
		text := s.log.String() + errors.Join(errs...).Error()
		for _, h := range hidden {
			if strings.Contains(text, h) {
				t.Errorf("%q can be read in %s", h, text)
			}
		}
	})
}
