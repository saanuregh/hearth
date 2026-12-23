package server

import (
	"bytes"
	"compress/gzip"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

type roundTrip func(*http.Request) *http.Response

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func newRecorder(status int, kind, body string) *http.Response {
	w := httptest.NewRecorder()
	w.Header()["Content-Type"] = []string{kind}
	w.WriteHeader(status)
	io.WriteString(w, body)
	return w.Result()
}

const program = "\x00asm and a lot of code"

func zipped(text string) string {
	var packed bytes.Buffer
	z := gzip.NewWriter(&packed)
	z.Write([]byte(text))
	z.Close()
	return packed.String()
}

func fullBuild(t *testing.T, loader string) *web {
	t.Helper()
	a, err := newWeb(fstest.MapFS{
		"index.html":     {Data: []byte(`<script src="/wasm_exec.js?v=__BUILD__"></script>`)},
		"sw.js":          {Data: []byte(`const build = "__BUILD__", again = "__BUILD__"`)},
		"start.js":       {Data: []byte("start")},
		"icon-192.png":   {Data: []byte("\x89PNG")},
		"wasm_exec.js":   {Data: []byte(loader)},
		"hearth.wasm.gz": {Data: []byte(zipped(program))},
		"hearth.wasm.br": {Data: []byte("as brotli")},
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestWebApp(t *testing.T) {
	a := fullBuild(t, "loader")
	get := func(path string, headers ...string) *httptest.ResponseRecorder {
		q, w := httptest.NewRequest("GET", path, nil), httptest.NewRecorder()
		for i := 0; i < len(headers); i += 2 {
			q.Header.Set(headers[i], headers[i+1])
		}
		a.ServeHTTP(w, q)
		return w
	}
	const forever = "public, max-age=31536000, immutable"
	for _, c := range []struct{ path, accept, body, kind, encoding, cache string }{
		{"/", "", `<script src="/wasm_exec.js?v=` + a.build + `"></script>`, "text/html", "", "no-cache"},
		{"/?page=accounts", "", `<script src="/wasm_exec.js?v=` + a.build + `"></script>`, "text/html", "", "no-cache"},
		{"/sw.js", "", `const build = "` + a.build + `", again = "` + a.build + `"`, "text/javascript", "", "no-cache"},
		{"/icon-192.png", "", "\x89PNG", "image/png", "", "no-cache"},
		{"/wasm_exec.js?v=" + a.build, "", "loader", "text/javascript", "", forever},
		{"/start.js?v=" + a.build, "", "start", "text/javascript", "", forever},
		{"/start.js", "", "start", "text/javascript", "", "no-cache"},
		{"/wasm_exec.js?v=old", "", "loader", "text/javascript", "", "no-cache"},
		{"/hearth.wasm?v=" + a.build, "gzip, deflate, br, zstd", "as brotli", "application/wasm", "br", forever},
		{"/hearth.wasm", "gzip;q=1, br;q=0.5", "as brotli", "application/wasm", "br", "no-cache"},
		{"/hearth.wasm?v=" + a.build, "br;q=0, zstd, gzip;q=0.8", zipped(program), "application/wasm", "gzip", forever},
		{"/hearth.wasm", "gzip", zipped(program), "application/wasm", "gzip", "no-cache"},
		{"/hearth.wasm?v=" + a.build, "", program, "application/wasm", "", forever},
		{"/hearth.wasm", "br;q=0, gzip;q=0", program, "application/wasm", "", "no-cache"},
	} {
		w := get(c.path, "Accept-Encoding", c.accept)
		h := w.Header()
		if w.Code != 200 || w.Body.String() != c.body || !strings.HasPrefix(h.Get("Content-Type"), c.kind) ||
			h.Get("Content-Encoding") != c.encoding || h.Get("Cache-Control") != c.cache {
			t.Errorf("%s for %q gives %d %q %v", c.path, c.accept, w.Code, w.Body, h)
		}
	}
	if w := get("/", "If-None-Match", get("/").Header().Get("ETag")); w.Code != http.StatusNotModified {
		t.Errorf("an unchanged page is sent again: %d", w.Code)
	}
	for _, path := range []string{"/hearth.wasm.gz", "/hearth.wasm.br", "/nothing", "/../server.go", "/api/nothing"} {
		if w := get(path); w.Code != 404 {
			t.Errorf("%s gives %d", path, w.Code)
		}
	}
}

func TestBuildFollowsEveryFile(t *testing.T) {
	one, same, other := fullBuild(t, "loader"), fullBuild(t, "loader"), fullBuild(t, "loader 2")
	if one.build != same.build || one.build == other.build || len(one.build) < 8 {
		t.Errorf("builds %q, %q and %q", one.build, same.build, other.build)
	}
}

func TestPageWithoutTheApp(t *testing.T) {
	a, err := newWeb(fstest.MapFS{"index.html": {Data: []byte("loader")}, "sw.js": {Data: []byte("worker")}})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	a.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 503 || !strings.Contains(w.Body.String(), "not part of this build") || !strings.Contains(w.Body.String(), "make") {
		t.Errorf("the page is %d %s", w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	a.ServeHTTP(w, httptest.NewRequest("GET", "/hearth.wasm", nil))
	if w.Code != 404 {
		t.Errorf("a program that is not there gives %d", w.Code)
	}
}

func TestManifestNamesTheMoods(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		a := r.wants(200, "GET", "/manifest.webmanifest", "")
		m := decoded[struct {
			Name, Display string
			Background    string `json:"background_color"`
			Theme         string `json:"theme_color"`
			Icons         []icon
			Shortcuts     []shortcut
		}](t, a.body)
		if a.Header.Get("Content-Type") != "application/manifest+json" || a.Header.Get("Cache-Control") != "no-cache" {
			t.Errorf("its headers are %v", a.Header)
		}
		if m.Name != "Hearth" || m.Display != "standalone" || m.Background != "#0b0a0e" || m.Theme != "#0b0a0e" {
			t.Errorf("the manifest is %+v", m)
		}
		if len(m.Icons) != 2 || m.Icons[0].Src != "/icon-192.png" || m.Icons[1].Src != "/icon-512.png" || m.Icons[1].Purpose != "any maskable" {
			t.Errorf("the icons are %+v", m.Icons)
		}
		if len(m.Shortcuts) != 1 || m.Shortcuts[0] != (shortcut{"Film", "/?mood=late-film"}) {
			t.Errorf("the shortcuts are %+v", m.Shortcuts)
		}
	})
}

// The app does what its address asks for, so a link on another page must not bring a mood along.
func TestLinkFromElsewhereSetsNoMood(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		app := fullBuild(t, "loader")
		maps.Copy(r.server.web.files, app.files)
		maps.Copy(r.server.web.packed, app.packed)
		for _, path := range []string{"/?mood=late-film", "/?page=accounts&mood=late-film", "/?mood", "/index.html?mood=late-film"} {
			for _, from := range []string{"cross-site", "same-site", ""} {
				if a := r.wants(303, "GET", path, "", "Sec-Fetch-Site", from); a.Header.Get("Location") != "/" {
					t.Errorf("%s from %q leads to %q", path, from, a.Header.Get("Location"))
				}
			}
			for _, from := range []string{"none", "same-origin"} {
				r.wants(200, "GET", path, "", "Sec-Fetch-Site", from)
			}
		}
		r.wants(200, "GET", "/?page=accounts", "", "Sec-Fetch-Site", "cross-site")
	})
}

func TestSlowPhoneGetsTheWholeApp(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		app := fullBuild(t, "loader")
		maps.Copy(r.server.web.files, app.files)
		maps.Copy(r.server.web.packed, app.packed)
		packed := strings.Repeat("x", 1<<20)
		r.server.web.packed["gzip"] = io.NewSectionReader(strings.NewReader(packed), 0, int64(len(packed)))
		q, err := http.NewRequest("GET", "http://hearth.example.com/hearth.wasm", nil)
		if err != nil {
			t.Fatal(err)
		}
		q.Header.Set("Accept-Encoding", "gzip")
		a, err := r.client.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		defer a.Body.Close()
		start, got, piece := time.Now(), 0, make([]byte, 16<<10)
		for {
			n, err := io.ReadFull(a.Body, piece)
			if got += n; err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%d of %d bytes came, then after %v: %v", got, len(packed), time.Since(start), err)
			}
			time.Sleep(5 * time.Second)
		}
		if took := time.Since(start); got != len(packed) || took < 5*time.Minute {
			t.Errorf("%d of %d bytes in %v", got, len(packed), took)
		}
	})
}

func TestEveryAnswerIsSecured(t *testing.T) {
	inBubble(t, func(t *testing.T, r *rig) {
		check := func(a reply) {
			t.Helper()
			h, path := a.Header, a.Request.URL.Path
			for _, part := range []string{
				"default-src 'self'", "script-src 'self' 'wasm-unsafe-eval'", "img-src 'self' blob: data:",
				"font-src 'self' data: blob:", "frame-ancestors 'none'", "base-uri 'none'", "form-action 'self'",
			} {
				if !strings.Contains(h.Get("Content-Security-Policy")+";", part+";") {
					t.Errorf("%s: the policy lacks %s", path, part)
				}
			}
			if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") == "" {
				t.Errorf("%s: headers %v", path, h)
			}
		}
		for _, path := range []string{"/", "/nothing", "/sw.js", "/health", "/manifest.webmanifest", "/api/history", "/api/chart/power", "/api/days/x", "/api/art/x", "/login/x"} {
			check(r.ask("GET", path, ""))
		}
		check(r.ask("POST", "/api/things/lamp", "{}"))
		check(r.ask("POST", "/api/things/lamp", "{}", "Sec-Fetch-Site", "cross-site"))
		check(r.ask("DELETE", "/api/things/lamp", ""))
		if v := r.live().view(); v.Build != r.server.web.build {
			t.Errorf("the view names the build %q", v.Build)
		}
	})
}
