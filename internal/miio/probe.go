package miio

import (
	"context"
	"fmt"
	"net/netip"

	"github.com/BurntSushi/toml"
)

// Report is what a probe read.
type Report struct {
	Model, Firmware string
	Properties      []Property // in the order of the specification; one without a value is left out

	address string
}

// Property is one value of the device, as it sent it.
type Property struct {
	Name       string
	Siid, Piid int // its address in the MIoT specification
	Value      any // a bool or a float64
}

var named = []struct {
	name string
	property
}{
	{"power", power},
	{"fault", fault},
	{"mode", mode},
	{"fan level", fanLevel},
	{"humidity", humidity},
	{"PM2.5", pm25},
	{"temperature", temperature},
	{"filter life", filterLife},
	{"motor speed", motorSpeed},
	{"favourite level", favorite},
	{"filter door", filterDoor},
}

// Probe reads a device and changes nothing. When only its properties cannot be read, the report still names the model.
func Probe(ctx context.Context, address, token string) (Report, error) {
	return probe(ctx, dialUDP, address, token)
}

func probe(ctx context.Context, dial dialer, address, token string) (Report, error) {
	if _, err := netip.ParseAddr(address); err != nil {
		return Report{}, fmt.Errorf("address %q is not an IP address", address)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c, err := connect(ctx, dial, address, token)
	if err != nil {
		return Report{}, err
	}
	// The answer also holds the token and the Wi-Fi network, so nothing else is decoded.
	var info struct {
		Model    string `json:"model"`
		Firmware string `json:"fw_ver"`
	}
	if err := c.call(ctx, "miIO.info", []any{}, &info); err != nil {
		return Report{}, fmt.Errorf("read the model: %w", err)
	}
	r := Report{Model: info.Model, Firmware: info.Firmware, address: address}
	ask := make([]property, len(named))
	for i, n := range named {
		ask[i] = n.property
	}
	values, err := c.get(ctx, ask)
	if err != nil {
		return r, err
	}
	for _, n := range named {
		if v, known := values[n.property]; known {
			r.Properties = append(r.Properties, Property{Name: n.name, Siid: n.siid, Piid: n.piid, Value: v})
		}
	}
	return r, nil
}

// Block is the part of the config for this device, under the given id.
func (r Report) Block(id string) string {
	return fmt.Sprintf("[%s]\ndriver = %q\nname = %q\naddress = %q\n",
		toml.Key{"things", id}, Purifier.Name, Purifier.Title, r.address)
}
