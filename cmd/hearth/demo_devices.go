package main

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"time"

	"github.com/saanuregh/hearth/internal/config"
	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/miio"
	"github.com/saanuregh/hearth/internal/miio/miiotest"
	"github.com/saanuregh/hearth/internal/tuya"
	"github.com/saanuregh/hearth/internal/tuya/tuyatest"
	"github.com/saanuregh/hearth/internal/tuya/wire"
)

// The ports of the real devices, which the drivers always dial.
const (
	tuyaPort = "6668"
	miioPort = "54321"
)

// lampsAtEvening is how each lamp stands in the mood Evening, in the data points of a Tuya lamp: switch, mode, white
// level, warmth, and the colour as hue, saturation and level.
var lampsAtEvening = map[string]wire.Points{
	"light-main": {
		20: wire.Of(true), 21: wire.Of("white"), 22: wire.Of(450), 23: wire.Of(120), 24: wire.Of("000003e803e8"),
	},
	"light-mood-bar":  {20: wire.Of(true), 21: wire.Of("colour"), 22: wire.Of(1000), 24: wire.Of("000f02680258")},
	"counter":         {20: wire.Of(true), 21: wire.Of("white"), 22: wire.Of(800), 23: wire.Of(600)},
	"bed-main":        {20: wire.Of(true), 21: wire.Of("white"), 22: wire.Of(300), 23: wire.Of(100)},
	"bed-reading":     {20: wire.Of(false), 21: wire.Of("white"), 22: wire.Of(500), 23: wire.Of(300)},
	"light-mood-neon": {20: wire.Of(true), 21: wire.Of("colour"), 22: wire.Of(1000), 24: wire.Of("011901a10190")},
}

var usualWatts = map[string]float64{"power-pc": 525, "power-accessories-1": 154, "power-accessories-2": 0}

const volts = 230

// metered are the data points of a plug's meter: milliamperes, tenths of a watt, tenths of a volt.
func metered(watts float64) wire.Points {
	return wire.Points{18: wire.Of(int(watts / volts * 1000)), 19: wire.Of(int(watts * 10)), 20: wire.Of(volts * 10)}
}

// devices are the lamps, plugs and the purifier of the demo.
type devices struct {
	lampsAndPlugs map[string]*tuyatest.Fake
	purifier      *miiotest.Device

	doors   []io.Closer
	servers []func(context.Context) error
}

// openDevices makes a device for each address in the config, and gives its thing the key.
func openDevices(ctx context.Context, c *config.Config) (_ *devices, err error) {
	d := &devices{lampsAndPlugs: map[string]*tuyatest.Fake{}}
	defer func() {
		if err != nil {
			d.close()
		}
	}()
	for i := range c.Things {
		t := &c.Things[i]
		var own struct {
			Address, Device, Version string
			Has                      []string
		}
		switch t.Kind.Name {
		case tuya.Light.Name, tuya.Plug.Name:
			if err := t.Decode(&own); err != nil {
				return nil, fmt.Errorf("things.%s: %w", t.ID, err)
			}
			l, err := new(net.ListenConfig).Listen(ctx, "tcp", net.JoinHostPort(own.Address, tuyaPort))
			if err != nil {
				return nil, err
			}
			d.doors = append(d.doors, l)
			t.Key = fmt.Sprintf("demo-key-%07d", i) // a key has 16 characters
			points := lampsAtEvening[t.ID]
			if t.Caps.Class == home.Plug {
				points = metered(usualWatts[t.ID])
				points[1] = wire.Of(true)
			}
			device := tuyatest.New(tuyatest.Options{Version: own.Version, Key: t.Key, Points: points})
			d.lampsAndPlugs[t.ID] = device
			d.servers = append(d.servers, func(ctx context.Context) error { return device.Serve(ctx, l) })
		case miio.Purifier.Name:
			if err := t.Decode(&own); err != nil {
				return nil, fmt.Errorf("things.%s: %w", t.ID, err)
			}
			conn, err := new(net.ListenConfig).ListenPacket(ctx, "udp", net.JoinHostPort(own.Address, miioPort))
			if err != nil {
				return nil, err
			}
			d.doors = append(d.doors, conn)
			t.Key = miiotest.Token
			d.purifier = miiotest.New(miiotest.Options{Token: t.Key})
			d.purifier.Set(miiotest.Temperature, 26.5)
			d.purifier.Set(miiotest.Humidity, 62)
			d.purifier.Set(miiotest.PM25, 5)
			d.purifier.Set(miiotest.FilterLife, 82)
			d.servers = append(d.servers, func(ctx context.Context) error { return d.purifier.Serve(ctx, conn) })
		default:
			if t.Kind.Secret {
				t.Key = "demo-" + t.ID + "-key" // the invented services take any
			}
		}
	}
	return d, nil
}

func (d *devices) dustyAir() {
	d.purifier.Set(miiotest.PM25, 82)
	d.purifier.Set(miiotest.Mode, 3)
	d.purifier.Set(miiotest.FanLevel, 3)
	d.purifier.Set(miiotest.MotorSpeed, 2300)
}

// serve lets the devices answer until ctx ends. A door only fails when it is closed, so their errors say nothing new.
func (d *devices) serve(ctx context.Context) {
	for _, run := range d.servers {
		go run(ctx)
	}
	go d.useElectricity(ctx)
}

// useElectricity lets what the plugs feed take a little more or less, and nothing at all while a plug is off.
func (d *devices) useElectricity(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	watts := map[string]float64{}
	for second := 0; ; second++ {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		for id, usual := range usualWatts {
			if second%5 == 0 {
				watts[id] = usual * (0.98 + 0.04*rand.Float64())
			}
			plug := d.lampsAndPlugs[id]
			now, next := plug.Get(), metered(0)
			if on, _ := wire.As[bool](now, 1); on {
				next = metered(watts[id])
			}
			if now[19] != next[19] {
				plug.Set(next)
			}
		}
	}
}

func (d *devices) close() {
	for _, door := range d.doors {
		door.Close()
	}
}
