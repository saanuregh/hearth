package spotify

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/login"
)

const (
	playingPoll = 5 * time.Second
	idlePoll    = 30 * time.Second
	commandPoll = 500 * time.Millisecond
	commandWait = 4 * time.Second // the hub gives a command 5 seconds
	slack       = 2 * time.Second // between a position asked for and the one told a moment later
	volumeSlack = 2               // percent, because some devices have few steps
)

var errNoDevice = errors.New("start Spotify on a device")

// Run publishes what plays, at each poll and after each command.
func (d *driver) Run(ctx context.Context, s home.Session) error {
	c := &connection{driver: d}
	next := time.NewTimer(0)
	defer next.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-next.C:
			if err := c.read(ctx); err != nil {
				return err
			}
			s.Publish(c.state())
		case command := <-s.Commands:
			err := c.do(ctx, command.Change)
			if err == nil {
				s.Publish(c.state())
			}
			command.Done(err)
			if ctx.Err() != nil || errors.Is(err, home.ErrSignIn) {
				return err
			}
			if err != nil {
				next.Reset(0) // shows whether only the command failed, or the service is gone
				continue
			}
		}
		if c.now.IsPlaying {
			next.Reset(playingPoll)
		} else {
			next.Reset(idlePoll)
		}
	}
}

// do makes a change and returns when the service shows it.
func (c *connection) do(ctx context.Context, change home.Change) error {
	// What played before must be known, or a track that ended by itself would look like a skip.
	if time.Since(c.at) > playingPoll {
		if err := c.read(ctx); err != nil {
			return err
		}
	}
	var request login.Call
	var shows func(playback) bool
	put := func(path string, query url.Values) login.Call {
		return login.Call{Method: http.MethodPut, Address: api + path, Query: query}
	}
	switch {
	case change.Play != nil && *change.Play:
		return c.play(ctx)
	case change.Play != nil:
		request = put("/pause", nil)
		shows = func(p playback) bool { return !p.IsPlaying }
	case change.Skip != nil:
		request = login.Call{Method: http.MethodPost, Address: api + "/" + string(*change.Skip)}
		track, position, asked := c.now.uri(), c.now.position(), time.Now()
		if c.now.IsPlaying {
			position += time.Since(c.at)
		}
		shows = func(p playback) bool {
			return p.uri() != track || p.position() < position && p.position() <= time.Since(asked)+slack
		}
	case change.Seek != nil:
		to := time.Duration(*change.Seek) * time.Second
		request = put("/seek", url.Values{"position_ms": {strconv.FormatInt(to.Milliseconds(), 10)}})
		track, asked := c.now.uri(), time.Now()
		shows = func(p playback) bool { // past the end, the next track starts
			return p.uri() != track || p.position() >= to-slack && p.position() <= to+time.Since(asked)+slack
		}
	case change.Volume != nil:
		want := *change.Volume
		request = put("/volume", url.Values{"volume_percent": {strconv.Itoa(want)}})
		shows = func(p playback) bool {
			return p.Device != nil && p.Device.VolumePercent != nil && max(*p.Device.VolumePercent-want, want-*p.Device.VolumePercent) <= volumeSlack
		}
	case change.Device != nil:
		want := *change.Device
		request = put("", nil)
		request.JSON = map[string]any{"device_ids": []string{want}}
		shows = func(p playback) bool { return p.active() == want }
	default:
		return errors.New("a player takes no such change")
	}
	return c.send(ctx, request, shows)
}

// play goes on with the music. When no device is active, it chooses one.
func (c *connection) play(ctx context.Context) error {
	request := login.Call{Method: http.MethodPut, Address: api + "/play"}
	shows := func(p playback) bool { return p.IsPlaying }
	if c.now.active() != "" {
		if err := c.send(ctx, request, shows); !errors.Is(err, errNoDevice) {
			return err
		}
	}
	if err := c.readDevices(ctx); err != nil {
		return err
	}
	usable := slices.DeleteFunc(slices.Clone(c.devices), func(d device) bool { return d.id() == "" || d.IsRestricted })
	i := slices.IndexFunc(usable, func(d device) bool { return d.id() == c.driver.last })
	if i < 0 && len(usable) != 1 {
		return errNoDevice
	}
	request.Query = url.Values{"device_id": {usable[max(i, 0)].id()}}
	return c.send(ctx, request, shows)
}

func (c *connection) send(ctx context.Context, request login.Call, shows func(playback) bool) error {
	started := time.Now()
	err := c.call(ctx, request, nil)
	refused, _ := errors.AsType[*login.Refused](err)
	switch {
	case err == nil:
	case refused != nil && refused.Status == http.StatusNotFound:
		return fmt.Errorf("%w: %w", errNoDevice, err)
	case refused != nil && refused.Status == http.StatusForbidden:
		// The service refuses what is already so, such as a pause while paused.
		if c.read(ctx) == nil && shows(c.now) {
			return nil
		}
		return err
	default:
		return err
	}
	for time.Since(started) < commandWait {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(commandPoll):
		}
		if err := c.read(ctx); err != nil {
			return err
		}
		if shows(c.now) {
			return nil
		}
	}
	return errors.New("Spotify took the command, but does not show it")
}
