package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/saanuregh/hearth/internal/view"
)

const (
	beatEvery  = 10 * time.Second
	readWithin = 15 * time.Second // what a client has to take one event
	quietFor   = 3 * time.Minute  // the hub publishes every minute, so a longer silence means that it hangs
)

// frame is a view that every client of a screen shares until something in it changes.
type frame struct {
	view view.View
	same []byte        // the view without its number and time, to compare
	old  chan struct{} // closed when there is a newer frame
}

// fresh is the view for one client. Clients count on from Now, and the frame may be hours old.
func (f *frame) fresh() view.View {
	v := f.view
	v.Now = time.Now()
	return v
}

// anyScreen is no screen's id, so that a client offers all of them.
const anyScreen = "-"

// screenOf is the screen that a client shows. An unknown one is anyScreen and has no frames: it must not become the first
// screen, which has another "Off". Its name may come from anyone, so nothing repeats or remembers it.
func (s *Server) screenOf(r *http.Request) (id string, newest *atomic.Pointer[frame]) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	id = query.Get("screen")
	if newest = s.screens[id]; newest == nil || err != nil {
		return anyScreen, nil
	}
	return id, newest
}

func noScreen(w http.ResponseWriter) { refuse(w, http.StatusNotFound, "there is no such screen") }

// follow builds the views for each change of the hub.
func (s *Server) follow(ctx context.Context) {
	changed, stop := s.Hub.Watch()
	defer stop()
	for {
		if err := s.update(); err != nil {
			s.Log.Error("the view cannot be sent", "error", err)
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return
		}
	}
}

// update makes the newest frame of each screen show the newest snapshot.
func (s *Server) update() error {
	s.building.Lock()
	defer s.building.Unlock()
	now, snapshot := time.Now(), s.Hub.Snapshot()
	if s.heard.Load() == nil || snapshot.Rev != s.rev {
		s.rev = snapshot.Rev
		s.heard.Store(&now)
	}
	for i := range snapshot.Things {
		if m := snapshot.Things[i].State.Media; m != nil {
			s.art.issue(m.Art)
		}
	}
	for i := range snapshot.Screens {
		screen := &snapshot.Screens[i]
		if err := s.show(s.screens[screen.ID], view.Build(snapshot, screen, now)); err != nil {
			return err
		}
	}
	return nil
}

// show makes a view the newest one, unless nothing in it is new.
func (s *Server) show(newest *atomic.Pointer[frame], v view.View) error {
	v.Build = s.web.build
	bare := v
	bare.Rev, bare.Now = 0, time.Time{}
	same, err := json.Marshal(bare)
	if err != nil {
		return fmt.Errorf("the view as JSON: %w", err)
	}
	last := newest.Load()
	if last != nil && bytes.Equal(same, last.same) {
		return nil
	}
	newest.Store(&frame{view: v, same: same, old: make(chan struct{})})
	if last != nil {
		close(last.old)
	}
	return nil
}

// choose is the frame of a client that asked for a screen there is not. It never gets older: another choice of screens
// comes with another start of Hearth.
func (s *Server) choose() *frame {
	v := view.Choose(s.Hub.Snapshot(), time.Now())
	v.Build = s.web.build
	return &frame{view: v}
}

// live sends the newest view whenever there is one the client does not have. While a client takes its time, views come and
// go, and it never sees them.
func (s *Server) live(w http.ResponseWriter, r *http.Request) {
	stream := http.NewResponseController(w)
	if err := stream.SetReadDeadline(time.Time{}); err != nil {
		s.Log.Error("the event stream cannot stay open", "error", err)
		refuse(w, http.StatusInternalServerError, "the event stream cannot stay open")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	send := func(event string, body any) error {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		if err := stream.SetWriteDeadline(time.Now().Add(readWithin)); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data); err != nil {
			return err
		}
		return stream.Flush()
	}
	beat := time.NewTicker(beatEvery)
	defer beat.Stop()
	next := s.choose
	if _, newest := s.screenOf(r); newest != nil {
		next = newest.Load
	}
	for {
		f := next()
		if send("view", f.fresh()) != nil {
			return // the client is gone, or too slow; it opens a new stream when it wants one
		}
		for newer := false; !newer; {
			select {
			case <-f.old:
				newer = true
			case <-beat.C:
				if send("beat", struct{}{}) != nil { // a browser drops an event without data
					return
				}
			case <-r.Context().Done():
				return
			case <-s.stopping:
				return
			}
		}
	}
}

// health answers for the hub, not only for the web server.
func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if quiet := time.Since(*s.heard.Load()); quiet > quietFor {
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprintf(w, "nothing from the hub for %s\n", quiet.Truncate(time.Second))
		return
	}
	fmt.Fprintln(w, "ok")
}
