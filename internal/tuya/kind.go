// Package tuya speaks to Tuya lights and plugs over the local network, versions 3.3 to 3.5.
package tuya

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/tuya/wire"
)

// Light is a lamp or strip. Plug is a switched socket.
var (
	Light = home.Kind{Name: "tuya-light", Title: "Lamp", Secret: true, New: newLight}
	Plug  = home.Kind{Name: "tuya-plug", Title: "Plug", Secret: true, New: newPlug}
)

type settings struct {
	Address string   // on the local network
	Device  string   // Tuya's id
	Version string   // of the protocol
	Has     []string // what this one can do beyond switching
}

func read(o home.Options, can ...string) (settings, error) {
	var s settings
	wrong := []error{o.Decode(&s)}
	if _, err := netip.ParseAddr(s.Address); err != nil {
		wrong = append(wrong, fmt.Errorf("address %q is not an IP address", s.Address))
	}
	if s.Device == "" {
		wrong = append(wrong, errors.New("device is missing; `hearth probe` prints the block to paste"))
	}
	if !slices.Contains([]string{wire.V33, wire.V34, wire.V35}, s.Version) {
		wrong = append(wrong, fmt.Errorf(`version must be "3.3", "3.4" or "3.5", not %q; %s`, s.Version, "`hearth probe` finds it"))
	}
	for _, h := range s.Has {
		if !slices.Contains(can, h) {
			wrong = append(wrong, fmt.Errorf("has must be some of %q, not %q", can, h))
		}
	}
	return s, errors.Join(wrong...)
}

func newLight(o home.Options) (home.Driver, error) {
	s, err := read(o, "dim", "white", "color")
	if err != nil {
		return nil, err
	}
	caps := home.Caps{
		Class: home.Light, Switch: true,
		Dim: slices.Contains(s.Has, "dim"), White: slices.Contains(s.Has, "white"), Color: slices.Contains(s.Has, "color"),
	}
	return newDriver(s, o.Key, &lamp{caps: caps}), nil
}

func newPlug(o home.Options) (home.Driver, error) {
	s, err := read(o, "meter")
	if err != nil {
		return nil, err
	}
	return newDriver(s, o.Key, socket{meter: slices.Contains(s.Has, "meter")}), nil
}
