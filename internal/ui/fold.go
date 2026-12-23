package ui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/look"
	"github.com/saanuregh/hearth/internal/view"
)

// lamps is where the music, the lamps and the moods of an upright window are. They stand on the first page and on the page of
// a lamp. Under every other page they fold into a bar, which raises them over it.
type lamps struct {
	raised *ui.Signal[bool]
	folded func() bool  // the bar stands in their place
	sunk   *ui.Animated // from 0, in their place, to 1, below the window
}

func (a *App) foldLamps() {
	l := &a.lamps
	l.raised = ui.NewSignal(false)
	l.folded = derive(func() bool { return a.covered() && !l.raised.Get() })
	l.sunk = ui.NewAnimated(0, ui.Animation{Duration: liftFor, Ease: slowing})
	ui.Watch(l.folded, func(folded, _ bool) {
		switch {
		case folded:
			l.sunk.Set(1)
		case !a.size.Peek().Wide:
			l.sunk.Set(0)
		default: // the window became one where they always stand
			l.sunk.Jump(0)
		}
	})
}

// covered reports whether the open page wants the room of the lamps.
func (a *App) covered() bool {
	page := a.place.Get().page
	return !a.size.Get().Wide && page != homePage && page != "light"
}

// raise brings the folded lamps up over the page, or puts them away, and tells the outside what Back would close.
func (a *App) raise(up bool) {
	a.lamps.raised.Set(up)
	a.host.Opened(a.layers())
}

// foldable places the page of an upright window, the bar at its foot and the second block, which slides between its place
// and below the window. The page ends where that begins.
func (a *App) foldable(z size) {
	l := &a.lamps
	below := z.H - z.Touch
	up := func() bool { return a.covered() && l.raised.Get() }
	stands := derive(func() float64 { // where the page ends while nothing is folded
		if a.place.Get().page == "light" {
			return z.Beside
		}
		return z.Touch
	})
	page := ui.Box().Style(s.Position(s.Absolute), s.Left(px(z.X)), s.Top(0), s.Width(column), s.Overflow(s.Clip),
		s.Height(derive(func() float32 { return px(min(z.Page, stands()+below*float64(l.sunk.Get()))) })))
	ui.Effect(func() { fadeFoot(page, up(), 60/z.Touch) })
	page.Children(func() {
		ui.DynamicOn(func() float64 {
			if a.covered() {
				return z.Page
			}
			return stands()
		}, func(high float64) {
			dim := func() float32 { return 1 }
			if high == z.Page {
				dim = func() float32 { return 0.35 + 0.65*l.sunk.Get() }
			}
			ui.Box().Style(s.Width(column), s.Height(px(high)), s.NoShrink(true), ui.LiveOpacity(dim)).
				IgnoreInput(up).AccessHidden(up).Children(func() { a.page(z, high) })
		})
		ui.Show(up, func() {
			button("Put the lamps away", func() { a.raise(false) }).Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(column), s.Height(px(z.Touch)), s.Pressed(s.Opacity(1)))
		})
	})
	a.foot(z.X, func() view.Line { return a.told(false) }, func() float64 {
		if l.folded() {
			return z.Page
		}
		return stands()
	})
	ui.Row().Style(s.Position(s.Absolute), s.Left(px(z.X+pad-6)), s.Top(px(z.H-barHigh-footing)), s.Width(inner+12), s.Height(barHigh),
		s.Invisible(func() bool { return !l.folded() }), ui.LiveOpacity(l.sunk)).Children(a.bar)
	a.touch(z).Style(
		ui.LivePose(func() s.Transform { return s.Transform{Y: l.sunk.Get() * px(below)} }),
		s.Invisible(derive(func() bool { return l.folded() && l.sunk.Get() >= 1 })),
	).IgnoreInput(derive(func() bool { return l.sunk.Get() > 0 })) // a second touch of "Lamps" would switch the one that arrives there
}

// fadeFoot lets the lowest part of a box, a share of its height, fade out while something goes on below it.
func fadeFoot(el ui.Element, on bool, part float64) {
	if !on {
		el.Mask()
		return
	}
	full := s.RGB(0, 0, 0)
	el.Mask(ui.Mask{Image: ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{{Color: full, At: 0}, {Color: full, At: px(1 - part)}, {Color: s.Transparent, At: 1}}}})
}

// scrolling is a box, about so high, whose foot fades out while more lies below it.
func scrolling(high float64) ui.Element {
	at := ui.NewScrollState()
	view := ui.ScrollView().TrackScroll(at)
	more := derive(func() bool { return at.MaxY()-at.Y() > 6 })
	ui.Effect(func() { fadeFoot(view, more(), 36/high) })
	return view
}

// bar is the folded lamps: a button that raises them, then the moods and Off.
func (a *App) bar() {
	cell := s.Of(s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.Center), s.Height(barHigh), s.Gap(3), s.Padding(0, 4))
	lamps := pick(a, func(v *view.View) int { return len(v.Rows) })
	wrong := derive(func() bool {
		for _, r := range a.view.Get().Rows {
			if r.Warn != "" {
				return true
			}
		}
		return false
	})
	moods := func() bool { v := a.view.Get(); return len(v.Moods) > 0 || v.Off != nil }
	ui.DynamicOn(lamps, func(n int) {
		if n > 0 {
			a.raiser(cell, wrong)
		}
		ui.Show(func() bool { return n > 0 && moods() }, func() {
			ui.Box().Style(s.Width(1), s.Height(40), s.Margin(0, 6), s.NoShrink(true), s.Background(quiet))
		})
		look := func(mood func() view.Mood) s.Attr {
			wide := func() float32 { return px(max(hit, look.TextWidth(mood().Name, small)+12)) } // a long name takes room from the short ones
			return s.Of(cell, s.Basis(wide), s.Grow(1), s.MinWidth(hit))
		}
		a.eachMood(small, n > 2, look, s.Of(s.AlignSelf(s.Stretch), s.TextAlign(s.Center)))
	})
}

func (a *App) raiser(cell s.Attr, wrong func() bool) {
	onAlarm := tinted(wrong, ink)
	button(func() string {
		if wrong() {
			return "Lamps, one needs attention"
		}
		return "Lamps"
	}, func() { a.raise(true) }).Style(cell, s.Width(76), s.NoShrink(true), s.Radius(20), s.When(wrong, s.Background(alarm))).Children(func() {
		icon(func() string {
			if wrong() {
				return iconAlert
			}
			return look.Icons["lamp"]
		}, icons, cream).Style(s.Margin(2, 0), onAlarm)
		ui.Row().Style(s.Align(s.Center)).Children(func() {
			say("Lamps", small, s.Regular, cream).Style(onAlarm)
			icon(iconRaise, small, soft).Style(s.Margin(0, -3, 0, 0), onAlarm)
		})
	})
}
