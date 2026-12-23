//go:build js

// Package client connects the screens to the hub from inside a browser. The browser calls everything here from its one
// event loop, so nothing needs a lock, and nothing may block.
package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg" // album art
	_ "image/png"
	"net/url"
	"strconv"
	"strings"
	"syscall/js"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
	"github.com/saanuregh/hearth/internal/ui"
	"github.com/saanuregh/hearth/internal/view"
)

const renewAgain = 10 * time.Minute

// Client is the ui.Host of a browser.
type Client struct {
	app    *ui.App
	stream stream
	back   back
	awake  awake

	screen   string // which one the address names; "" is the first
	accounts bool   // the address asks for the page of the accounts, and nobody showed it yet
	build    string // of this page
	served   string // the build that the server holds; "" before it said so
	resting  bool   // the first page stands there and nobody touches it
	run      string // of the newest view
	rev      uint64
	arrival  func() // what the address asked for, done once with the first view
}

// New makes a client. Drive and Start complete it.
func New() *Client {
	c := &Client{build: document.Get("documentElement").Get("dataset").Get("build").String()}
	c.stream.client = c
	return c
}

// Drive names the screens to show views on.
func (c *Client) Drive(app *ui.App) { c.app = app }

// Start opens the stream. The screens call it when they are ready.
func (c *Client) Start() {
	if c.arrival = c.readAddress(); c.arrival != nil {
		after(patience, func() { c.arrival = nil }) // a mood that comes much later surprises
	}
	c.back.start(c.app.Back)
	c.hearTouches()
	listen(document, "visibilitychange", func(js.Value) {
		if visible() {
			c.awake.ask()
			c.stream.resume()
			return
		}
		c.stream.close()
		c.arrival = nil
		if c.outdated() {
			reload()
		}
	})
	listen(window, "online", func(js.Value) { c.stream.resume() })
	listen(window, "pageshow", func(event js.Value) {
		if event.Get("persisted").Bool() { // the browser kept the page aside, as during a sign-in
			c.stream.resume()
		}
	})
	if visible() {
		c.stream.open()
	}
}

func reload() { window.Get("location").Call("reload") }

func visible() bool { return document.Get("visibilityState").String() == "visible" }

// readAddress takes what the address asks for out of it, so that a reload never repeats it.
func (c *Client) readAddress() func() {
	at, err := url.Parse(window.Get("location").Get("href").String())
	if err != nil || at.RawQuery == "" {
		return nil
	}
	query, err := url.ParseQuery(at.RawQuery)
	if c.screen = query.Get("screen"); err != nil {
		c.screen = "-" // which may have been in the broken part; the hub offers all of them
	}
	window.Get("history").Call("replaceState", window.Get("history").Get("state"), "", c.address("/"))
	switch {
	case query.Has("mood"):
		return func() { c.app.Mood(query.Get("mood")) }
	case query.Get("page") == string(view.OpensAccounts):
		c.accounts = true
		return func() { c.app.Accounts(takeProblem()) }
	}
	return nil
}

// address adds the screen to a path of the hub.
func (c *Client) address(path string, more ...string) string {
	query := url.Values{}
	if c.screen != "" {
		query.Set("screen", c.screen)
	}
	for _, m := range more {
		query.Set(m, "1")
	}
	if len(query) == 0 {
		return path
	}
	return path + "?" + query.Encode()
}

// takeProblem reads why a sign-in did not work, and forgets it. It comes in a cookie, because anyone can write an address.
func takeProblem() string {
	const name = "hearth-problem"
	for part := range strings.SplitSeq(document.Get("cookie").String(), "; ") {
		if value, ok := strings.CutPrefix(part, name+"="); ok {
			document.Set("cookie", name+"=; Path=/; Max-Age=0; SameSite=Strict")
			text, err := url.QueryUnescape(value)
			if err != nil {
				return ""
			}
			return text
		}
	}
	return ""
}

// unreadable handles a view that this page does not understand, which a server with a newer app may send.
func (c *Client) unreadable(data []byte) {
	var v struct{ Build string }
	if json.Unmarshal(data, &v) != nil || v.Build == c.build {
		return
	}
	c.served = v.Build
	c.renew()
}

// outdated reports whether the server holds another build than this page is.
func (c *Client) outdated() bool { return c.served != "" && c.served != c.build }

// renew loads the page anew for the build that the server holds. The browser may keep giving us the old page, so it tries
// again only after a while.
func (c *Client) renew() {
	const build, at = "build", "tried"
	last := window.Get("sessionStorage")
	now := time.Now().UnixMilli()
	if last.Call("getItem", build).Equal(js.ValueOf(c.served)) {
		before, err := strconv.ParseInt(last.Call("getItem", at).String(), 10, 64)
		if since := now - before; err == nil && since >= 0 && since < renewAgain.Milliseconds() {
			return
		}
	}
	last.Call("setItem", build, c.served)
	last.Call("setItem", at, strconv.FormatInt(now, 10))
	reload()
}

// show takes a view unless a newer one of the same run is on the screen.
func (c *Client) show(v *view.View, first bool) {
	if !first && v.Run == c.run && v.Rev <= c.rev {
		return
	}
	c.run, c.rev = v.Run, v.Rev
	c.served = v.Build
	c.awake.want(v.Kiosk)
	c.app.Show(v)
	c.update()
	if c.arrival != nil && !v.Choose {
		c.arrival()
		c.arrival, c.accounts = nil, false
	}
}

// Send posts a change. The answer holds the view after it, which is shown before done hears of it.
func (c *Client) Send(id string, change home.Change, confirmed bool, done func(error)) {
	body, err := json.Marshal(change)
	if err != nil {
		done(fmt.Errorf("writing the change: %w", err))
		return
	}
	path := c.address("/api/things/" + url.PathEscape(id))
	if confirmed {
		path = c.address("/api/things/"+url.PathEscape(id), "confirmed")
	}
	sent := time.Now()
	fetchJSON(path, body, answerWithin, func(v *view.View, err error) {
		if err == nil {
			c.show(v, false)
		} else if !reached(err) && visible() && c.stream.heard.Before(sent) {
			c.stream.lost() // it had its time already, and a stream on a dead connection would notice only much later
		}
		done(err)
	})
}

// Month asks for the events of a month.
func (c *Client) Month(month string, done func(*view.MonthDays, error)) {
	fetchJSON("/api/days/"+url.PathEscape(month), nil, monthWithin, done)
}

// History asks for the graphs of the last day.
func (c *Client) History(done func(*view.History, error)) {
	fetchJSON(c.address("/api/history"), nil, answerWithin, done)
}

// Chart asks for one fact over a span, around a day such as "2026-12-23"; "" is now.
func (c *Client) Chart(name string, span home.Span, from string, done func(*view.Chart, error)) {
	query := url.Values{"span": {string(span)}}
	if from != "" {
		query.Set("from", from)
	}
	fetchJSON("/api/chart/"+url.PathEscape(name)+"?"+query.Encode(), nil, answerWithin, done)
}

// Art asks for the picture of an album.
func (c *Client) Art(id string, done func(image.Image, error)) {
	fetch("/api/art/"+url.PathEscape(id), nil, answerWithin, func(data []byte, err error) {
		if err != nil {
			done(nil, err)
			return
		}
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			err = fmt.Errorf("the picture of the album cannot be read: %w", err)
		}
		done(img, err)
	})
}

// SignIn leaves for the sign-in of an account, which comes back to the page of the accounts.
func (c *Client) SignIn(account string) {
	window.Get("location").Call("assign", c.address("/login/"+url.PathEscape(account)))
}

// Choose shows another screen. The page starts anew, so that no late answer for this one can come in between.
func (c *Client) Choose(screen string) {
	query := url.Values{}
	if screen != "" {
		query.Set("screen", screen)
	}
	if c.accounts {
		query.Set("page", string(view.OpensAccounts))
	}
	window.Get("location").Call("assign", "/?"+query.Encode())
}

// Tint gives the system's bar above the app the colour of the sky below it.
func (c *Client) Tint(top look.RGB) {
	document.Call("querySelector", "meta[name=theme-color]").Call("setAttribute", "content", top.String())
}

// Opened keeps one entry in the browser's history for each layer that is open, so that the system's Back closes it.
func (c *Client) Opened(layers int) { c.back.want(layers) }

// Resting hears whether nobody uses the screen.
func (c *Client) Resting(is bool) {
	c.resting = is
	c.update()
}

// update takes a newer app where that disturbs nobody. A window that is never put away would keep the old one for good.
func (c *Client) update() {
	if c.resting && c.outdated() && c.stream.giveUp == nil {
		c.renew()
	}
}

// hearTouches tells the screens that somebody is there, at most once a second.
func (c *Client) hearTouches() {
	var told time.Time
	used := js.FuncOf(func(js.Value, []js.Value) any {
		c.awake.ask() // a finger counts for Safari when it is lifted
		if time.Since(told) > time.Second {
			told = time.Now()
			c.app.Touched()
		}
		return nil
	})
	for _, name := range []string{"pointerdown", "pointermove", "pointerup", "wheel", "keydown", "input"} {
		window.Call("addEventListener", name, used, map[string]any{"capture": true, "passive": true})
	}
}
