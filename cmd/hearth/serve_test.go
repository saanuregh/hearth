package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/saanuregh/hearth/internal/config"
	"github.com/saanuregh/hearth/internal/fake"
	"github.com/saanuregh/hearth/internal/view"
)

// emptyHome has no thing, so that serving it contacts nothing.
const emptyHome = `[home]
timezone = "Europe/Berlin"
location = [52.52, 13.40]
`

func write(t *testing.T, name, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// startServing runs `hearth serve` until the function it gives is called.
func startServing(t *testing.T, args ...string) (log *written, stop func() error) {
	t.Helper()
	log = &written{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, args, log) }()
	t.Cleanup(cancel)
	for range 200 {
		if strings.Contains(log.String(), "Hearth answers") {
			return log, func() error { cancel(); return <-done }
		}
		select {
		case err := <-done:
			t.Fatalf("it ended: %v\n%s", err, log)
		case <-time.After(20 * time.Millisecond):
		}
	}
	t.Fatalf("it does not answer:\n%s", log)
	return nil, nil
}

func TestServeOnSocket(t *testing.T) {
	folder := t.TempDir()
	socket, state := filepath.Join(folder, "hearth.sock"), filepath.Join(folder, "state")
	// A Hearth that was killed leaves its socket behind.
	dead, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	dead.SetUnlinkOnClose(false)
	dead.Close()

	args := []string{"--config", write(t, "home.toml", emptyHome), "--state", state, "--socket", socket}
	log, stop := startServing(t, args...)
	info, err := os.Stat(socket)
	if err != nil || info.Mode().Perm() != 0o660 {
		t.Errorf("the socket has mode %v, %v", info.Mode(), err)
	}
	if info, err := os.Stat(state); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("the state folder has mode %v, %v", info.Mode(), err)
	}
	b := newBrowser(t, "unix", socket)
	if a, text := b.ask("GET", "/health", ""); a.StatusCode != http.StatusOK || text != "ok\n" {
		t.Errorf("health answers %s %q", a.Status, text)
	}
	b.until("a view", func(v view.View) bool { return v.Run != "" })

	for folder, want := range map[string]string{state: "another Hearth", t.TempDir(): "another program answers"} {
		if err := serve(t.Context(), append(slices.Clone(args), "--state", folder), &written{}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("a second Hearth on the same socket gives %v, want %q", err, want)
		}
	}
	if err := nobodyServes(t.Context(), "unix", socket); err == nil || !strings.Contains(err.Error(), "stop it first") {
		t.Errorf("a probe beside a running Hearth gives %v", err)
	}
	b.ask("GET", "/health", "") // the first one is not disturbed

	start := time.Now()
	if err := stop(); err != nil {
		t.Errorf("stopping gives %v\n%s", err, log)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("it took %v to stop", took)
	}
	if logs, err := filepath.Glob(filepath.Join(state, "history-1", "*", "*.log")); err != nil || len(logs) == 0 {
		t.Errorf("the history was not saved: %v", err)
	}
	if _, err := os.Stat(socket); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the socket is still there: %v", err)
	}
	if err := nobodyServes(t.Context(), "unix", socket); err != nil {
		t.Errorf("a probe after Hearth stopped gives %v", err)
	}
}

// Each start renews at once, and Spotify may have replaced the refresh token when the stop comes.
func TestStopSavesARenewal(t *testing.T) {
	t.Parallel()
	c, err := config.Parse([]byte(emptyHome+"[things.music]\ndriver = \"spotify\"\n[accounts]\nspotify = \"client\"\n"), kinds)
	if err != nil {
		t.Fatal(err)
	}
	services, state := fake.New(time.Now), t.TempDir()
	p := parts{config: c, state: state, transport: services, log: slog.New(slog.DiscardHandler)}
	h, err := assemble(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := (&demo{hearth: h, services: services}).signIn(t.Context(), "spotify"); err != nil {
		t.Fatal(err)
	}
	saved := func() string {
		data, err := os.ReadFile(filepath.Join(state, "logins.json"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	first := saved()
	if err := h.hub.Discard(); err != nil {
		t.Fatal(err)
	}

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	p.transport = transport(func(r *http.Request) (*http.Response, error) {
		a, err := services.RoundTrip(r)
		if r.URL.Host == "accounts.spotify.com" {
			stop() // while the answer is on its way
			time.Sleep(500 * time.Millisecond)
		}
		return a, err
	})
	if h, err = assemble(p); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.run(ctx, l); err != nil {
		t.Error(err)
	}
	if saved() == first {
		t.Error("the new refresh token is lost")
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFailedStartIsOneLine(t *testing.T) {
	good := write(t, "home.toml", emptyHome)
	inTheWay := write(t, "file", "something")
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	state := t.TempDir()
	for _, c := range []struct {
		want string
		args []string
	}{
		{"usage: hearth serve", nil},
		{"usage: hearth serve", []string{"--config", good}},
		{"usage: hearth serve", []string{"--config", good, "--listen", "127.0.0.1:0", "--socket", "x"}},
		{"nothing.toml", []string{"--config", "nothing.toml", "--listen", "127.0.0.1:0"}},
		{"home.clock must be", []string{"--config", write(t, "wrong.toml", strings.Replace(emptyHome, "timezone", "clock = \"9h\"\nweek = \"x\"\ntimezone", 1)), "--listen", "127.0.0.1:0"}},
		{"At line 2", []string{"--config", write(t, "broken.toml", "[home\n"), "--listen", "127.0.0.1:0"}},
		{"not a thing", []string{"--config", good, "--secrets", write(t, "s.toml", "[keys]\nlamp = \"hush\"\n"), "--listen", "127.0.0.1:0"}},
		{"state folder", []string{"--config", good, "--state", inTheWay + "/state", "--listen", "127.0.0.1:0"}},
		{"not a socket", []string{"--config", good, "--state", state, "--socket", inTheWay}},
		{"address already in use", []string{"--config", good, "--state", state, "--listen", taken.Addr().String()}},
	} {
		err := serve(t.Context(), c.args, &written{})
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "\n") || strings.Contains(err.Error(), "hush") {
			t.Errorf("%v gives %v, want one line with %q", c.args, err, c.want)
		}
	}
	if data, err := os.ReadFile(inTheWay); err != nil || string(data) != "something" {
		t.Error("the file in the way was touched")
	}
}

func TestEverySignInHasAProvider(t *testing.T) {
	for _, k := range kinds {
		if k.Account == "" {
			continue
		}
		found := false
		for _, p := range providers {
			found = found || p.ID == k.Account
		}
		if !found {
			t.Errorf("%s needs the sign-in %q, which logins.go does not list", k.Name, k.Account)
		}
	}
}

func TestCheckSecrets(t *testing.T) {
	var out, warnings strings.Builder
	if err := checkCommand([]string{example}, &out, &warnings); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "[accounts]\ngoogle = \"...\"\n") || warnings.Len() > 0 {
		t.Errorf("the check says %q and %q", &out, &warnings)
	}
	some := write(t, "secrets.toml", "[keys]\nlight-main = \"hush\"\n")
	if err := checkCommand([]string{example, "--secrets", some}, &out, &warnings); err != nil {
		t.Fatal(err)
	}
	text := warnings.String()
	if !strings.Contains(text, "[keys] has no purifier\n") || !strings.Contains(text, "[accounts] has no google\n") ||
		strings.Contains(text, "no light-main") || strings.Contains(text, "hush") {
		t.Errorf("the warnings are %q", text)
	}
	wrong := write(t, "secrets.toml", "[keys]\nlight-man = \"hush\"\n")
	if err := checkCommand([]string{"--secrets", wrong, example}, &out, &warnings); err == nil || !strings.Contains(err.Error(), "not a thing") {
		t.Errorf("a wrong secrets file gives %v", err)
	}
	if err := checkCommand(nil, &out, &warnings); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Errorf("no file gives %v", err)
	}
}
