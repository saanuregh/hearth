package fake

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"net/http"
	"slices"
	"strconv"
	"time"
)

// Track is one song, or one episode when it has a Show.
type Track struct {
	Title, Artist, Album string
	Show                 string
	Length               time.Duration
}

// Device is a place where Spotify can play.
type Device struct {
	ID, Name   string
	Active     bool
	Restricted bool // it takes no commands
	NoVolume   bool // it does not let others change its volume
	Volume     int
}

type player struct {
	music
	lag    time.Duration
	before music // still told until the lag is over
	since  time.Time
}

type music struct {
	queue    []Track
	place    int
	playing  bool
	position time.Duration // at the time below
	at       time.Time
	devices  []Device
}

func defaultPlayer(now time.Time) player {
	return player{music: music{
		queue: []Track{
			{Title: "Night Drive", Artist: "Sample Artist", Album: "Sample Album", Length: 4*time.Minute + 2*time.Second},
			{Title: "Slow Morning", Artist: "Sample Artist", Album: "Sample Album", Length: 3*time.Minute + 15*time.Second},
			{Title: "Harbour Lights", Artist: "Another Artist", Album: "Second Album", Length: 5*time.Minute + 8*time.Second},
		},
		playing: true, position: 72 * time.Second, at: now,
		devices: []Device{{ID: "device-speaker", Name: "Speaker", Active: true, Volume: 40}, {ID: "device-pc", Name: "PC", Volume: 65}},
	}}
}

// SetMusic replaces the queue. The first track is the current one, from a position in it.
func (s *Services) SetMusic(playing bool, position time.Duration, queue ...Track) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := &s.player.music
	p.queue, p.place, p.playing, p.position, p.at = queue, 0, playing, position, s.now()
}

// SetDevices replaces the devices. When none is active, nothing plays, and Spotify answers 204.
func (s *Services) SetDevices(all ...Device) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.player.devices = all
}

// SetLag makes a command show in the state only after a while, as it does at Spotify. It needs a clock that runs.
func (s *Services) SetLag(lag time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.player.lag = lag
}

func (m music) active() int {
	return slices.IndexFunc(m.devices, func(d Device) bool { return d.Active })
}

// playedOn moves on to the next tracks as time passes.
func (m *music) playedOn(now time.Time) {
	if m.playing && m.active() >= 0 {
		m.position += now.Sub(m.at)
		for len(m.queue) > 0 && m.queue[m.place].Length > 0 && m.position >= m.queue[m.place].Length {
			m.position -= m.queue[m.place].Length
			m.place = (m.place + 1) % len(m.queue)
		}
	}
	m.at = now
}

func (s *Services) answerSpotify(r request) *http.Response {
	now := s.now()
	s.player.playedOn(now)
	shown := s.player.music
	if now.Sub(s.player.since) < s.player.lag {
		s.player.before.playedOn(now)
		shown = s.player.before
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /v1/me/player/devices":
		all := []object{}
		for _, d := range shown.devices {
			all = append(all, d.json())
		}
		return reply(http.StatusOK, object{"devices": all})
	case "GET /v1/me/player":
		if shown.active() < 0 {
			return reply(http.StatusNoContent, nil)
		}
		return reply(http.StatusOK, shown.json())
	}
	before := s.player.music
	before.devices = slices.Clone(before.devices)
	out := s.player.command(r)
	if out.StatusCode == http.StatusNoContent {
		s.player.before, s.player.since = before, now
	}
	return out
}

func (p *player) command(r request) *http.Response {
	refuse := func(status int, reason, text string) *http.Response {
		return apiError(Spotify, status, reason, "Player command failed: "+text)
	}
	done := reply(http.StatusNoContent, nil)
	target := p.active()
	if id := r.query.Get("device_id"); id != "" {
		target = slices.IndexFunc(p.devices, func(d Device) bool { return d.ID == id })
	}
	if r.Method+" "+r.URL.Path == "PUT /v1/me/player" {
		var in struct {
			Devices []string `json:"device_ids"`
			Play    bool
		}
		if json.Unmarshal(r.body, &in) != nil || len(in.Devices) != 1 {
			return apiError(Spotify, http.StatusBadRequest, "", "Exactly one device must be named")
		}
		if target = slices.IndexFunc(p.devices, func(d Device) bool { return d.ID == in.Devices[0] }); target < 0 {
			return apiError(Spotify, http.StatusNotFound, "", "Device not found")
		}
		if p.devices[target].Restricted {
			return refuse(http.StatusForbidden, "UNKNOWN", "Restricted device")
		}
		p.playing = p.playing || in.Play
		p.use(target)
		return done
	}
	if target < 0 {
		return refuse(http.StatusNotFound, "NO_ACTIVE_DEVICE", "No active device found")
	}
	if p.devices[target].Restricted {
		return refuse(http.StatusForbidden, "UNKNOWN", "Restricted device")
	}
	number := func(name string, most int) (int, bool) {
		n, err := strconv.Atoi(r.query.Get(name))
		return n, err == nil && n >= 0 && n <= most
	}
	switch r.Method + " " + r.URL.Path {
	case "PUT /v1/me/player/play":
		if p.playing && p.active() == target || len(p.queue) == 0 {
			return refuse(http.StatusForbidden, "UNKNOWN", "Restriction violated")
		}
		p.playing = true
		p.use(target)
	case "PUT /v1/me/player/pause":
		if !p.playing {
			return refuse(http.StatusForbidden, "UNKNOWN", "Restriction violated")
		}
		p.playing = false
	case "POST /v1/me/player/next":
		p.step(1)
	case "POST /v1/me/player/previous":
		p.step(-1)
	case "PUT /v1/me/player/seek":
		ms, ok := number("position_ms", 1<<31-1)
		if !ok {
			return apiError(Spotify, http.StatusBadRequest, "", "Invalid position_ms")
		}
		if p.position = time.Duration(ms) * time.Millisecond; len(p.queue) > 0 && p.position >= p.queue[p.place].Length {
			p.step(1)
		}
	case "PUT /v1/me/player/volume":
		percent, ok := number("volume_percent", 100)
		if !ok {
			return apiError(Spotify, http.StatusBadRequest, "", "Invalid volume_percent")
		}
		if p.devices[target].NoVolume {
			return refuse(http.StatusForbidden, "VOLUME_CONTROL_DISALLOW", "Cannot control device volume")
		}
		p.devices = slices.Clone(p.devices)
		p.devices[target].Volume = percent
	default:
		return apiError(Spotify, http.StatusNotFound, "", "Service not found")
	}
	return done
}

func (m *music) use(device int) {
	m.devices = slices.Clone(m.devices)
	for i := range m.devices {
		m.devices[i].Active = i == device
	}
}

// step changes the track. Before the first one, the first starts again.
func (m *music) step(by int) {
	m.position, m.playing = 0, true
	if len(m.queue) > 0 {
		m.place = max(m.place+by, 0) % len(m.queue)
	}
}

func (d Device) json() object {
	out := object{
		"id": d.ID, "name": d.Name, "type": "speaker", "is_active": d.Active, "is_private_session": false,
		"is_restricted": d.Restricted, "supports_volume": !d.NoVolume, "volume_percent": d.Volume,
	}
	if d.ID == "" {
		out["id"] = nil
	}
	return out
}

func (m music) json() object {
	out := object{
		"device": m.devices[m.active()].json(), "is_playing": m.playing, "progress_ms": m.position.Milliseconds(),
		"timestamp": m.at.UnixMilli(), "currently_playing_type": "unknown", "item": nil,
		"repeat_state": "off", "shuffle_state": false, "context": nil, "actions": object{"disallows": object{}},
	}
	if len(m.queue) == 0 {
		return out
	}
	t := m.queue[m.place]
	h := fnv.New32a()
	fmt.Fprint(h, t.Title, t.Artist, t.Album, t.Show)
	id := fmt.Sprintf("%08x", h.Sum32())
	item := object{"id": id, "name": t.Title, "duration_ms": t.Length.Milliseconds()}
	if t.Show != "" {
		item["type"], item["uri"] = "episode", "spotify:episode:"+id
		item["images"] = artJSON(t.Show)
		item["show"] = object{"name": t.Show, "images": artJSON(t.Show)}
		out["currently_playing_type"] = "episode"
	} else {
		item["type"], item["uri"] = "track", "spotify:track:"+id
		item["artists"] = []object{{"name": t.Artist}}
		item["album"] = object{"name": t.Album, "images": artJSON(t.Album)}
		out["currently_playing_type"] = "track"
	}
	out["item"] = item
	return out
}
