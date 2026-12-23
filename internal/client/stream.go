//go:build js

package client

import (
	"encoding/json"
	"log"
	"syscall/js"
	"time"

	"github.com/saanuregh/hearth/internal/ui"
	"github.com/saanuregh/hearth/internal/view"
)

const (
	silence  = 25 * time.Second // the hub beats every ten
	patience = 10 * time.Second // before the screens say that there is no connection
	stale    = time.Second      // before they take back what they showed when the app was left
	soonest  = time.Second      // between two tries, doubled up to latest
	latest   = 5 * time.Second
)

// stream is the hub's event stream. It exists only while the page is visible.
type stream struct {
	client  *Client
	source  js.Value // zero without one
	forget  func()   // releases what listens to source
	wait    time.Duration
	quiet   func() // stops the timer of the next try or of the silence
	giveUp  func() // stops the timer that ends in Lost
	heard   time.Time
	doubted func() // stops the timer that ends in Starting
}

// resume opens the stream for screens that show how the home was some time ago.
func (s *stream) resume() {
	s.open()
	if visible() && s.doubted == nil {
		s.doubted = after(stale, func() { s.client.app.SetLink(ui.Starting) })
	}
}

// open starts anew, whatever was there before.
func (s *stream) open() {
	s.drop()
	if !visible() {
		return // coming back opens it
	}
	s.doubt()
	source := window.Get("EventSource").New(s.client.address("/api/live"))
	first := true
	heard := map[string]js.Func{
		"view": js.FuncOf(func(_ js.Value, args []js.Value) any {
			v, data := new(view.View), []byte(args[0].Get("data").String())
			if err := json.Unmarshal(data, v); err != nil {
				log.Printf("a view cannot be read: %v", err)
				s.client.unreadable(data)
				s.retry()
				return nil
			}
			s.alive()
			s.wait = 0
			s.client.show(v, first)
			first = false
			return nil
		}),
		"beat":  js.FuncOf(func(js.Value, []js.Value) any { s.alive(); return nil }),
		"error": js.FuncOf(func(js.Value, []js.Value) any { s.retry(); return nil }),
	}
	for name, f := range heard {
		source.Call("addEventListener", name, f)
	}
	s.source = source
	s.forget = func() {
		for name, f := range heard {
			source.Call("removeEventListener", name, f)
			f.Release()
		}
	}
	s.quiet = after(silence, s.retry)
}

// doubt lets the screens say after a while that there is no connection, unless something is heard first.
func (s *stream) doubt() {
	if s.giveUp == nil {
		s.giveUp = after(patience, func() { s.client.app.SetLink(ui.Lost) })
	}
}

// lost says at once that there is no connection, and starts anew.
func (s *stream) lost() {
	stop(&s.doubted)
	s.client.app.SetLink(ui.Lost)
	s.open()
}

// alive is called for everything heard.
func (s *stream) alive() {
	s.heard = time.Now()
	stop(&s.giveUp)
	stop(&s.doubted)
	stop(&s.quiet)
	s.quiet = after(silence, s.retry)
}

// retry ends this stream and opens the next one a little later. The browser's own retry has no upper limit.
func (s *stream) retry() {
	s.drop()
	s.doubt()
	s.wait = min(latest, max(soonest, 2*s.wait))
	s.quiet = after(s.wait, s.open)
}

// close ends the stream while nobody looks.
func (s *stream) close() {
	s.drop()
	stop(&s.giveUp)
	stop(&s.doubted)
	s.wait = 0
}

func (s *stream) drop() {
	stop(&s.quiet)
	if s.forget != nil {
		s.source.Call("close")
		s.forget()
		s.forget = nil
	}
}

func stop(timer *func()) {
	if *timer != nil {
		(*timer)()
		*timer = nil
	}
}
