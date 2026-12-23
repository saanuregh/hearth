// Package ui draws Hearth's screens with MyGo. It shows what a view says and sends back changes. It knows neither the
// browser nor the hub: everything outside comes through Host.
package ui

import (
	"image"
	"reflect"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
	"github.com/saanuregh/hearth/internal/view"
)

// Host is what the screens need from outside. It may call back on any goroutine.
type Host interface {
	// Send asks for a change. done hears whether the hub took it.
	Send(id string, change home.Change, confirmed bool, done func(error))
	// Month asks for the events of a month such as "2026-12".
	Month(month string, done func(*view.MonthDays, error))
	History(done func(*view.History, error))
	// Chart asks for one fact over a span, around a day such as "2026-12-23"; "" is now.
	Chart(name string, span home.Span, from string, done func(*view.Chart, error))
	// Art asks for the picture of an album.
	Art(id string, done func(image.Image, error))
	SignIn(account string)
	// Choose shows another screen, by its id.
	Choose(screen string)
	// Tint says which colour the top of the window has.
	Tint(look.RGB)
	// Opened says how many layers lie over the first screen: a page, and lamps raised over it. The system's Back closes one.
	Opened(layers int)
	// Resting says whether the first page stands there and nobody has touched it for a while.
	Resting(is bool)
}

// Link is how the connection to the hub stands.
type Link int

// The states of the connection.
const (
	Starting Link = iota // nothing heard yet
	Connected
	Lost
)

// place is where the user is: a page, and for the page of a lamp its row, or for a chart its fact.
type place struct {
	page, row string
	from      *place // where its title leads back to; nil is the first screen
}

func (p place) same(o place) bool { return p.page == o.page && p.row == o.row }

// shows reports whether something the view points to is this place.
func (p place) shows(o view.Opens) bool {
	return string(o) == p.page || p.page == "light" && o == view.OpensLight+view.Opens(p.row)
}

const homePage = "home"

// App is the screens and their state. Its exported methods may be called from any goroutine once Mounted was called back.
type App struct {
	host    Host
	mounted func()
	c       *ui.Context

	view  *ui.Signal[*view.View] // never nil
	link  *ui.Signal[Link]
	size  *ui.Signal[size] // from here on made by View, which knows the window
	place *ui.Signal[place]
	lamps lamps
	held  *ui.Signal[map[string]home.Change] // what a finger says, by key, until the hub agrees
	slow  *ui.Signal[map[string]bool]        // where the hub takes its time
	said  time.Time                          // the hub's clock with the newest view
	heard time.Time                          // and ours

	refused *ui.Signal[string] // the name of what the hub did not do; "" is nothing
	forgive func()             // stops the timer that forgets it

	senders map[string]*sender
	arts    map[string]*ui.Bitmap // nil while one is fetched
	artSeen *ui.Signal[int]       // grows when a picture arrives
	pages   pageState

	reload func() // stops the timer that loads the graphs or the chart again

	clock clock
	alone alone
}

// New makes the screens. mounted is called on the main thread when they are ready for Show.
func New(host Host, mounted func()) *App {
	return &App{
		host: host, mounted: mounted,
		view:    ui.NewSignalFunc(&view.View{}, func(a, b *view.View) bool { return a == b }),
		link:    ui.NewSignal(Starting),
		held:    ui.NewSignalFunc(map[string]home.Change{}, nil),
		slow:    ui.NewSignalFunc(map[string]bool{}, nil),
		refused: ui.NewSignal(""),
		senders: map[string]*sender{},
		arts:    map[string]*ui.Bitmap{},
		artSeen: ui.NewSignal(0),
		pages:   newPageState(),
	}
}

// Fonts registers the fonts of the screens. Call it before the window opens.
func Fonts() error { return registerFonts() }

// Show takes a newer view.
func (a *App) Show(v *view.View) {
	a.c.Post(func() {
		a.said, a.heard = v.Now, a.c.Now()
		a.view.Set(v)
		a.link.Set(Connected)
	})
}

// SetLink says how the connection stands.
func (a *App) SetLink(l Link) {
	a.c.Post(func() {
		a.link.Set(l)
		if l != Connected {
			a.held.Set(map[string]home.Change{})
			if l == Lost {
				a.home()
			}
		}
	})
}

// Back closes layers until so many are left, as the system's Back does, which can jump over several.
func (a *App) Back(left int) { a.c.Post(func() { a.close(left) }) }

func (a *App) close(left int) {
	here := a.place.Peek()
	if a.lamps.raised.Peek() && left == a.depth(here) {
		a.raise(false)
		return
	}
	for a.depth(here) > left {
		if here.from == nil {
			here = place{page: homePage}
			break
		}
		here = *here.from
	}
	a.open(here)
}

// depth counts the pages from the first one to a place.
func (a *App) depth(p place) int {
	switch {
	case p.page == homePage:
		return 0
	case p.from == nil:
		return 1
	}
	return 1 + a.depth(*p.from)
}

// layers counts what lies over the first screen.
func (a *App) layers() int {
	n := a.depth(a.place.Peek())
	if a.lamps.raised.Peek() {
		n++
	}
	return n
}

// Mood applies a mood by its id, as a shortcut of the app's icon does. An unknown one does nothing.
func (a *App) Mood(id string) {
	a.c.Post(func() {
		for _, m := range a.view.Peek().Moods {
			if m.ID == id {
				a.press(id, switched(true))
			}
		}
	})
}

// Accounts opens the page of the accounts, as at the end of a sign-in. problem is why it did not work, or "".
func (a *App) Accounts(problem string) {
	a.c.Post(func() {
		a.open(place{page: string(view.OpensAccounts)})
		a.pages.problem.Set(problem)
	})
}

func (a *App) open(p place) {
	if p.same(a.place.Peek()) {
		a.raise(false)
		return
	}
	for q := p.from; q != nil; q = q.from {
		if q.same(p) { // back at a page that led here, instead of in a circle
			p = *q
			break
		}
	}
	a.pages.reset()
	a.place.Set(p)
	a.raise(false)
	if p.page == string(view.OpensRoom) {
		a.fetchHistory()
	}
}

// follow opens what a view points to, such as "light/mood". called is the name of what was touched.
func (a *App) follow(o view.Opens, called string) {
	if name, ok := strings.CutPrefix(string(o), string(view.OpensChart)); ok && name != "" {
		span := home.SpanDay
		if a.place.Peek().page == chartPage {
			span = a.pages.chart.span
		}
		a.openChart(name, called, span)
		return
	}
	if row, ok := strings.CutPrefix(string(o), string(view.OpensLight)); ok && row != "" {
		a.open(place{page: "light", row: row, from: a.behind()})
		return
	}
	if o != "" {
		a.open(place{page: string(o), from: a.behind()})
	}
}

// behind is the place that what it opens leads back to. From one chart to the next it stays the same.
func (a *App) behind() *place {
	switch here := a.place.Peek(); here.page {
	case homePage:
		return nil
	case chartPage:
		return here.from
	default:
		return &here
	}
}

func (a *App) live() bool { return a.link.Get() == Connected }

// now goes on from what the hub said, by the time that passed since, so that a device may set its clock meanwhile.
func (a *App) now() time.Time {
	if a.said.IsZero() {
		return a.c.Now()
	}
	return a.said.Add(a.c.Now().Sub(a.heard))
}

// pick follows one part of the view and wakes its readers only when that part changes.
func pick[T any](a *App, part func(*view.View) T) func() T {
	return derive(func() T { return part(a.view.Get()) })
}

// derive follows a computed value the same way.
func derive[T any](make func() T) func() T {
	return ui.NewMemoFunc(make, func(x, y T) bool { return reflect.DeepEqual(x, y) }).Get
}

// nth follows one item of a list; past its end it is empty.
func nth[T any](items func() []T, i int) func() T {
	return derive(func() (item T) {
		if all := items(); i < len(all) {
			item = all[i]
		}
		return item
	})
}

// or is what a pointer points to, or the empty value for nil.
func or[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}

// each makes one part per item and keeps it while their number stays, so that a finger and the focus stay too.
func each[T any](items func() []T, part func(i int, item func() T)) {
	ui.DynamicOn(func() int { return len(items()) }, func(n int) {
		for i := range n {
			part(i, nth(items, i))
		}
	})
}
