package ui

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/home"
)

func percent(v int) string { return strconv.Itoa(v) + "%" }

// px turns a measure into a length.
func px(v float64) float32 { return float32(v) }

// say is a text in the words' font.
func say[V ui.StringValue](text V, points float64, weight s.Weight, c s.Color) ui.Element {
	return ui.Text(text).Style(s.FontSize(px(points)), s.FixedLineHeight(px(points*1.2)), s.FontWeight(weight), s.TextColor(c), s.NoWrap(true), brightens(c))
}

// brightens lets a quiet colour light up while the mouse is over its button.
func brightens(c s.Color) s.Attr {
	if c == soft || c == faint {
		return s.GroupHover(s.TextColor(cream))
	}
	return s.Of()
}

// cut is a text that ends in dots where it does not fit.
func cut[V ui.StringValue](text V, points float64, weight s.Weight, c s.Color) ui.Element {
	return say(text, points, weight, c).Style(s.SingleLine(true), s.NoWrap(false), s.MinWidth(0)) // NoWrap would keep its whole width in a column
}

// figureText is a large number. Its line is as high as its digits.
func figureText[V ui.StringValue](text V, points float64) ui.Element {
	return ui.Text(text).Style(s.Font(figures), s.FontSize(px(points)), s.FixedLineHeight(px(points*0.8)), s.NoWrap(true), s.TextColor(cream))
}

// sizing follows a function with the size of a large figure.
func sizing(at func() float64) s.Attr {
	return s.Of(s.FontSize(func() float32 { return px(at()) }), s.FixedLineHeight(func() float32 { return px(at() * 0.8) }))
}

// tinted gives a text another colour while something is so, also under the mouse, where a quiet one would light up.
func tinted(on func() bool, c s.Color) s.Attr {
	return s.When(on, s.TextColor(c), s.GroupHover(s.TextColor(c)))
}

func icon[V ui.StringValue](glyph V, points float64, c s.Color) ui.Element {
	return ui.Text(glyph).Style(s.Font(glyphs), s.FontSize(px(points)), s.FixedLineHeight(px(points)), s.NoWrap(true), s.TextColor(c), brightens(c)).AccessHidden(true)
}

// arrow stands after a word that opens a page.
func arrow() ui.Element { return icon(iconGo, 17, faint).Style(s.Margin(0, -7, 0, -1)) }

var plain = s.Of(s.Justify(s.Start), s.Align(s.Center), s.Cursor(s.CursorPointer), s.Pressed(s.Opacity(0.7)))

// button is a part that acts when it is touched. It has no look of its own.
func button[V ui.StringValue](name V, act func()) ui.Element {
	return ui.ButtonBase().Label(name).OnClick(act).Group().Style(plain)
}

var pillLook = s.Of(
	s.Height(pill), s.Radius(pill/2), s.Padding(0, 14), s.Justify(s.Center), ui.GradientFill(glass),
	s.Hover(ui.GradientFill(glassLit)),
)

// head is the title of a page, which leads back.
func (a *App) head(title func() string, z size, back func(), extra ...func()) {
	ui.Row().Style(s.Height(px(z.Head)), s.Padding(px(z.Head-60), pad, 12, pad), s.Justify(s.SpaceBetween)).Children(func() {
		if back == nil {
			cut(title, 25, s.Semibold, cream).Role(ui.RoleHeading)
		} else {
			button(func() string { return "Back, " + title() }, back).Style(s.Height(hit), s.MinWidth(0), s.Margin(0, 0, 0, -10), s.Padding(0, 24, 0, 0)).Children(func() {
				icon(iconBack, 28, cream).Style(s.Margin(0, -3, 0, 0))
				cut(title, 25, s.Semibold, cream)
			})
		}
		for _, more := range extra {
			more()
		}
	})
}

// home is where the title of a page leads; nil on the page a laptop always shows.
func (a *App) home() func() {
	if a.place.Peek().page == a.rest() {
		return nil
	}
	return func() { a.open(place{page: homePage}) }
}

// notice stands in place of a page's content.
func notice[V, W ui.StringValue](title V, text W, more ...func()) {
	ui.Column().Style(s.Padding(24, 0, 0, 0), s.Align(s.Start)).Children(func() {
		ui.Text(title).Style(s.FontSize(large), s.FontWeight(s.Semibold))
		ui.Text(text).Style(s.FontSize(normal), s.FixedLineHeight(26), s.TextColor(soft), s.Margin(10, 0, 24, 0), s.Width(s.Fill))
		for _, m := range more {
			m()
		}
	})
}

// line is a name on the left and a control on the right.
func line[V ui.StringValue](name V, control func()) {
	ui.Row().Style(s.MinHeight(pill), s.Margin(10, 0, 0, 0), s.Align(s.Start), s.NoShrink(true)).Children(func() {
		say(name, small, s.Regular, soft).Style(s.Width(label), s.NoShrink(true), s.FixedLineHeight(pill))
		control()
	})
}

type option struct {
	Name    string
	On, Off bool // chosen, and not to be chosen
}

// options is a row of buttons of which one may be chosen. Those that do not fit stand on the next line.
func options(all func() []option, choose func(i int), look ...s.Attr) {
	ui.Row().Style(s.Gap(8), s.Grow(1), s.MinWidth(0), s.Wrap(true)).Children(func() {
		each(all, func(i int, item func() option) {
			on, off := func() bool { return item().On }, func() bool { return item().Off }
			button(func() string { return item().Name }, func() { choose(i) }).
				Role(ui.RoleToggleButton).Checked(on).Disabled(off).
				Style(pillLook, s.Padding(0, 6), s.Grow(1), s.Basis(s.Auto), s.MaxWidth(s.Fill), s.Of(look...), s.When(on, chosen)).
				Children(func() {
					cut(func() string { return item().Name }, small, s.Regular, cream).
						Style(tinted(on, dark), s.When(on, s.FontWeight(s.Semibold)), tinted(off, dead))
				})
		})
	})
}

var chosen = s.Of(ui.GradientFill(nil), s.Background(cream), s.Hover(ui.GradientFill(nil), s.Background(cream)))

// mainButton is a cream button, and dangerButton a yellow one.
func mainButton(name string, act func())   { loudButton(name, act, cream, dark) }
func dangerButton(name string, act func()) { loudButton(name, act, alarm, ink) }

func loudButton(name string, act func(), fill, text s.Color) {
	button(name, act).Style(s.Height(pill), s.Radius(pill/2), s.Padding(0, 18), s.Background(fill), s.Justify(s.Center), s.NoShrink(true), s.Hover(s.Opacity(0.88))).
		Children(func() { say(name, normal, 650, text) })
}

// slide follows a finger along an element: a tap jumps, a drag moves relative to where the value was, and a pull
// across is neither. set gets 0 to 1.
type slide struct {
	a      *App
	key    string // of the finger on it
	length float64
	value  func() float64
	set    func(float64)

	down, moved bool
	x, y, from  float64
}

const (
	dragAfter   = 12.0 // of a control that lies among things that scroll
	cancelAfter = 12.0
)

func (d *slide) on(e ui.PointerEvent) {
	x, y := float64(e.X), float64(e.Y)
	along, off := x-d.x, y-d.y
	switch e.Kind {
	case ui.PointerPress:
		if e.Button != 0 {
			return
		}
		d.down, d.moved, d.x, d.y, d.from = true, false, x, y, d.value()
		d.a.hold(d.key)
	case ui.PointerMove:
		switch {
		case !d.down:
		case d.moved:
			d.set(clamp(d.from+along/d.length, 0, 1))
		case max(off, -off) > cancelAfter:
			d.end()
		case max(along, -along) >= dragAfter:
			d.moved, d.x = true, x
		}
	case ui.PointerRelease:
		if d.down && !d.moved {
			d.set(clamp(x/d.length, 0, 1))
		}
		fallthrough
	case ui.PointerCancel:
		d.end()
	}
}

func (d *slide) end() {
	if d.down {
		d.down = false
		d.a.release(d.key)
	}
}

// arrows changes a value from 0 to 1 with the arrow keys.
func arrows(value func() float64, set func(float64)) func(ui.KeyEvent) bool {
	return func(e ui.KeyEvent) bool {
		by := map[ui.Key]float64{ui.KeyRight: 0.05, ui.KeyUp: 0.05, ui.KeyLeft: -0.05, ui.KeyDown: -0.05}[e.Key]
		if by == 0 || e.Mods != 0 {
			return false
		}
		set(clamp(value()+by, 0, 1))
		return true
	}
}

// volume is a slider that lies down.
func (a *App) volume(id string, value func() int) {
	const width = inner - label
	shown := func() int {
		if v := a.held.Get()[volumeKey].Volume; v != nil {
			return *v
		}
		return value()
	}
	set := func(v float64) {
		a.drag(volumeKey, id, home.Change{Volume: new(int(v*100 + 0.5))})
	}
	part := func() float64 { return float64(shown()) / 100 }
	d := &slide{a: a, key: volumeKey, length: width, value: part, set: set}
	a.onClose(d.end)
	spoken := func() string { return percent(shown()) }
	ui.Box().Style(s.Width(width), s.Height(pill), s.Radius(pill/2), s.Overflow(s.Clip), ui.GradientFill(glass), s.Cursor(s.CursorResizeEW)).
		Focusable().Role(ui.RoleSlider).Label("Volume").Value(spoken).
		DragAxis(s.Horizontal).OnPointer(d.on).OnKey(arrows(part, set)).Children(func() {
		at := func() float64 { return part() * width }
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Height(pill), s.Background(cream), s.Width(func() s.Length { return s.Px(px(at())) }))
		inside := func() bool { return at() > 72 }
		ui.Box().Style(s.Position(s.Absolute), s.Top((pill-22)/2), s.Width(4), s.Height(22), s.Radius(2), s.Background(bar),
			s.Left(func() s.Length { return s.Offset(px(at() - 11)) })).Hidden(func() bool { return !inside() })
		// The number stays beside the edge: in the light, or in front of a short one.
		const wide = 48.0
		ui.Row().Style(s.Position(s.Absolute), s.Top(0), s.Height(pill), s.Width(wide), s.When(inside, s.Justify(s.End)),
			s.Left(func() s.Length {
				if inside() {
					return s.Px(px(at() - 20 - wide))
				}
				return s.Px(px(at() + 14))
			})).Children(func() { say(spoken, small, s.Semibold, cream).Style(tinted(inside, dark)) })
	})
}

// bar is the colour of the grip on a light surface.
var bar = dark.Alpha(0.6)
