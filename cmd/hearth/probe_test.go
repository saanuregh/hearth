package main

import (
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"

	"github.com/saanuregh/hearth/internal/config"
)

func TestProbe(t *testing.T) {
	t.Parallel()
	c, d, err := demoHome(t.Context(), evening)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.close)
	d.serve(t.Context())

	keys := "[keys]\nwrong = \"0123456789abcdef\"\n"
	for _, thing := range c.Things {
		if thing.Key != "" {
			keys += thing.ID + " = \"" + thing.Key + "\"\n"
		}
	}
	secrets := write(t, "secrets.toml", keys)
	nowhere := filepath.Join(t.TempDir(), "hearth.sock")
	address := func(id string) string {
		var own struct {
			Address, Device, Version string
			Has                      []string
		}
		if err := c.Thing(id).Decode(&own); err != nil {
			t.Fatal(err)
		}
		return own.Address
	}
	ask := func(others ...string) (string, error) {
		var out strings.Builder
		err := probe(t.Context(), append(others, "--secrets", secrets, "--socket", nowhere), &out)
		return out.String(), err
	}

	for _, id := range []string{"light-main", "light-mood-bar", "power-pc", "purifier"} {
		t.Run(id, func(t *testing.T) {
			t.Parallel() // finding the version takes a while
			others := []string{id, address(id)}
			if id != "purifier" {
				others = append(others, "tuya-device-id")
			}
			text, err := ask(others...)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(text, c.Thing(id).Key) {
				t.Error("the output holds the key")
			}
			_, block, found := strings.Cut(text, "For the config:\n\n")
			if !found {
				t.Fatalf("there is no block: %s", text)
			}
			// What it prints must be what the config takes.
			again, err := config.Parse([]byte(emptyHome+block), kinds)
			if err != nil {
				t.Fatalf("the block is wrong: %v\n%s", err, block)
			}
			if got, want := again.Things[0], c.Thing(id); got.ID != id || got.Kind.Name != want.Kind.Name || got.Caps.Class != want.Caps.Class || got.Caps.Color != want.Caps.Color {
				t.Errorf("the block makes %+v", got)
			}
		})
	}
	if text, err := ask("nothing", address("purifier")); err == nil || !strings.Contains(err.Error(), "[keys] has no nothing") {
		t.Errorf("a thing without a key gives %q, %v", text, err)
	}
	t.Run("wrong key", func(t *testing.T) {
		t.Parallel()
		_, err := ask("wrong", address("power-accessories-1"), "tuya-device-id")
		if err == nil || !strings.Contains(err.Error(), "the key is wrong") || strings.Contains(err.Error(), "0123456789abcdef") {
			t.Errorf("a wrong key gives %v", err)
		}
	})
	if err := probe(t.Context(), []string{"light-main"}, &strings.Builder{}); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Errorf("too few arguments give %v", err)
	}
}

func TestNoProbeBesideARunningHearth(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "hearth.sock")
	home := write(t, "home.toml", emptyHome)
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := free.Addr().String()
	free.Close()
	args := []string{"lamp", "192.0.2.11", "--secrets", write(t, "secrets.toml", "[keys]\n"), "--socket", socket, "--listen", address}
	for _, serving := range [][]string{{"--socket", socket}, {"--listen", address}} {
		_, stop := startServing(t, append([]string{"--config", home, "--state", t.TempDir()}, serving...)...)
		if err := probe(t.Context(), args, io.Discard); err == nil || !strings.Contains(err.Error(), "answers on "+serving[1]) {
			t.Errorf("beside a Hearth on %s a probe gives %v", serving, err)
		}
		if err := stop(); err != nil {
			t.Error(err)
		}
	}
	// With nothing running it goes on to the key, which is not there.
	if err := probe(t.Context(), args, io.Discard); err == nil || !strings.Contains(err.Error(), "[keys] has no lamp") {
		t.Errorf("beside nothing a probe gives %v", err)
	}
}

func TestKeyFileIsNeverQuoted(t *testing.T) {
	for _, text := range []string{"[keys]\nlamp = \"hush", "[keys]\nlamp = 12345678", "keys = \"hush\""} {
		if _, err := keyOf(write(t, "secrets.toml", text), "lamp"); err == nil || strings.Contains(err.Error(), "hush") || strings.Contains(err.Error(), "1234") {
			t.Errorf("%q gives %v", text, err)
		}
	}
	if _, err := keyOf("nothing.toml", "lamp"); err == nil || !strings.Contains(err.Error(), "nothing.toml") {
		t.Errorf("a missing file gives %v", err)
	}
}
