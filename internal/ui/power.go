package ui

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/view"
)

// askPower opens Power with the question whether to cut a plug.
func (a *App) askPower(id string) {
	a.open(place{page: string(view.OpensPower)})
	a.pages.ask.Set(id)
}

// withdraw takes the question back when the plug goes off elsewhere, so that it does not come back with the plug.
func (a *App) withdraw(on func(id string) bool) {
	ui.Watch(func() bool { id := a.pages.ask.Get(); return id != "" && !on(id) }, func(gone, _ bool) {
		if gone {
			a.pages.ask.Set("")
		}
	})
}

// switchPlug switches at once, or asks first. The same place again takes the question back, so a double tap is harmless.
func (a *App) switchPlug(id string, on, asks bool) {
	switch {
	case !on || !asks:
		a.press(id, switched(!on))
	case a.pages.ask.Peek() == id:
		a.pages.ask.Set("")
	default:
		a.pages.ask.Set(id)
	}
}

// cutPower is the answer to the question.
func (a *App) cutPower(id string) {
	a.pages.ask.Set("")
	a.send(id, switched(false), true, func() {})
}

func (a *App) powerPage(size) {
	power := pick(a, func(v *view.View) view.Power { return v.Power })
	large := func() bool { return power().Large }
	ui.Row().Style(s.Justify(s.SpaceBetween), s.Align(s.End), s.Padding(6, 0, 0, 0)).Children(func() {
		figureText(func() string { return power().Now }, 78).Style(sizing(func() float64 {
			switch n := len(power().Now); {
			case n > len("1,240 W"):
				return 52
			case n > len("679 W"):
				return 64
			}
			return 78
		}))
		ui.Column().Style(s.Align(s.End)).Children(func() {
			used := func(value func() string, unit string) {
				say(value, small, s.Medium, cream)
				say(unit, small, s.Regular, soft)
			}
			ui.Row().Style(s.Height(23)).Children(func() { used(func() string { return power().Today }, " kWh today") })
			button("Energy by month", func() { a.openChart(string(home.Power), "Power history", home.SpanYear) }).Style(s.Height(hit-4), s.Margin(-10, 0)).Children(func() {
				used(func() string { return power().Month }, " kWh month")
				arrow().Style(s.Margin(0, -6, 0, 0))
			})
			say(func() string { return power().Since }, small, s.Regular, soft).Style(s.Height(23)).Hidden(func() bool { return power().Since == "" })
		})
	})
	shares := func() []int { return power().Shares }
	ui.Row().Style(s.Gap(4), s.Height(12), s.Margin(16, 0, 6, 0)).Children(func() {
		tones := []s.Color{cream, s.Hex("#8f8b83"), s.Hex("#5f5c57")}
		each(shares, func(i int, share func() int) {
			ui.Box().Style(s.Height(12), s.Radius(6), s.MinWidth(14), s.Background(tones[min(i, len(tones)-1)]),
				s.Grow(func() float32 { return float32(share()) })).Hidden(func() bool { return share() == 0 })
		})
	})
	a.withdraw(func(id string) bool {
		return slices.ContainsFunc(power().Plugs, func(p view.Plug) bool { return p.ID == id && p.On })
	})
	each(func() []view.Plug { return power().Plugs }, func(_ int, plug func() view.Plug) { a.plug(plug, large) })
}

func (a *App) plug(plug func() view.Plug, large func() bool) {
	asking := func() bool { return a.pages.ask.Get() == plug().ID && plug().On && !plug().Dead }
	ui.Row().Style(s.MinHeight(68), s.Gap(12), s.NoShrink(true)).Children(func() {
		type kind struct{ dead, locked bool }
		ui.DynamicOn(func() kind { return kind{plug().Dead, plug().Locked != ""} }, func(is kind) {
			switch {
			case is.dead:
				sign(iconAlert, alarm, largeDisc)
			case is.locked:
				sign(iconLock, soft, largeDisc)
			default:
				a.disc(func() string { return plug().Name }, largeDisc, 25, func() bool { return plug().On }, func() {
					p := plug()
					a.switchPlug(p.ID, p.On, p.Confirm != "")
				})
			}
		})
		title := func() string {
			if asking() {
				return "Cut power?"
			}
			return plug().Name
		}
		under := func() string {
			p := plug()
			switch {
			case asking():
				return p.Confirm
			case p.Warn != "":
				return p.Warn
			}
			return p.Energy
		}
		wrong := func() bool { return !asking() && (plug().Warn != "" || plug().Dead) }
		button(func() string {
			return strings.Join(slices.DeleteFunc([]string{title(), plug().Locked, under()}, func(t string) bool { return t == "" }), ", ")
		}, func() { a.follow(plug().Opens, plug().Name) }).Disabled(func() bool { return asking() || plug().Opens == "" }).Style(s.Grow(1), s.MinWidth(0), s.MinHeight(hit), s.Direction(s.Vertical), s.Align(s.Stretch), s.Justify(s.Center)).Children(func() {
			ui.Row().Children(func() {
				cut(title, normal+1, s.Semibold, cream)
				arrow().Style(s.NoShrink(true)).Hidden(func() bool { return asking() || plug().Opens == "" })
			})
			cut(func() string { return plug().Locked }, small, s.Regular, soft).Hidden(func() bool { return plug().Locked == "" })
			cut(under, small, s.Regular, soft).Style(tinted(wrong, alarm))
		})
		ui.Show(asking, func() {
			dangerButton("Cut", func() { a.cutPower(plug().ID) })
		}, func() {
			figureText(func() string { return plug().Watts }, 34).Style(s.NoShrink(true), sizing(func() float64 {
				if large() {
					return 30
				}
				return 34
			}))
		})
	})
}
