package ui

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/look"
	"github.com/saanuregh/hearth/internal/view"
)

// allDevices leads from a page about some devices to the page of all.
func (a *App) allDevices() {
	aside("All devices", func() { a.open(place{page: string(view.OpensDevices), from: a.behind()}) })
}

// aside is a small way to another page, beside a title.
func aside(name string, act func()) {
	button(name, act).Style(s.Height(hit), s.NoShrink(true)).Children(func() {
		say(name, small, s.Regular, soft)
		arrow()
	})
}

// history leads from a lamp or the weather to its chart, when it has one.
func (a *App) history(opens func(*view.View) view.Opens) func() {
	return func() {
		to := pick(a, opens)
		ui.Show(func() bool { return to() != "" }, func() { aside("History", func() { a.follow(to(), "History") }) })
	}
}

func (a *App) devicesPage(size) {
	places := pick(a, func(v *view.View) []view.Place { return v.Devices })
	a.withdraw(func(id string) bool {
		return slices.ContainsFunc(places(), func(p view.Place) bool {
			return slices.ContainsFunc(p.Things, func(t view.Thing) bool { return t.ID == id && t.On })
		})
	})
	each(places, func(i int, at func() view.Place) {
		ui.Show(func() bool { return at().Name != "" }, func() {
			top := 14.0
			if i == 0 {
				top = 0
			}
			ui.Row().Style(s.Height(30), s.Margin(px(top), 0, 0, 0), s.Gap(8), s.NoShrink(true)).Children(func() {
				glyph := func() string { return look.Icons[at().Icon] }
				icon(glyph, 20, soft).Hidden(func() bool { return glyph() == "" })
				say(func() string { return at().Name }, small, s.Medium, soft).Role(ui.RoleHeading)
			})
		})
		each(func() []view.Thing { return at().Things }, func(_ int, t func() view.Thing) { a.device(t) })
	})
	ui.Show(func() bool { return len(places()) == 0 }, func() { notice("Nothing here yet", "Lamps, plugs and sensors show here.") })

	screens := pick(a, func(v *view.View) []view.ScreenLink { return v.Screens })
	kiosk := pick(a, func(v *view.View) bool { return v.Kiosk }) // whoever passes by should not take it off its screen
	ui.Show(func() bool { return len(screens()) > 0 && !kiosk() }, func() {
		present := func() string {
			for _, o := range screens() {
				if o.On {
					return o.Name
				}
			}
			return ""
		}
		button(func() string { return "This screen, " + present() }, func() {
			a.open(place{page: string(view.OpensScreens), from: a.behind()})
		}).Style(s.Height(hit), s.Width(s.Fill), s.Margin(14, 0, 0, 0), s.NoShrink(true)).Children(func() {
			say("This screen", small, s.Regular, soft).Style(s.Grow(1))
			say(present, small, s.Regular, cream)
			arrow()
		})
	})
}

// device is one line: what switches it, its name, and its state in words.
func (a *App) device(t func() view.Thing) {
	asking := func() bool { return a.pages.ask.Get() == t().ID && t().On && !t().Dead }
	type shape struct{ dead, locked, switches, asks, opens bool }
	ui.DynamicOn(func() shape {
		d := t()
		return shape{d.Dead, d.Locked, d.Switch, asking(), d.Opens != ""}
	}, func(is shape) {
		ui.Row().Style(s.Height(hit), s.Gap(12), s.Margin(0, 0, 0, -(rowHigh-smallDisc)/2), s.NoShrink(true)).Children(func() {
			switch {
			case is.dead:
				sign(iconAlert, alarm, rowHigh)
			case is.locked:
				sign(iconLock, soft, rowHigh)
			case is.switches:
				a.disc(func() string { return t().Name }, smallDisc, 20, func() bool { return t().On }, func() {
					a.switchPlug(t().ID, t().On, t().Confirm != "")
				})
			default:
				ui.Box().Style(s.Width(rowHigh), s.NoShrink(true))
			}
			if is.asks {
				ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
					cut("Cut power?", normal, s.Semibold, cream)
					cut(func() string { return t().Confirm }, small, s.Regular, soft)
				})
				dangerButton("Cut", func() { a.cutPower(t().ID) })
				return
			}
			words := func() {
				cut(func() string { return t().Name }, normal, s.Medium, cream).Style(s.Grow(1))
				say(func() string { return t().Text }, small, s.Regular, soft).Style(s.NoShrink(true), tinted(func() bool { return t().Fault }, alarm))
			}
			if !is.opens {
				ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(10)).Children(words)
				return
			}
			button(func() string { return t().Name + ", " + t().Text + ", more" }, func() { a.follow(t().Opens, t().Name) }).
				Style(s.Grow(1), s.MinWidth(0), s.Height(hit), s.Gap(10)).Children(func() {
				words()
				arrow().Style(s.Margin(0, -7, 0, -11))
			})
		})
	})
}

// sign stands in place of a switch.
func sign(glyph string, c s.Color, wide float64) {
	ui.Box().Style(s.Width(px(wide)), s.Height(px(wide)), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() { icon(glyph, 22, c) })
}

// screensPage offers every screen. It is all there is when the address names one that there is not.
func (a *App) screensPage(size) {
	each(pick(a, func(v *view.View) []view.ScreenLink { return v.Screens }), func(_ int, o func() view.ScreenLink) {
		button(func() string { return o().Name }, func() {
			if !o().On { // it starts the app anew
				a.host.Choose(o().ID)
			}
		}).Role(ui.RoleRadio).Checked(func() bool { return o().On }).
			Style(s.Height(52), s.Width(s.Fill), s.NoShrink(true)).Children(func() {
			cut(func() string { return o().Name }, large, s.Medium, cream).Style(s.Grow(1))
			icon(iconCheck, 24, cream).Hidden(func() bool { return !o().On })
			icon(iconGo, 24, faint).Hidden(func() bool { return o().On })
		})
	})
	ui.Text("Each screen has an address of its own. Install or bookmark Hearth again after choosing, so that it opens with this one.").
		Style(s.FontSize(small), s.FixedLineHeight(23), s.TextColor(soft), s.Margin(18, 0, 0, 0), s.Width(s.Fill))
}
