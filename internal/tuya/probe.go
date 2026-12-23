package tuya

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/tuya/wire"
)

// Report is what a device told about itself.
type Report struct {
	Version string
	Points  []Point // by id
	address string
	device  string
}

// Point is a data point and its value as JSON.
type Point struct {
	ID    int
	Value string
}

// A device takes one connection at a time and needs a moment to notice that the last one ended.
const betweenConnections = time.Second

// A device that refuses the normal query answers only for the points in the list, and some take no list longer than 255
// characters. These are where data points usually are, as tinytuya found.
var usualPoints = [][2]int{{1, 11}, {11, 21}, {21, 31}, {31, 47}, {47, 61}, {61, 71}, {100, 111}, {111, 121}, {121, 131}, {131, 141}}

// Probe finds the version a device speaks and reads its data points. It changes nothing. A key that fits no version gives
// home.ErrWrongKey.
func Probe(ctx context.Context, address, device, key string) (Report, error) {
	return probe(ctx, (&net.Dialer{}).DialContext, address, device, key)
}

func probe(ctx context.Context, dial dialer, address, device, key string) (Report, error) {
	var failed []error
	for i, version := range []string{wire.V35, wire.V34, wire.V33} {
		if i > 0 {
			select {
			case <-time.After(betweenConnections):
			case <-ctx.Done():
				return Report{}, ctx.Err()
			}
		}
		points, err := readAll(ctx, dial, settings{Address: address, Device: device, Version: version}, key)
		if err == nil {
			r := Report{Version: version, address: address, device: device}
			for _, id := range slices.Sorted(maps.Keys(points)) {
				r.Points = append(r.Points, Point{id, string(points[id])})
			}
			return r, nil
		}
		if _, away := errors.AsType[*unreachable](err); away || ctx.Err() != nil {
			return Report{}, err
		}
		failed = append(failed, fmt.Errorf("%s: %w", version, err))
	}
	return Report{}, fmt.Errorf("no version works, so probably %w:\n%w", home.ErrWrongKey, errors.Join(failed...))
}

func readAll(ctx context.Context, dial dialer, s settings, key string) (wire.Points, error) {
	l, err := open(ctx, dial, s, key, []int{pointSwitch, pointOn})
	if err != nil {
		return nil, err
	}
	defer l.close()
	points, err := l.values()
	if err != nil || !l.listed {
		return points, err
	}
	for _, span := range usualPoints {
		l.points = []int{pointSwitch} // a list without any point the device has may fail
		for id := span[0]; id < span[1]; id++ {
			l.points = append(l.points, id)
		}
		some, err := l.values()
		if errors.Is(err, errUnanswered) || errors.Is(err, errRefused) {
			continue // it has none of these
		}
		if err != nil {
			return nil, err
		}
		maps.Copy(points, some)
	}
	return points, nil
}

// Block is the part of the config for this device, with the driver and abilities its data points suggest.
func (r Report) Block(id string) string {
	points := wire.Points{}
	for _, p := range r.Points {
		points[p.ID] = wire.Value(p.Value)
	}
	has := func(id int) bool { _, ok := points[id]; return ok }
	var driver string
	var abilities []string
	add := func(name string, suggested bool) {
		if suggested {
			abilities = append(abilities, strconv.Quote(name))
		}
	}
	// Point 20 switches a lamp, but on a plug it is the voltage.
	if _, lamp := wire.As[bool](points, pointOn); lamp {
		driver = Light.Name
		add("dim", has(pointLevel) || has(pointColor))
		add("white", has(pointWarmth))
		add("color", has(pointColor))
	} else if _, plug := wire.As[bool](points, pointSwitch); plug {
		driver = Plug.Name
		add("meter", has(pointPower))
	} else {
		return "# This is neither a lamp nor a plug that Hearth knows.\n"
	}
	name := strings.ReplaceAll(id, "-", " ")
	if name != "" {
		name = strings.ToUpper(name[:1]) + name[1:]
	}
	b := fmt.Sprintf("[things.%s]\ndriver = %q\nname = %q\naddress = %q\ndevice = %q\nversion = %q\n", id, driver, name, r.address, r.device, r.Version)
	if len(abilities) > 0 {
		b += "has = [" + strings.Join(abilities, ", ") + "]\n"
	}
	return b
}
