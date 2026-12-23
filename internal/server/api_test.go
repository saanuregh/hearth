package server

import (
	"image/jpeg"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/saanuregh/hearth/internal/fake"
	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/view"
)

func TestAnswerShowsWhatWasAsked(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		r.lamp.Delay = time.Second // the lamp confirms later than the answer comes
		r.lamp.Runs()              // passes the change on to the script's goroutine
		a := r.wants(202, "POST", "/api/things/lamp", `{"level":30}`)
		if v := decoded[view.View](t, a.body); level(v) != 30 {
			t.Errorf("the answer shows %d%%", level(v))
		}
		if a := r.wants(202, "POST", "/api/things/late-film", `{"on":true}`); level(decoded[view.View](t, a.body)) != 20 {
			t.Errorf("the answer to a mood does not show it: %s", a.body)
		}
	})
}

func TestWrongCommandsAreRefused(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		time.Sleep(11 * time.Second) // until the hub calls the mute lamp silent
		for _, c := range []struct {
			status           int
			path, body, says string
		}{
			{400, "/api/things/lamp", `{"level":101}`, "level must be 1 to 100"},
			{400, "/api/things/lamp", `{"levl":10}`, "levl"},
			{400, "/api/things/lamp", `{"level":10}{"level":20}`, "more than one"},
			{400, "/api/things/lamp", `{"level":10} x`, "not a change"},
			{400, "/api/things/lamp", ``, "not a change"},
			{400, "/api/things/lamp", `null`, "nothing to change"},
			{413, "/api/things/lamp", `{"add":"` + strings.Repeat("a", largestChange) + `"}`, "at most 16384 bytes"},
			{404, "/api/things/lmap", `{"on":true}`, "no such thing"},
			{409, "/api/things/far", `{"on":true}`, "does not answer"},
		} {
			a := r.wants(c.status, "POST", c.path, c.body)
			if text := decoded[map[string]string](t, a.body)["error"]; !strings.Contains(text, c.says) {
				t.Errorf("%s %.40s says %q, want %q", c.path, c.body, text, c.says)
			}
		}
		r.wants(415, "POST", "/api/things/lamp", `{"on":true}`, "Content-Type", "text/plain")
		r.wants(202, "POST", "/api/things/lamp", `{"on":true}`, "Content-Type", "application/json; charset=utf-8")
		if seen := r.lamp.Seen(); len(seen) > 1 {
			t.Errorf("a refused command reached the lamp: %+v", seen)
		}
	})
}

func TestOtherSitesAreRejected(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		for _, headers := range [][]string{
			{"Sec-Fetch-Site", "cross-site"},
			{"Sec-Fetch-Site", "same-site"},
			{"Origin", "https://evil.example.com"},
			{"Origin", "null"},
		} {
			a := r.wants(403, "POST", "/api/things/lamp", `{"on":false}`, headers...)
			if !strings.Contains(decoded[map[string]string](t, a.body)["error"], "other sites") {
				t.Errorf("%v: %s", headers, a.body)
			}
		}
		if len(r.lamp.Seen()) > 0 {
			t.Error("a command from another site reached the lamp")
		}
		// Reading makes Hearth ask Google, and a start pushes out another one, so an image on a page may do neither.
		asked := len(r.services.Requests())
		for _, path := range []string{"/api/days/2000-01", "/api/history", "/api/chart/power", "/api/art/x", "/login/google"} {
			r.wants(403, "GET", path, "", "Sec-Fetch-Site", "cross-site")
		}
		if len(r.services.Requests()) > asked {
			t.Error("a page of another site made Hearth ask a service")
		}
		r.wants(303, "GET", "/login/google/callback", "", "Sec-Fetch-Site", "cross-site") // Google sends the browser here
		r.wants(200, "GET", "/api/history", "", "Sec-Fetch-Site", "same-origin")
		r.wants(302, "GET", "/login/google", "", "Sec-Fetch-Site", "same-origin")
		r.wants(202, "POST", "/api/things/lamp", `{"on":false}`, "Sec-Fetch-Site", "same-origin", "Origin", "https://hearth.example.com")
	})
}

// A page can point its own name at the address of Hearth, and is then the same site to a browser.
func TestForeignNameIsRefused(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRigOn(t, "tcp")
		for _, host := range []string{"evil.example:8480", "hearth.example.com", "127.0.0.1.example.com", "localhost.example.com:8480"} {
			for _, path := range []string{"/health", "/api/history", "/login/google"} {
				a := r.wants(421, "GET", path, "", "Host", host)
				if !strings.Contains(a.body, "--name") || strings.Contains(a.body, host) {
					t.Errorf("%s is told %q", host, a.body)
				}
			}
			r.wants(421, "POST", "/api/things/lamp", `{"on":false}`, "Host", host)
			r.wants(421, "GET", "/api/history", "", "Host", host, "X-Forwarded-Host", "home.example.com")
		}
		if len(r.lamp.Seen()) > 0 {
			t.Error("a command under a foreign name reached the lamp")
		}
		for _, host := range []string{"127.0.0.1:8480", "192.0.2.7", "[::1]:8480", "[2001:db8::1]", "localhost:8480", "LocalHost", "home.example.com", "Home.Example.com:443"} {
			r.wants(200, "GET", "/api/history", "", "Host", host)
		}
	})
}

func TestCuttingNeedsConfirmation(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		r.wants(428, "POST", "/api/things/pc", `{"on":false}`)
		r.wants(428, "POST", "/api/things/pc?confirmed=0", `{"on":false}`)
		if on := r.hub.Snapshot().Thing("pc").On(); !on {
			t.Fatal("the plug went off without a confirmation")
		}
		a := r.wants(202, "POST", "/api/things/pc?confirmed=1", `{"on":false}`)
		if v := decoded[view.View](t, a.body); v.Power.Plugs[0].On {
			t.Error("the answer still shows the plug as on")
		}
	})
}

func TestLockedPlugIsRefused(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		for _, path := range []string{"/api/things/router", "/api/things/router?confirmed=1"} {
			r.wants(403, "POST", path, `{"on":false}`)
			r.wants(403, "POST", path, `{"on":true}`)
		}
	})
}

// signIn does what a browser does: it follows Hearth to the service, and the service back to Hearth.
func (r *rig) signIn(account string) {
	r.Helper()
	page := r.wants(302, "GET", "/login/"+account, "").Header.Get("Location")
	back, err := r.services.Approve(page)
	if err != nil {
		r.Fatal(err)
	}
	a := r.wants(303, "GET", "/login/"+account+"/callback?"+back.Encode(), "")
	if to := a.Header.Get("Location"); to != "/?page=accounts" {
		r.Fatalf("the sign-in ends at %q", to)
	}
	time.Sleep(time.Second)
	synctest.Wait()
}

func TestArtOnlyForIssuedHashes(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		r.signIn("spotify")
		art := r.live().view().Music.Art
		if art == "" {
			t.Fatal("the view names no picture")
		}
		for range 3 {
			a := r.wants(200, "GET", "/api/art/"+art, "")
			if _, err := jpeg.Decode(strings.NewReader(a.body)); err != nil || a.Header.Get("Content-Type") != "image/jpeg" {
				t.Errorf("the picture is %q, %v", a.Header.Get("Content-Type"), err)
			}
			if c := a.Header.Get("Cache-Control"); !strings.HasPrefix(c, "private, max-age=31536000") {
				t.Errorf("Cache-Control is %q", c)
			}
		}
		fetched := func() (n int) {
			for _, q := range r.services.Requests() {
				if strings.Contains(q, "i.scdn.co") {
					n++
				}
			}
			return n
		}
		if n := fetched(); n != 1 {
			t.Errorf("the picture was fetched %d times", n)
		}
		r.wants(404, "GET", "/api/art/"+view.ArtID("https://i.scdn.co/image/00000000-300"), "")
		r.wants(404, "GET", "/api/art/"+url.PathEscape("https://i.scdn.co/image/00000000-300"), "")
		if n := fetched(); n != 1 {
			t.Error("a picture that no view named was fetched")
		}
		// The next song's picture joins it, and the one before stays for the screens that still show it.
		for range 2 { // the first two songs are from one album
			r.wants(202, "POST", "/api/things/music", `{"skip":"next"}`)
		}
		time.Sleep(5 * time.Second)
		if next := r.live().view().Music.Art; next == art {
			t.Error("the next song has the same picture")
		} else {
			r.wants(200, "GET", "/api/art/"+next, "")
		}
		r.wants(200, "GET", "/api/art/"+art, "")
	})
}

func TestMonthOnRequest(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		month := time.Now().Format("2006-01")
		r.wants(502, "GET", "/api/days/"+month, "") // nobody is signed in
		r.signIn("google")
		m := decoded[view.MonthDays](t, r.wants(200, "GET", "/api/days/"+month, "").body)
		var titles []string
		for _, i := range m.Items {
			titles = append(titles, i.Title)
		}
		if !strings.Contains(strings.Join(titles, ","), "Rent due") {
			t.Errorf("this month has %v", titles)
		}
		if m := decoded[view.MonthDays](t, r.wants(200, "GET", "/api/days/1999-06", "").body); len(m.Items) > 0 {
			t.Errorf("another month gives %+v", m) // the bubble's clock starts in 2000
		}
		for _, wrong := range []string{"1994-12", "2005-02", "2000-13", "2000-1", "today", "2000-01-01"} {
			r.wants(400, "GET", "/api/days/"+wrong, "")
		}
		r.wants(200, "GET", "/api/days/1995-01", "")
		r.wants(200, "GET", "/api/days/2005-01", "")
		r.services.Silence(fake.Google, true)
		start := time.Now()
		r.wants(502, "GET", "/api/days/2000-03", "")
		if took := time.Since(start); took > eventsWithin {
			t.Errorf("a silent calendar kept the request for %v", took)
		}
	})
}

func TestHistory(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		time.Sleep(3 * time.Hour)
		h := decoded[view.History](t, r.wants(200, "GET", "/api/history", "").body)
		if len(h.Lines) != 1 || h.Since == "" || h.Lines[0].Points[0] != nil {
			t.Fatalf("the history is %+v", h)
		}
		if points := h.Lines[0].Points; h.Lines[0].High != "120" || *points[len(points)-1] != 1 {
			t.Errorf("it goes up to %s, want the 120 W of both plugs", h.Lines[0].High)
		}
	})
}

func TestChart(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		time.Sleep(3 * time.Hour)
		c := decoded[view.Chart](t, r.wants(200, "GET", "/api/chart/power", "").body)
		if c.Span != home.SpanDay || c.Period != "Today" || c.More != "120 W now" || len(c.Moments) != 37 || c.Values[1] == nil || *c.Values[1] != 1 {
			t.Errorf("the power is %+v", c)
		}
		if c = decoded[view.Chart](t, r.wants(200, "GET", "/api/chart/lamp.on?span=month&from=1999-12-05", "").body); c.Notice == nil || c.Period != "December 1999" || c.Later != "2000-01-01" {
			t.Errorf("a time before the history is %+v", c)
		}
		for path, status := range map[string]int{
			"pc.power?span=decade": 400, "pc.power?from=yesterday": 400, "pc.power?from=2000-13-01": 400,
			"nothing": 404, "pc": 404, "pc.pm25": 404, "lamp.fault": 404, "calendar.temperature": 404, "..%2Flogins.json": 404,
		} {
			r.wants(status, "GET", "/api/chart/"+path, "")
		}
	})
}

func TestSignInComesBack(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		for _, c := range []struct{ host, forwarded, want string }{
			{"127.0.0.1:8480", "", "http://127.0.0.1:8480/login/google/callback"},
			{"localhost:8480", "", "http://localhost:8480/login/google/callback"},
			{"[::1]:8480", "", "http://[::1]:8480/login/google/callback"},
			{"hearth.example.com", "", "https://hearth.example.com/login/google/callback"},
			{"127.0.0.1:8480", "home.example.net", "https://home.example.net/login/google/callback"},
		} {
			a := r.wants(302, "GET", "/login/google", "", "Host", c.host, "X-Forwarded-Host", c.forwarded)
			to, err := url.Parse(a.Header.Get("Location"))
			if err != nil || to.Host != "accounts.google.com" || to.Query().Get("redirect_uri") != c.want {
				t.Errorf("%s %s comes back to %q", c.host, c.forwarded, to.Query().Get("redirect_uri"))
			}
			if a.Header.Get("Referrer-Policy") != "no-referrer" || a.Header.Get("Cache-Control") != "no-store" {
				t.Errorf("the headers of a sign-in are %v", a.Header)
			}
		}
		problem := func(path string, headers ...string) string {
			t.Helper()
			a := r.wants(303, "GET", path, "", headers...)
			if to := a.Header.Get("Location"); !strings.HasPrefix(to, "/?page=accounts") {
				t.Errorf("%s ends at %s", path, to)
			}
			if len(a.Cookies()) != 1 {
				t.Errorf("%s sets the cookies %v", path, a.Cookies())
				return ""
			}
			c := a.Cookies()[0]
			if c.Name != "hearth-problem" || c.Path != "/" || c.MaxAge != 60 || c.SameSite != http.SameSiteStrictMode || c.HttpOnly || !c.Secure {
				t.Errorf("%s sets the cookie %v", path, c)
			}
			text, err := url.QueryUnescape(c.Value)
			if err != nil {
				t.Error(err)
			}
			return text
		}
		if text := problem("/login/google", "X-Forwarded-Host", "a b/c@d"); !strings.Contains(text, "did not work") {
			t.Errorf("a strange host gives %q", text)
		}
		for _, path := range []string{"/login/nobody", "/login/nobody/callback?code=x&state=y"} {
			if a := r.wants(404, "GET", path, ""); strings.Contains(a.body, "nobody") || len(a.Cookies()) > 0 {
				t.Errorf("%s gives %q, %v", path, a.body, a.Cookies())
			}
		}
		for _, host := range []string{"127.0.0.1:8480", "localhost:8480"} {
			if c := r.wants(303, "GET", "/login/google/callback", "", "Host", host).Cookies(); len(c) != 1 || c[0].Secure {
				t.Errorf("on %s, which has no HTTPS, the cookies are %v", host, c)
			}
		}
		if text := problem("/login/google/callback?code=x&state=y"); !strings.Contains(text, "too old") {
			t.Errorf("a made-up answer gives %q", text)
		}
		back, err := r.services.Decline(r.wants(302, "GET", "/login/spotify", "").Header.Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		if text := problem("/login/spotify/callback?" + back.Encode()); !strings.Contains(text, "access was refused") {
			t.Errorf("a refusal gives %q", text)
		}
		if r.hub.Snapshot().Accounts[0].SignedIn || r.hub.Snapshot().Accounts[1].SignedIn {
			t.Error("somebody is signed in")
		}
		r.signIn("google")
		if v := r.live().view(); !v.Accounts[0].SignedIn {
			t.Error("the view does not show the sign-in")
		}
	})
}

func TestPicturesAreChecked(t *testing.T) {
	answer := func(status int, kind, body string) *http.Client {
		return &http.Client{Transport: roundTrip(func(*http.Request) *http.Response {
			w := newRecorder(status, kind, body)
			return w
		})}
	}
	for name, c := range map[string]struct {
		address string
		client  *http.Client
	}{
		"not https":   {"http://192.0.2.1/a", answer(200, "image/png", "x")},
		"not found":   {"https://a.example.com/a", answer(404, "image/png", "x")},
		"a page":      {"https://a.example.com/a", answer(200, "text/html", "x")},
		"a script":    {"https://a.example.com/a", answer(200, "image/svg+xml", "x")},
		"no kind":     {"https://a.example.com/a", answer(200, "", "x")},
		"nothing":     {"https://a.example.com/a", answer(200, "image/png", "")},
		"far too big": {"https://a.example.com/a", answer(200, "image/png", strings.Repeat("x", largestPicture+1))},
	} {
		if kind, _, err := fetch(t.Context(), c.client, c.address); err == nil {
			t.Errorf("%s is accepted as %s", name, kind)
		}
	}
	if _, data, err := fetch(t.Context(), answer(200, "image/png; a=b", "x"), "https://a.example.com/a"); err != nil || string(data) != "x" {
		t.Errorf("a good picture gives %q, %v", data, err)
	}

	var p pictures
	for i := range picturesKept + 5 {
		p.issue("https://a.example.com/" + strings.Repeat("a", i))
	}
	if first := p.find(view.ArtID("https://a.example.com/")); first != nil || len(p.known) != picturesKept {
		t.Errorf("%d pictures are kept", len(p.known))
	}
}
