package ui

import (
	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/home"
)

// shortcuts are the keys of a laptop. A text field that has the focus keeps the keys that type.
func (a *App) shortcuts() {
	key := func(k ui.Key, act func()) {
		ui.Shortcut(0, k, func() {
			if a.size.Peek().Wide && a.link.Peek() == Connected && !a.c.ShortcutRepeated() {
				act()
			}
		})
	}
	for i, k := range []ui.Key{ui.Key1, ui.Key2, ui.Key3} {
		key(k, func() {
			if moods := a.view.Peek().Moods; i < len(moods) {
				a.press(moods[i].ID, switched(true))
			}
		})
	}
	key(ui.Key0, func() {
		if off := a.view.Peek().Off; off != nil {
			a.press(off.ID, switched(!off.Off))
		}
	})
	key(ui.KeySpace, func() {
		if m := a.view.Peek().Music; m != nil && m.Title != "" && !m.Fixed {
			a.press(m.ID, home.Change{Play: new(!m.Playing)})
		}
	})
	ui.Shortcut(0, ui.KeyEscape, func() {
		if !a.c.ShortcutRepeated() {
			a.close(max(0, a.layers()-1))
		}
	})
}
