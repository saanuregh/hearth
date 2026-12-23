//go:build js

package client

import "syscall/js"

// back keeps the browser's history in step with how many layers are open. Each entry holds its number.
type back struct {
	open    int  // what the screens want
	pushed  int  // how many entries of ours are there
	leaving bool // the browser was asked to go back, and popstate has not come yet
}

func (b *back) start(closeLayers func(left int)) {
	ours := func(state js.Value) int {
		if state.Type() != js.TypeNumber {
			return 0
		}
		return state.Int()
	}
	b.pushed = ours(window.Get("history").Get("state")) // a reload keeps the entries
	listen(window, "popstate", func(event js.Value) {
		asked := b.leaving
		b.leaving, b.pushed = false, ours(event.Get("state")) // it is there after a Forward
		if asked || b.pushed >= b.open {
			b.step()
			return
		}
		b.open = b.pushed
		closeLayers(b.open)
	})
	b.step()
}

func (b *back) want(layers int) {
	b.open = layers
	b.step()
}

func (b *back) step() {
	if b.leaving { // popstate calls again
		return
	}
	if b.open < b.pushed {
		b.leaving = true
		window.Get("history").Call("go", b.open-b.pushed)
		return
	}
	for b.pushed < b.open {
		b.pushed++
		window.Get("history").Call("pushState", b.pushed, "")
	}
}
