package ui

import (
	"maps"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/home"
)

const sendEvery = 100 * time.Millisecond

// sender keeps a drag to one request at a time, at most ten a second, and always ends with the newest value.
type sender struct {
	id      string
	waiting *home.Change
	busy    bool
	last    time.Time
	holding bool // a finger is down
	timer   func()
}

const (
	refusedFor   = 10 * time.Second
	settingAfter = 300 * time.Millisecond // a quicker answer needs no word
)

// press sends a change at once. Presses are never merged.
func (a *App) press(id string, c home.Change) { a.send(id, c, false, func() {}) }

// send asks for a change, and says for a while when the hub refuses it. When the hub is not reached at all, the host says so.
func (a *App) send(id string, c home.Change, confirmed bool, done func()) {
	a.host.Send(id, c, confirmed, func(err error) {
		a.c.Post(func() {
			switch name := a.called(id); {
			case err == nil && a.refused.Peek() == name:
				a.refused.Set("")
			case err != nil && a.link.Peek() == Connected:
				a.refuse(name)
			}
			done()
		})
	})
}

func (a *App) refuse(name string) {
	a.refused.Set(name)
	if a.forgive != nil {
		a.forgive()
	}
	a.forgive = a.c.After(refusedFor, func() { a.refused.Set("") })
}

// called is the name of what a command was for.
func (a *App) called(id string) string {
	v := a.view.Peek()
	for _, r := range v.Rows {
		if r.ID == id {
			return r.Name
		}
	}
	for _, m := range append(v.Moods[:len(v.Moods):len(v.Moods)], or(v.Off)) {
		if m.ID == id {
			return m.Name
		}
	}
	for _, p := range v.Devices {
		for _, t := range p.Things {
			if t.ID == id {
				return t.Name
			}
		}
	}
	switch {
	case id == or(v.Music).ID:
		return v.Music.Service
	case id == v.Day.TasksID:
		return "Tasks"
	}
	return "Hearth" // it is gone since
}

// switched is the change to on or off.
func switched(on bool) home.Change { return home.Change{Settings: home.Settings{On: &on}} }

// Keys under which a slider that is not a thing of its own holds its value.
const (
	volumeKey = "volume of the music"
	seekKey   = "position of the music"
)

// newer lays a change over an older one of the same finger.
func newer(c, old home.Change) home.Change {
	if c.On != nil && !*c.On {
		return c // off drops everything else
	}
	c.Settings = c.Settings.Implied().Over(old.Settings)
	return c
}

// drag shows a value at once and sends it to a thing when it is its turn. Everything one finger moves shares a key.
func (a *App) drag(key, id string, c home.Change) {
	a.held.Update(func(h map[string]home.Change) map[string]home.Change {
		h = maps.Clone(h)
		h[key] = newer(c, h[key])
		return h
	})
	s := a.sender(key)
	s.id = id
	if s.waiting != nil {
		c = newer(c, *s.waiting)
	}
	s.waiting = new(newer(c, home.Change{}))
	a.turn(key)
}

func (a *App) sender(key string) *sender {
	s := a.senders[key]
	if s == nil {
		s = &sender{}
		a.senders[key] = s
	}
	return s
}

// hold keeps the finger's value on the screen until release, and then until the hub answered the last request.
func (a *App) hold(key string) { a.sender(key).holding = true }

func (a *App) release(key string) {
	a.sender(key).holding = false
	a.settle(key)
}

// onClose lets go of what a finger holds when its control goes away, because no release comes then.
func (a *App) onClose(letGo func()) { ui.OnCleanup(func() { a.c.Post(letGo) }) }

func (a *App) settle(key string) {
	s := a.sender(key)
	if s.holding || s.busy || s.waiting != nil {
		return
	}
	if _, held := a.held.Peek()[key]; held {
		a.held.Update(func(h map[string]home.Change) map[string]home.Change {
			h = maps.Clone(h)
			delete(h, key)
			return h
		})
	}
}

func (a *App) turn(key string) {
	s := a.sender(key)
	if s.busy || s.waiting == nil || s.timer != nil {
		return
	}
	if wait := sendEvery - a.c.Now().Sub(s.last); wait > 0 && !s.last.IsZero() {
		s.timer = a.c.After(wait, func() {
			s.timer = nil
			a.turn(key)
		})
		return
	}
	c := *s.waiting
	s.waiting, s.busy, s.last = nil, true, a.c.Now()
	slow := func(is bool) {
		if a.slow.Peek()[key] != is {
			a.slow.Update(func(all map[string]bool) map[string]bool {
				all = maps.Clone(all)
				all[key] = is
				return all
			})
		}
	}
	inTime := a.c.After(settingAfter, func() { slow(true) })
	a.send(s.id, c, false, func() {
		inTime()
		slow(false)
		s.busy = false
		a.turn(key)
		a.settle(key)
	})
}
