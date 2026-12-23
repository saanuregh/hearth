package server

import (
	"net/url"
	"strings"
	"testing"

	"github.com/saanuregh/hearth/internal/view"
)

func (r *rig) liveOn(screen string) *stream {
	return r.liveAt("/api/live?" + url.Values{"screen": {screen}}.Encode())
}

func TestEachClientGetsItsScreen(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		whole, hall := r.live(), r.liveOn("hall")
		if a, b := whole.view(), hall.view(); len(a.Rows) != 2 || len(b.Rows) != 1 || len(b.Moods) != 0 || !b.Screens[1].On {
			t.Fatalf("they show %d and %d lamps, %+v", len(a.Rows), len(b.Rows), b.Screens)
		}
		a := r.wants(202, "POST", "/api/things/lamp?screen=hall", `{"level":30}`)
		if v := decoded[view.View](t, a.body); len(v.Rows) != 1 || level(v) != 30 {
			t.Errorf("the answer is for another screen: %+v", v.Rows)
		}
		if a, b := whole.view(), hall.view(); level(a) != 30 || level(b) != 30 {
			t.Errorf("a change on one screen shows %d and %d", level(a), level(b))
		}
		// A mood that is on no screen of this client works too.
		r.wants(202, "POST", "/api/things/late-film?screen=hall", `{"on":true}`)
		if h := decoded[view.History](t, r.wants(200, "GET", "/api/history?screen=hall", "").body); len(h.Lines) != 0 {
			t.Errorf("the hall has no graphs, but gets %d", len(h.Lines))
		}
	})
}

func TestUnknownScreen(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		const name = "no-such-<b>"
		v := r.liveOn(name).view()
		if !v.Choose || len(v.Screens) != 2 || len(v.Rows) != 0 || v.Build != r.server.web.build {
			t.Errorf("it shows %+v", v)
		}
		before := len(r.lamp.Seen())
		for _, a := range []reply{
			r.wants(404, "POST", "/api/things/lamp?screen="+url.QueryEscape(name), `{"on":false}`),
			r.wants(404, "GET", "/api/history?screen="+url.QueryEscape(name), ""),
			r.wants(404, "GET", "/manifest.webmanifest?screen="+url.QueryEscape(name), ""),
		} {
			if strings.Contains(a.body, "no-such-") {
				t.Errorf("%s repeats the name: %s", a.Request.URL.Path, a.body)
			}
		}
		if len(r.lamp.Seen()) != before {
			t.Error("a command for an unknown screen reached the lamp")
		}
		if len(r.server.screens) != 2 {
			t.Error("the server remembers an unknown screen")
		}
	})
}

func TestEachScreenIsAnApp(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		type app struct {
			Name, ID string
			Short    string `json:"short_name"`
			Start    string `json:"start_url"`
			Scope    string
			Display  string
		}
		whole := decoded[app](t, r.wants(200, "GET", "/manifest.webmanifest", "").body)
		hall := decoded[app](t, r.wants(200, "GET", "/manifest.webmanifest?screen=hall", "").body)
		if want := (app{"Hearth", "/", "Hearth", "/", "/", "standalone"}); whole != want {
			t.Errorf("the first screen is installed as %+v", whole)
		}
		if want := (app{"Hearth, Hall", "/?screen=hall", "Hall", "/?screen=hall", "/", "fullscreen"}); hall != want {
			t.Errorf("the hall is installed as %+v", hall)
		}
	})
}

func TestScreenSurvivesDetours(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		leads := func(want, path string, headers ...string) {
			t.Helper()
			if got := r.wants(303, "GET", path, "", headers...).Header.Get("Location"); got != want {
				t.Errorf("%s leads to %s, want %s", path, got, want)
			}
		}
		leads("/?screen=hall", "/?mood=late-film&screen=hall", "Sec-Fetch-Site", "cross-site")
		// An old name must not become the first screen, whose "Off" is for the whole home.
		leads("/?screen=-", "/?mood=late-film&screen=other", "Sec-Fetch-Site", "cross-site")
		leads("/?screen=-", "/?mood=late-film&screen=hall%", "Sec-Fetch-Site", "cross-site")
		if v := r.liveAt("/api/live?screen=hall;x").view(); !v.Choose {
			t.Error("a broken address shows the first screen")
		}

		page := r.wants(302, "GET", "/login/google?screen=hall", "").Header.Get("Location")
		back, err := r.services.Approve(page)
		if err != nil {
			t.Fatal(err)
		}
		leads("/?page=accounts&screen=hall", "/login/google/callback?"+back.Encode())
		leads("/?page=accounts&screen=-", "/login/google/callback?"+back.Encode()) // used already

		page = r.wants(302, "GET", "/login/google?screen=other", "").Header.Get("Location")
		if back, err = r.services.Approve(page); err != nil {
			t.Fatal(err)
		}
		leads("/?page=accounts&screen=-", "/login/google/callback?"+back.Encode())
	})
}
