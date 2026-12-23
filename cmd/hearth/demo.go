package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/saanuregh/hearth/examples"
	"github.com/saanuregh/hearth/internal/config"
	"github.com/saanuregh/hearth/internal/fake"
	"github.com/saanuregh/hearth/internal/login"
	"github.com/saanuregh/hearth/internal/server"
)

// situation is what the demo's home is like.
type situation string

const (
	evening   situation = "evening"
	trouble   situation = "trouble"
	signedOut situation = "signed-out"
	silent    situation = "silent"
	rooms     situation = "rooms"
)

var situations = []situation{evening, trouble, signedOut, silent, rooms}

func demoCommand(ctx context.Context, args []string, out, stderr io.Writer) error {
	f := newFlags("demo [--listen <address>] [--situation evening|trouble|signed-out|silent|rooms]")
	address := f.String("listen", "127.0.0.1:8480", "answer on this `address`")
	chosen := f.String("situation", string(evening), "how the invented `home` is: evening, trouble (dusty air, and rain to come), signed-out, silent (a lamp does not answer) or rooms (three of them, and a second screen at /?screen=bedroom)")
	others, err := parse(f, args)
	switch {
	case err != nil:
		return err
	case len(others) > 0 || !slices.Contains(situations, situation(*chosen)):
		return misused(f)
	}
	l, err := new(net.ListenConfig).Listen(ctx, "tcp", *address)
	if err != nil {
		return err
	}
	defer l.Close()
	d, err := newDemo(ctx, situation(*chosen), slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn})))
	if err != nil {
		return err
	}
	defer d.close()
	fmt.Fprintf(out, "Open http://%s in a browser. Everything in it is invented. Ctrl+C ends it.\n", l.Addr())
	return d.run(ctx, l)
}

// demo is the real hub, drivers and server in a home made of software.
type demo struct {
	*hearth
	config   *config.Config
	devices  *devices
	services *fake.Services
	folder   string
}

func newDemo(ctx context.Context, state situation, log *slog.Logger) (_ *demo, err error) {
	d := &demo{}
	defer func() {
		if err != nil {
			d.close()
		}
	}()
	if d.config, d.devices, err = demoHome(ctx, state); err != nil {
		return nil, err
	}
	if google, named := d.config.Accounts["google"]; named {
		google.Secret = "demo-client-secret"
		d.config.Accounts["google"] = google
	}
	zone := d.config.House.Zone
	d.services = fake.New(func() time.Time { return time.Now().In(zone) })
	if d.folder, err = os.MkdirTemp("", "hearth-demo-"); err != nil {
		return nil, err
	}
	if err := writePast(d.folder, d.config, time.Now()); err != nil {
		return nil, fmt.Errorf("the past of the demo: %w", err)
	}
	d.hearth, err = assemble(parts{
		config: d.config, state: d.folder, transport: d.services, log: log,
		signIns: func(l *login.Logins) server.SignIns { return agreed{l, d.services} },
	})
	if err != nil {
		return nil, err
	}
	d.arrange(state)
	if state == signedOut {
		return d, nil
	}
	for _, a := range d.logins.Accounts() {
		if err := d.signIn(ctx, a.ID); err != nil {
			return nil, fmt.Errorf("signing in to the invented %s: %w", a.Title, err)
		}
	}
	return d, nil
}

func (d *demo) arrange(state situation) {
	switch state {
	case evening, signedOut, rooms:
	case trouble:
		d.devices.dustyAir()
		f := d.services.Forecast()
		f.Icon, f.Cloud, f.Chances = "partly-cloudy", 0.5, []float64{0.05, 0.1, 0.2, 0.7, 0.8, 0.6, 0.3, 0.1}
		f.Days[0].Rain = 0.8
		d.services.SetForecast(f)
	case silent:
		d.devices.lampsAndPlugs["light-mood-neon"].Silence()
	}
}

func (d *demo) signIn(ctx context.Context, account string) error {
	back, err := agreed{d.logins, d.services}.Start(account, "http://localhost/login/"+account+"/callback", "")
	if err != nil {
		return err
	}
	u, err := url.Parse(back)
	if err != nil {
		return err
	}
	return d.logins.Finish(ctx, account, u.Query())
}

func (d *demo) run(ctx context.Context, l net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	d.devices.serve(ctx)
	return d.hearth.run(ctx, l)
}

func (d *demo) close() {
	if d.devices != nil {
		d.devices.close()
	}
	if d.folder != "" {
		os.RemoveAll(d.folder)
	}
}

// agreed signs in to the invented services. Its owner agrees at once, so the browser never leaves Hearth.
type agreed struct {
	*login.Logins
	services *fake.Services
}

// Start gives the address the service would send the browser back to. It has no host, so it works for every name that the
// demo is reached by.
func (a agreed) Start(account, redirect, from string) (string, error) {
	page, err := a.Logins.Start(account, redirect, from)
	if err != nil {
		return "", err
	}
	query, err := a.services.Approve(page)
	if err != nil {
		return "", err
	}
	back, err := url.Parse(redirect)
	if err != nil {
		return "", err
	}
	return (&url.URL{Path: back.Path, RawQuery: query.Encode()}).String(), nil
}

// demoHome reads the config with devices on addresses of this machine alone. The drivers always dial the same ports, so
// each device needs an address of its own, and each running demo a range of them.
func demoHome(ctx context.Context, state situation) (*config.Config, *devices, error) {
	home := examples.Home
	if state == rooms {
		home = examples.Rooms
	}
	for n := 0; ; n++ {
		text := strings.ReplaceAll(home, "192.0.2.", fmt.Sprintf("127.1.%d.", n))
		c, err := config.Parse([]byte(text), kinds)
		if err != nil {
			return nil, nil, fmt.Errorf("the demo's config: %w", err)
		}
		d, err := openDevices(ctx, c)
		if errors.Is(err, syscall.EADDRINUSE) && n < 255 {
			continue
		}
		return c, d, err
	}
}
