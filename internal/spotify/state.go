package spotify

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/login"
)

const (
	api         = "https://api.spotify.com/v1/me/player"
	artAtLeast  = 300 // pixels
	devicesPoll = 30 * time.Second
)

type device struct {
	ID             *string // none for some devices that take no commands
	Name           string
	IsActive       bool `json:"is_active"`
	IsRestricted   bool `json:"is_restricted"`
	SupportsVolume bool `json:"supports_volume"`
	VolumePercent  *int `json:"volume_percent"`
}

func (d device) id() string {
	if d.ID == nil {
		return ""
	}
	return *d.ID
}

type picture struct {
	URL   string
	Width *int
}

// playback is what the service tells about the present. The zero value is its 204: nothing plays on any device.
type playback struct {
	Device     *device
	IsPlaying  bool `json:"is_playing"`
	ProgressMS int  `json:"progress_ms"`
	Item       *struct {
		URI, Name  string
		DurationMS int `json:"duration_ms"`
		Artists    []struct{ Name string }
		Album      struct {
			Name   string
			Images []picture
		}
		Images []picture              // of an episode
		Show   *struct{ Name string } // of an episode
	}
}

func (p playback) uri() string {
	if p.Item == nil {
		return ""
	}
	return p.Item.URI
}

func (p playback) active() string {
	if p.Device == nil {
		return ""
	}
	return p.Device.id()
}

func (p playback) position() time.Duration { return time.Duration(p.ProgressMS) * time.Millisecond }

// connection is one run of the driver.
type connection struct {
	driver    *driver
	now       playback
	at        time.Time // of now
	devices   []device
	devicesAt time.Time
}

func (c *connection) call(ctx context.Context, r login.Call, into any) error {
	_, err := r.Do(ctx, c.driver.options.HTTP, into)
	return err
}

// read asks what plays. The list of devices changes seldom and counts against the same quota, so it is read less often.
func (c *connection) read(ctx context.Context) error {
	var p playback
	if err := c.call(ctx, login.Call{Address: api, Query: url.Values{"additional_types": {"track,episode"}}}, &p); err != nil {
		return err
	}
	moved := p.active() != c.now.active()
	c.now, c.at = p, time.Now()
	if active := p.active(); active != "" {
		c.driver.last = active
	}
	if moved || time.Since(c.devicesAt) >= devicesPoll {
		return c.readDevices(ctx)
	}
	return nil
}

func (c *connection) readDevices(ctx context.Context) error {
	var in struct{ Devices []device }
	if err := c.call(ctx, login.Call{Address: api + "/devices"}, &in); err != nil {
		return err
	}
	c.devices, c.devicesAt = in.Devices, time.Now()
	return nil
}

func (c *connection) state() home.State {
	p := c.now
	m := &home.Media{At: c.at, Devices: c.places()}
	if p.Device != nil {
		m.Fixed = p.Device.IsRestricted
		if p.Device.SupportsVolume {
			m.Volume = p.Device.VolumePercent
		}
	}
	// Between tracks and during an advertisement there is a device but no item.
	if p.Item != nil && p.Item.Name != "" {
		m.Title, m.Playing = p.Item.Name, p.IsPlaying
		m.Position, m.Length = p.ProgressMS/1000, p.Item.DurationMS/1000
		var artists []string
		for _, a := range p.Item.Artists {
			artists = append(artists, a.Name)
		}
		m.Artist = strings.Join(artists, ", ")
		m.Album, m.Art = p.Item.Album.Name, art(p.Item.Album.Images)
		if p.Item.Show != nil {
			m.Album, m.Art = p.Item.Show.Name, art(p.Item.Images)
		}
	}
	return home.State{Media: m}
}

// places are the devices one can choose. A restricted one refuses every command, so it is there only while it plays.
func (c *connection) places() []home.MediaDevice {
	active := c.now.active()
	var all []home.MediaDevice
	add := func(d device) {
		id := d.id()
		if id == "" || d.IsRestricted && id != active || slices.ContainsFunc(all, func(m home.MediaDevice) bool { return m.ID == id }) {
			return
		}
		all = append(all, home.MediaDevice{ID: id, Name: d.Name, Active: id == active})
	}
	for _, d := range c.devices {
		add(d)
	}
	if c.now.Device != nil {
		add(*c.now.Device)
	}
	// The service promises no order, and a list on a screen must not jump.
	slices.SortFunc(all, func(a, b home.MediaDevice) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.ID, b.ID))
	})
	return all
}

// art picks the smallest picture that is large enough, else the largest.
func art(all []picture) string {
	width := func(p picture) int {
		if p.Width == nil {
			return 0
		}
		return *p.Width
	}
	best := picture{}
	for i, p := range all {
		w, b := width(p), width(best)
		if i == 0 || w >= artAtLeast && (b < artAtLeast || w < b) || w < artAtLeast && w > b {
			best = p
		}
	}
	return best.URL
}
