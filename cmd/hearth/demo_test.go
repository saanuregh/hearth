package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/saanuregh/hearth/internal/miio/miiotest"
	"github.com/saanuregh/hearth/internal/tuya/wire"
	"github.com/saanuregh/hearth/internal/view"
)

// startDemo runs a demo on a free port. The function it gives stops it and says how that went.
func startDemo(t *testing.T, state situation) (*demo, *browser, *written, func() error) {
	t.Helper()
	log := &written{}
	d, err := newDemo(t.Context(), state, slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.close)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.run(ctx, l) }()
	stopped := false
	stop := func() error {
		if stopped {
			return nil
		}
		stopped = true
		cancel()
		return <-done
	}
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Error(err)
		}
	})
	return d, newBrowser(t, "tcp", l.Addr().String()), log, stop
}

// complete is a view in which every device and service has answered.
func complete(v view.View) bool {
	return !slices.ContainsFunc(v.Rows, func(r view.Row) bool { return r.Text == "" || r.Text == "–" }) &&
		!slices.ContainsFunc(v.Numbers, func(n view.Number) bool { return n.Value == "–" }) && v.Sky != nil
}

func TestDemoEvening(t *testing.T) {
	t.Parallel()
	d, b, _, _ := startDemo(t, evening)
	v := b.until("a complete evening", func(v view.View) bool {
		event := func(i view.Item) bool { return i.TaskID == "" }
		task := func(i view.Item) bool { return i.TaskID != "" }
		mood := func(m view.Mood) bool { return m.On }
		return complete(v) && slices.ContainsFunc(v.Moods, mood) && v.Music.State == view.MusicPlaying &&
			slices.ContainsFunc(v.Day.Items, event) && slices.ContainsFunc(v.Day.Items, task)
	})
	for _, m := range v.Moods {
		if m.On != (m.ID == "evening") {
			t.Errorf("the mood %s is marked: %v", m.ID, m.On)
		}
	}
	var year, day view.Chart
	_, text := b.ask("GET", "/api/chart/power?span=year&from="+time.Now().AddDate(-1, 0, 0).Format(time.DateOnly), "")
	if err := json.Unmarshal([]byte(text), &year); err != nil || year.Parts != 12 || year.Values[11] == nil || year.Later == "" || len(year.Rows) < 3 {
		t.Errorf("last year is %v, %s", err, text)
	}
	_, text = b.ask("GET", "/api/chart/light-main.on", "")
	if err := json.Unmarshal([]byte(text), &day); err != nil || day.Shape != view.ShapeLamp || len(day.Blocks) == 0 {
		t.Errorf("the lamp today is %v, %s", err, text)
	}
	if v.Rows[0].Text != "45%" || !v.Rows[1].On || len(v.Trouble) > 0 {
		t.Errorf("rows %+v, trouble %+v", v.Rows, v.Trouble)
	}
	if n := v.Numbers; n[0].Value != "26.5°" || !strings.Contains(n[0].Label, "62%") || n[1].Value != "5" {
		t.Errorf("the numbers are %+v", n)
	}
	for _, a := range v.Accounts {
		if !a.SignedIn {
			t.Errorf("%s is not signed in", a.Name)
		}
	}
	for _, thing := range v.Room.Things {
		if thing.ID == "purifier" && !strings.Contains(thing.Text, "82%") {
			t.Errorf("the purifier says %q", thing.Text)
		}
	}

	if a, _ := b.ask("GET", "/api/art/"+v.Music.Art, ""); a.StatusCode != 200 || a.Header.Get("Content-Type") != "image/jpeg" {
		t.Errorf("the art answers %s", a.Status)
	}
	if a, text := b.ask("POST", "/api/things/light-main", `{"level":70}`); a.StatusCode != 202 {
		t.Fatalf("a level answers %s: %s", a.Status, text)
	}
	b.until("the confirmed level", func(v view.View) bool { return v.Rows[0].Text == "70%" && v.Rows[0].Note == "" })
	if steps, _ := wire.As[int](d.devices.lampsAndPlugs["light-main"].Get(), 22); steps != 700 {
		t.Errorf("the lamp itself is at %d", steps)
	}
	if a, _ := b.ask("POST", "/api/things/power-pc?confirmed=1", `{"on":false}`); a.StatusCode != 202 {
		t.Fatalf("switching the PC off answers %s", a.Status)
	}
	b.until("a PC that takes nothing", func(v view.View) bool { return !v.Power.Plugs[0].On && strings.HasPrefix(v.Power.Plugs[0].Watts, "0") })
}

func TestDemoPowerMoves(t *testing.T) {
	t.Parallel()
	_, b, _, _ := startDemo(t, evening)
	var first string
	b.until("another number of watts", func(v view.View) bool {
		if !complete(v) {
			return false
		}
		if first == "" {
			first = v.Power.Now
		}
		return v.Power.Now != first
	})
}

func TestDemoTrouble(t *testing.T) {
	t.Parallel()
	d, b, _, _ := startDemo(t, trouble)
	v := b.until("poor air", func(v view.View) bool { return complete(v) && v.Numbers[1].Alarm })
	if v.Numbers[1].Value != "82" || len(v.Trouble) == 0 {
		t.Errorf("dust %+v, trouble %+v", v.Numbers[1], v.Trouble)
	}
	if !strings.Contains(v.Weather.Rain, "Rain from") {
		t.Errorf("the weather says %q", v.Weather.Rain)
	}
	if d.devices.purifier.Get(miiotest.MotorSpeed) != 2300 {
		t.Error("the fan is not at its top speed")
	}
}

func TestDemoSilent(t *testing.T) {
	t.Parallel()
	_, b, _, _ := startDemo(t, silent)
	b.until("a lamp without an answer", func(v view.View) bool {
		lamps := v.Light["mood"].Lamps
		return len(lamps) == 2 && lamps[1].Dead && !lamps[0].Dead && !v.Rows[0].Dead
	})
}

func TestDemoSignsInWithoutLeavingHearth(t *testing.T) {
	t.Parallel()
	d, b, _, _ := startDemo(t, signedOut)
	v := b.until("nobody signed in", func(v view.View) bool { return len(v.Accounts) == 2 })
	if v.Accounts[0].SignedIn || v.Accounts[1].SignedIn || v.Day.Notice == nil || v.Music.State != view.MusicSignedOut {
		t.Fatalf("the demo starts signed in: %+v", v.Accounts)
	}
	for _, account := range []string{"google", "spotify"} {
		a, _ := b.ask("GET", "/login/"+account, "")
		to, err := url.Parse(a.Header.Get("Location"))
		if a.StatusCode != 302 || err != nil || to.Host != "" || to.Path != "/login/"+account+"/callback" {
			t.Fatalf("the sign-in leaves Hearth: %s %v", a.Status, to)
		}
		if a, _ = b.ask("GET", to.String(), ""); a.StatusCode != 303 || a.Header.Get("Location") != "/?page=accounts" {
			t.Fatalf("the sign-in ends with %s %s", a.Status, a.Header.Get("Location"))
		}
	}
	b.until("calendar and music", func(v view.View) bool {
		return v.Accounts[0].SignedIn && v.Accounts[1].SignedIn && v.Music.State == view.MusicPlaying && len(v.Day.Items) > 0
	})
	// And as in a real home, the service can end it.
	d.services.SignOut("spotify")
	b.ask("POST", "/api/things/spotify", `{"play":false}`)
	b.until("an ended sign-in", func(v view.View) bool { return !v.Accounts[1].SignedIn })
}

func TestDemoStopsCleanly(t *testing.T) {
	t.Parallel()
	d, b, _, stop := startDemo(t, evening)
	b.until("a complete evening", complete)
	// Browsers open connections ahead and may never use them. The web server waits a while for those.
	unused, err := net.Dial("tcp", strings.TrimPrefix(b.base, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer unused.Close()
	b.ask("GET", "/health", "") // by now the server has accepted it
	start := time.Now()
	if err := stop(); err != nil {
		t.Error(err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("it took %v to stop", took)
	}
	var out strings.Builder
	today := time.Now().In(d.config.House.Zone).Format(time.DateOnly)
	if err := historyCommand([]string{"export", "--state", d.folder, "--from", today, "light-main"}, &out); err != nil || !strings.Contains(out.String(), ",light-main.level,45\n") {
		t.Errorf("the history was not saved: %v\n%s", err, out.String())
	}
	d.close()
	if _, err := os.Stat(d.folder); !os.IsNotExist(err) {
		t.Errorf("the demo leaves its folder: %v", err)
	}
}

func TestSecretsNeverInViewOrLog(t *testing.T) {
	t.Parallel()
	d, b, log, stop := startDemo(t, evening)
	b.until("a complete evening", complete)
	month := time.Now().Format("2006-01")
	for _, path := range []string{"/health", "/api/history", "/api/chart/light-main.on", "/api/chart/power?span=year", "/api/chart/hush", "/api/days/" + month, "/api/days/hush", "/manifest.webmanifest", "/", "/login/nobody"} {
		b.ask("GET", path, "")
	}
	b.ask("GET", "/login/google/callback?code=hush-code&state=hush-state", "")
	b.ask("GET", "/login/spotify/callback?error=hush-error&state=hush-state", "")
	b.ask("POST", "/api/things/light-main", `{"level":0}`)
	b.ask("POST", "/api/things/light-main", `{"level":20}`)
	d.devices.lampsAndPlugs["light-main"].Silence()
	b.ask("POST", "/api/things/light-main", `{"level":30}`) // a failure reaches the log
	d.services.SignOut("google")
	b.ask("GET", "/api/days/2024-02", "")
	b.until("the failure", func(v view.View) bool { return v.Rows[0].Warn != "" })
	b.until("the ended sign-in", func(v view.View) bool { return !v.Accounts[0].SignedIn })
	if err := stop(); err != nil {
		t.Error(err)
	}

	secrets := []string{"hush-code", "hush-state", "hush-error", "fake-google-", "fake-spotify-", "demo-client-secret"}
	for _, thing := range d.config.Things {
		if thing.Key != "" {
			secrets = append(secrets, thing.Key)
		}
		var own struct {
			Address, Device, Version, List string
			Calendars                      any
			Has                            []string
		}
		if err := thing.Decode(&own); err != nil {
			t.Fatal(err)
		}
		if own.Device != "" && !slices.Contains(secrets, own.Device) {
			secrets = append(secrets, own.Device)
		}
	}
	if len(secrets) != 6+8+1 {
		t.Errorf("only %d secrets are looked for", len(secrets))
	}
	for _, hidden := range secrets {
		if strings.Contains(b.seen.String(), hidden) {
			t.Errorf("Hearth sent %q", hidden)
		}
		for line := range strings.Lines(log.String()) {
			if strings.Contains(line, hidden) {
				t.Errorf("the log holds %q: %s", hidden, line)
			}
		}
	}
	if !strings.Contains(log.String(), "sign-in failed") || !strings.Contains(log.String(), "command failed") {
		t.Errorf("the log is too quiet to prove anything:\n%s", log)
	}
}

func TestDemoRooms(t *testing.T) {
	t.Parallel()
	d, b, _, _ := startDemo(t, rooms)
	v := b.until("a complete home", complete)
	if len(d.config.Warnings) > 0 || len(v.Rows) != 3 || v.Rows[0].Icon == "" || len(v.Devices) != 4 || v.Numbers[0].Label != "Bedroom" {
		t.Errorf("warnings %q, rows %+v, %d rooms, numbers %+v", d.config.Warnings, v.Rows, len(v.Devices), v.Numbers)
	}
	if a, text := b.ask("POST", "/api/things/film?screen=bedroom", `{"on":true}`); a.StatusCode != 202 {
		t.Fatalf("a mood answers %s: %s", a.Status, text)
	}
	b.until("Film in the living room alone", func(v view.View) bool {
		return v.Rows[0].Text == "20%" && v.Rows[1].Text == "80%" && v.Rows[2].Text == "30%" && v.Moods[1].On
	})
}
