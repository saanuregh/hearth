//go:build js

package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"syscall/js"
	"time"
)

var (
	window   = js.Global()
	document = window.Get("document")
)

// The hub waits less than this for a thing, and for a calendar.
const (
	answerWithin = 10 * time.Second
	monthWithin  = 25 * time.Second
)

// listen calls f for every event of a name, for as long as the page lives.
func listen(on js.Value, name string, f func(event js.Value)) {
	on.Call("addEventListener", name, js.FuncOf(func(_ js.Value, args []js.Value) any {
		f(args[0])
		return nil
	}))
}

// after is a timer of the browser, so that f runs in the event loop like everything else. The function it returns stops it.
func after(d time.Duration, f func()) (stop func()) {
	var call js.Func
	call = js.FuncOf(func(js.Value, []js.Value) any {
		call.Release()
		f()
		return nil
	})
	timer := window.Call("setTimeout", call, d.Milliseconds())
	return func() {
		window.Call("clearTimeout", timer)
		call.Release()
	}
}

// then waits for a promise. Exactly one of the two is called.
func then(promise js.Value, good func(js.Value), bad func(error)) {
	var onGood, onBad js.Func
	release := func() { onGood.Release(); onBad.Release() }
	onGood = js.FuncOf(func(_ js.Value, args []js.Value) any {
		release()
		good(args[0])
		return nil
	})
	onBad = js.FuncOf(func(_ js.Value, args []js.Value) any {
		release()
		bad(js.Error{Value: args[0]})
		return nil
	})
	promise.Call("then", onGood, onBad)
}

// refused is an answer of the hub that is not a success.
type refused struct {
	status int
	reason string
}

func (r *refused) Error() string { return fmt.Sprintf("the hub answered %d: %s", r.status, r.reason) }

// fetch asks the hub. A nil body makes it a GET.
func fetch(path string, body []byte, within time.Duration, done func([]byte, error)) {
	options := map[string]any{"signal": window.Get("AbortSignal").Call("timeout", within.Milliseconds())}
	if body != nil {
		options["method"] = "POST"
		options["headers"] = map[string]any{"Content-Type": "application/json"}
		options["body"] = string(body)
		options["keepalive"] = true // the last touch counts, even when the app is closed right after it
	}
	fail := func(err error) { done(nil, fmt.Errorf("asking the hub: %w", err)) }
	then(window.Call("fetch", path, options), func(answer js.Value) {
		then(answer.Call("arrayBuffer"), func(buffer js.Value) {
			array := window.Get("Uint8Array").New(buffer)
			data := make([]byte, array.Length())
			js.CopyBytesToGo(data, array)
			if !answer.Get("ok").Bool() {
				done(nil, &refused{status: answer.Get("status").Int(), reason: string(data[:min(len(data), 200)])})
				return
			}
			done(data, nil)
		}, fail)
	}, fail)
}

func fetchJSON[T any](path string, body []byte, within time.Duration, done func(*T, error)) {
	fetch(path, body, within, func(data []byte, err error) {
		if err != nil {
			done(nil, err)
			return
		}
		into := new(T)
		if err := json.Unmarshal(data, into); err != nil {
			done(nil, fmt.Errorf("the hub's answer cannot be read: %w", err))
			return
		}
		done(into, nil)
	})
}

// reached says whether the hub answered at all.
func reached(err error) bool {
	_, answered := errors.AsType[*refused](err)
	return err == nil || answered
}
