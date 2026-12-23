//go:build js

package client

import (
	"log"
	"syscall/js"
)

// awake keeps the display on, for a screen that nobody closes.
type awake struct {
	wanted  bool
	asked   bool     // the browser, which has not refused or let go of it
	lock    js.Value // what keeps it on; undefined without one
	refused bool     // that was logged
}

// want follows what the screen is, which a new config may change.
func (a *awake) want(wanted bool) {
	if a.wanted = wanted; wanted {
		a.ask()
		return
	}
	a.letSleep()
}

// ask asks the browser again, if need be. It lets go by itself when the page is hidden, and offers this only to a page that
// came over HTTPS or from this machine. Safari wants a touch first.
func (a *awake) ask() {
	locks := window.Get("navigator").Get("wakeLock")
	if !a.wanted || a.asked || !visible() || locks.IsUndefined() {
		return
	}
	a.asked = true
	then(locks.Call("request", "screen"), func(lock js.Value) {
		var released js.Func
		released = js.FuncOf(func(js.Value, []js.Value) any {
			released.Release()
			a.asked, a.lock = false, js.Undefined()
			return nil
		})
		lock.Call("addEventListener", "release", released)
		if a.lock = lock; !a.wanted { // no more, meanwhile
			a.letSleep()
		}
	}, func(err error) {
		if a.asked = false; !a.refused {
			a.refused = true
			log.Printf("the display may go dark: %v", err)
		}
	})
}

func (a *awake) letSleep() {
	if !a.lock.IsUndefined() {
		a.lock.Call("release")
	}
}
