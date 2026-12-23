package tuya

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/BurntSushi/toml"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/tuya/tuyatest"
	"github.com/saanuregh/hearth/internal/tuya/wire"
)

func TestProbe(t *testing.T) {
	rgbStrip := wire.Points{20: wire.Of(true), 21: wire.Of("colour"), 24: wire.Of("00f003e803e8"), 53: wire.Of(30)}
	for name, c := range map[string]struct {
		points wire.Points
		driver string
		has    string
	}{
		"bulb":       {lampPoints(), "tuya-light", "dim white color"},
		"strip":      {rgbStrip, "tuya-light", "dim color"},
		"meter":      {plugPoints(), "tuya-plug", "meter"},
		"plain plug": {wire.Points{1: wire.Of(true), 9: wire.Of(0)}, "tuya-plug", ""},
	} {
		for _, version := range versions {
			for _, listed := range []bool{false, true} {
				if listed && version == wire.V35 {
					continue
				}
				synctest.Test(t, func(t *testing.T) {
					fake := tuyatest.New(tuyatest.Options{Version: version, Key: testKey, Points: c.points, Listed: listed})
					r, err := probe(t.Context(), fake.Dial, "192.0.2.11", testDevice, testKey)
					if err != nil {
						t.Fatalf("%s %s: %v", name, version, err)
					}
					if r.Version != version || len(r.Points) != len(c.points) {
						t.Errorf("%s %s, by list %v: found %s with %v", name, version, listed, r.Version, r.Points)
					}
					for i, p := range r.Points {
						if p.Value != string(c.points[p.ID]) || i > 0 && r.Points[i-1].ID >= p.ID {
							t.Errorf("%s %s: point %d is %s", name, version, p.ID, p.Value)
						}
					}
					for _, f := range fake.Received() {
						if len(f.Points) > 0 && !allNull(f.Points) {
							t.Errorf("%s %s: probing changed %v", name, version, f.Points)
						}
					}

					var file struct {
						Things map[string]struct {
							Driver, Name, Address, Device, Version string
							Has                                    []string
						}
					}
					if _, err := toml.Decode(r.Block("light-main"), &file); err != nil {
						t.Fatalf("%s: %v in\n%s", name, err, r.Block("light-main"))
					}
					got := file.Things["light-main"]
					if got.Driver != c.driver || got.Name != "Light main" || got.Address != "192.0.2.11" || got.Device != testDevice || got.Version != version || strings.Join(got.Has, " ") != c.has {
						t.Errorf("%s: the block is\n%s", name, r.Block("light-main"))
					}
				})
			}
		}
	}
}

func TestProbeFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := tuyatest.New(tuyatest.Options{Version: wire.V34, Key: testKey, Points: lampPoints()})
		const wrong = "fedcba9876543210"
		_, err := probe(t.Context(), fake.Dial, "192.0.2.11", testDevice, wrong)
		if !errors.Is(err, home.ErrWrongKey) || strings.Contains(err.Error(), wrong) || strings.Contains(err.Error(), testDevice) {
			t.Errorf("a wrong key gives %v", err)
		}
		refused := errors.New("connection refused")
		dials := 0
		_, err = probe(t.Context(), func(context.Context, string, string) (net.Conn, error) { dials++; return nil, refused }, "192.0.2.11", testDevice, testKey)
		if !errors.Is(err, refused) || errors.Is(err, home.ErrWrongKey) || dials != 1 {
			t.Errorf("a refused connection gives %v after %d dials", err, dials)
		}
	})
	other := Report{Version: wire.V33, Points: []Point{{ID: 101, Value: "3"}}}
	if b := other.Block("fan"); !strings.HasPrefix(b, "#") || strings.Contains(b, "[things") {
		t.Errorf("an unknown device gives the block\n%s", b)
	}
}
