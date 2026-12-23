package main

import (
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/saanuregh/hearth/internal/view"
)

func TestChangeOf(t *testing.T) {
	for words, want := range map[string]string{
		"":                   `{"on":true}`,
		"off":                `{"on":false}`,
		"level=70 white=0.2": `{"level":70,"color":{"white":true,"warmth":0.2,"rgb":"#000000"}}`,
		"on color=#ff8a62":   `{"on":true,"color":{"rgb":"#ff8a62"}}`,
		"mode=quiet":         `{"mode":"quiet"}`,
		"pause":              `{"play":false}`,
		"volume=40":          `{"volume":40}`,
		"fade=30":            `{"fadeOut":30}`,
	} {
		c, err := changeOf(strings.Fields(words))
		if got, _ := json.Marshal(c); err != nil || string(got) != want {
			t.Errorf("%q gives %s, %v, want %s", words, got, err, want)
		}
	}
	for words, want := range map[string]string{
		"on off": "does not fit", "white=0.2 color=#ffffff": "does not fit", "level=1 level=2": "does not fit",
		"level": "is no setting", "level=bright": "is no setting", "color=red": "is no setting", "dim": "use on, off", "on=1": "use on, off",
	} {
		if _, err := changeOf(strings.Fields(words)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q gives %v, want %q", words, err, want)
		}
	}
}

func TestDo(t *testing.T) {
	t.Parallel()
	_, b, _, _ := startDemo(t, evening)
	b.until("a complete evening", complete)
	run := func(want string, args ...string) {
		t.Helper()
		err := do(t.Context(), append(args, "--at", b.base+"/"))
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%v gives %v, want %q", args, err, want)
		}
	}
	run("", "light-main", "level=70")
	b.until("the level", func(v view.View) bool { return v.Rows[0].Text == "70%" && v.Rows[0].Note == "" })
	run("", "film")
	b.until("the mood", func(v view.View) bool { return v.Rows[0].Text == "Off" && v.Rows[1].On })
	run("", "off")
	b.until("darkness", func(v view.View) bool { return v.Rows[1].Text == "Off" })

	run("add --confirmed", "power-pc", "off")
	run("it is locked", "power-accessories-1", "off", "--confirmed")
	run("there is no such thing", "attic")
	run("level must be 1 to 100", "light-main", "level=900")
	run("usage: hearth do")
	run("", "power-pc", "off", "--confirmed")
	b.until("the plug", func(v view.View) bool { return !v.Power.Plugs[0].On })
}

func TestDoSaysWhatIsWrong(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "s")
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	other := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/things/moved" {
			http.Redirect(w, r, "/elsewhere", http.StatusMovedPermanently)
			return
		}
		if r.URL.Path == "/api/things/named" {
			http.Error(w, "another name", http.StatusMisdirectedRequest)
			return
		}
		http.Error(w, "not Hearth", http.StatusBadGateway)
	})}
	go other.Serve(l)
	defer other.Close()
	for at, want := range map[string]string{
		"http://name:word@hearth": "more than a scheme", "https://hearth/sub": "more than a scheme",
		socket: "502", socket + "x": "does not answer", "ftp://hearth": "is no address", "http://127.0.0.1:1": "does not answer",
	} {
		if err := do(t.Context(), []string{"film", "--at", at}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("at %s it gives %v, want %q", at, err, want)
		}
	}
	if _, base, err := reach("http://[fe80::1%25eth0]:8480"); err != nil || base != "http://[fe80::1%25eth0]:8480" {
		t.Errorf("an address with a zone becomes %q, %v", base, err)
	}
	if err := do(t.Context(), []string{"named", "--at", socket}); err == nil || !strings.Contains(err.Error(), "--name") {
		t.Errorf("a name it does not know gives %v", err)
	}
	if err := do(t.Context(), []string{"moved", "--at", socket}); err == nil || !strings.Contains(err.Error(), "301") {
		t.Errorf("a redirect gives %v", err)
	}
}
