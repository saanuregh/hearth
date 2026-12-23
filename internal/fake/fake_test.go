package fake

import (
	"context"
	"encoding/json"
	"errors"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

var evening = time.Date(2026, 12, 23, 19, 0, 0, 0, time.FixedZone("home", 5*3600+1800))

func ask(t *testing.T, s *Services, method, address, token, body string) (*http.Response, map[string]any) {
	t.Helper()
	r, err := http.NewRequest(method, address, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if strings.HasSuffix(r.URL.Path, "/token") {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	out, err := s.RoundTrip(r)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(out.Body)
	if err != nil {
		t.Fatal(err)
	}
	in := map[string]any{}
	if len(data) > 0 {
		if err := json.Unmarshal(data, &in); err != nil {
			t.Fatalf("%s: %v", address, err)
		}
	}
	return out, in
}

func TestSignInAsDocumented(t *testing.T) {
	now := evening
	s := New(func() time.Time { return now })
	// The verifier and its challenge are the example of RFC 7636, appendix B.
	const verifier, challenge = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk", "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	page := "https://accounts.spotify.com/authorize?" + url.Values{
		"client_id": {"c"}, "redirect_uri": {"https://hearth.example.com/cb"}, "response_type": {"code"}, "state": {"s"},
		"scope": {"a b"}, "code_challenge_method": {"S256"}, "code_challenge": {challenge},
	}.Encode()
	exchange := func(code, verifier string) (*http.Response, map[string]any) {
		return ask(t, s, http.MethodPost, "https://accounts.spotify.com/api/token", "", url.Values{
			"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {"https://hearth.example.com/cb"}, "client_id": {"c"}, "code_verifier": {verifier},
		}.Encode())
	}
	back, err := s.Approve(page)
	if err != nil || back.Get("state") != "s" {
		t.Fatal(back, err)
	}
	if out, in := exchange(back.Get("code"), "wrong"); out.StatusCode != 400 || in["error"] != "invalid_grant" {
		t.Errorf("a wrong verifier: %v", in)
	}
	back, _ = s.Approve(page)
	_, first := exchange(back.Get("code"), verifier)
	if first["scope"] != "a b" || first["expires_in"] != 3600.0 {
		t.Fatalf("%v", first)
	}
	if out, _ := exchange(back.Get("code"), verifier); out.StatusCode != 400 {
		t.Error("a code worked twice")
	}
	const player = "https://api.spotify.com/v1/me/player"
	access := first["access_token"].(string)
	if out, in := ask(t, s, http.MethodGet, player, access, ""); out.StatusCode != 200 || in["is_playing"] != true {
		t.Errorf("%v", in)
	}
	now = now.Add(time.Hour)
	if out, _ := ask(t, s, http.MethodGet, player, access, ""); out.StatusCode != 401 {
		t.Error("an access token never ends")
	}
	renew := func() (*http.Response, map[string]any) {
		return ask(t, s, http.MethodPost, "https://accounts.spotify.com/api/token", "", url.Values{
			"grant_type": {"refresh_token"}, "refresh_token": {first["refresh_token"].(string)}, "client_id": {"c"},
		}.Encode())
	}
	if _, in := renew(); in["refresh_token"] == nil || in["refresh_token"] == first["refresh_token"] {
		t.Errorf("Spotify's refresh token was not replaced: %v", in)
	}
	if out, in := renew(); out.StatusCode != 400 || in["error"] != "invalid_grant" {
		t.Errorf("a replaced refresh token still works: %v", in)
	}
	if out, _ := ask(t, s, http.MethodGet, page, "", ""); out.StatusCode != 302 || !strings.HasPrefix(out.Header.Get("Location"), "https://hearth.example.com/cb?code=") {
		t.Errorf("the page sends the browser to %s", out.Header.Get("Location"))
	}
}

func TestDefaultHome(t *testing.T) {
	for _, now := range []time.Time{evening, time.Date(2027, 2, 28, 12, 0, 0, 0, time.UTC)} {
		s := New(func() time.Time { return now })
		events := map[string]Event{}
		for _, c := range s.Calendars() {
			for _, e := range c.Events {
				events[e.Title] = e
			}
		}
		if len(events) != 4 || events["Dinner"].Start.Day() != now.Day() || !events["Rent due"].AllDay || events["Year end party"].Start.Month() != now.Month() {
			t.Errorf("%+v", events)
		}
	}
	s := New(func() time.Time { return evening })
	out, in := ask(t, s, http.MethodGet, "https://api.pirateweather.net/forecast/key/52.52,13.41?units=si&exclude=minutely", "", "")
	if now := in["currently"].(map[string]any); out.StatusCode != 200 || now["icon"] != "clear-night" || now["temperature"] != 21.0 || in["minutely"] != nil || in["timezone"] != "home" {
		t.Errorf("%v", in)
	}
}

func TestArt(t *testing.T) {
	s := New(time.Now)
	seen := map[string]bool{}
	for _, album := range []string{"Sample Album", "Second Album"} {
		r, _ := http.NewRequest(http.MethodGet, artJSON(album)[1]["url"].(string), nil)
		out, err := s.RoundTrip(r)
		if err != nil {
			t.Fatal(err)
		}
		picture, err := jpeg.Decode(out.Body)
		if err != nil || picture.Bounds().Dx() != 300 {
			t.Fatalf("%s: %v", album, err)
		}
		seen[r.URL.Path] = true
	}
	if len(seen) != 2 {
		t.Error("two albums look the same")
	}
}

func TestTroubles(t *testing.T) {
	s := New(func() time.Time { return evening })
	const address = "https://api.pirateweather.net/forecast/key/52.52,13.41?units=si"
	s.RateLimit(PirateWeather, 90*time.Second)
	if out, _ := ask(t, s, http.MethodGet, address, "", ""); out.StatusCode != 429 || out.Header.Get("Retry-After") != "90" {
		t.Errorf("%v", out.Header)
	}
	s.RateLimit(PirateWeather, 0)
	if out, _ := ask(t, s, http.MethodGet, strings.Replace(address, "/key/", "/"+WrongKey+"/", 1), "", ""); out.StatusCode != 401 {
		t.Errorf("the wrong key gives %d", out.StatusCode)
	}
	s.Silence(PirateWeather, true)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	r, _ := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if _, err := s.RoundTrip(r); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("silence gives %v", err)
	}
	if _, err := s.RoundTrip(&http.Request{Method: http.MethodGet, URL: &url.URL{Scheme: "https", Host: "www.example.com"}}); err == nil {
		t.Error("an unknown host answers")
	}
}
