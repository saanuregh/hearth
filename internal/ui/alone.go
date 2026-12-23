package ui

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/view"
)

// aloneAfter is how long nobody touches a screen before it counts as left alone.
const aloneAfter = time.Minute

// alone notices when nobody uses the screen. A kiosk goes back to its first page then, because nobody else closes one.
type alone struct {
	stop func() // the timer
}

func (l *alone) start(a *App) {
	kiosk := pick(a, func(v *view.View) bool { return v.Kiosk })
	ui.Effect(func() {
		kiosk()
		a.used()
	})
	// Pages also change without a touch, as after a sign-in or a lost connection, and are then left alone anew. Only the way
	// home of a kiosk is the end of that.
	ui.Watch(a.place.Get, func(now, _ place) {
		if now.page != homePage || !a.view.Peek().Kiosk {
			a.used()
		}
	})
}

// Touched says that somebody uses the screen.
func (a *App) Touched() { a.c.Post(a.used) }

// used counts anew until the screen is left alone.
func (a *App) used() {
	if a.alone.stop != nil {
		a.alone.stop()
	}
	a.host.Resting(false)
	a.alone.stop = a.c.After(aloneAfter, func() {
		a.alone.stop = nil
		if a.view.Peek().Kiosk {
			a.pages.draft.Set("") // whoever began it is gone
			a.home()
		}
		a.host.Resting(a.layers() == 0 && a.pages.draft.Peek() == "")
	})
}
