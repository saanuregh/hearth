package ui

import (
	"image"
	"math"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
	"github.com/saanuregh/hearth/internal/view"
)

const (
	mostLights = 6 // of one lantern; a larger group shows its first ones
	dimAfter   = 8.0
	liftFor    = 260 * time.Millisecond
	knobLevel  = 0.8 // how bright the button of a thing that only switches is drawn
)

// slowing is the way a light rises and the lamps slide: fast at first.
func slowing(t float32) float32 { return 1 - (1-t)*(1-t)*(1-t) }

// flame is the light of a lantern at one moment. It is comparable, so that only a change moves it.
type flame struct {
	level, lit float64 // 0 to 100, and 0 to 1
	n          int
	lights     [mostLights]look.Light
}

func (f *flame) all() []look.Light { return f.lights[:f.n] }

func flameOf(r view.Row) flame {
	f := flame{}
	for i, g := range r.Glow {
		if c, err := look.ParseRGB(g.Color); err == nil && i < mostLights {
			f.lights[f.n] = look.Light{Color: c, Share: float64(max(1, g.Share))}
			f.n++
		}
	}
	if f.n == 0 {
		f.n, f.lights[0] = 1, look.Light{Color: look.Bulb, Share: 1}
	}
	if r.On && !r.Dead {
		f.lit = 1
		if r.Dims {
			f.level = float64(r.Level)
		}
	}
	return f
}

// between is the light on its way from one state to another.
func between(from, to flame, t float64) flame {
	if t >= 1 {
		return to
	}
	at := func(a, b float64) float64 { return a + (b-a)*t }
	out := flame{level: at(from.level, to.level), lit: at(from.lit, to.lit), n: max(from.n, to.n)}
	for i := range out.n {
		a, b := from.lights[min(i, from.n-1)], to.lights[min(i, to.n-1)]
		out.lights[i] = look.Light{Color: b.Color, Share: at(a.Share, b.Share)}
		if from.lit > 0 {
			out.lights[i].Color = look.Between(a.Color, b.Color, t)
		}
	}
	return out
}

// lantern is one lamp, group or switch.
type lantern struct {
	a    *App
	size look.Lantern
	key  string          // of the finger on it
	now  func() view.Row // the row, with what the finger says

	from, to flame
	rise     *ui.Animated // 0 to 1 from the one to the other
	light    *ui.Bitmap
	glow     *ui.Bitmap
	painted  flame // what light and glow show, with lit left out

	down, moved bool
	x, y, start float64
}

// heldRow is a row as the finger on it wants it.
func (a *App) heldRow(key string, r view.Row) view.Row {
	set := a.held.Get()[key].Settings
	if set.Empty() || r.Dead {
		return r
	}
	r.Note, r.Warn = "", ""
	if a.slow.Get()[key] {
		r.Note = "setting"
	}
	if set.On != nil {
		r.On = *set.On
	}
	if set.Level != nil {
		r.Level = *set.Level
	}
	if set.Color != nil {
		glow := make([]view.Glow, len(r.Glow))
		for i, g := range r.Glow {
			glow[i] = view.Glow{Color: set.Color.Seen().String(), Share: g.Share}
		}
		r.Glow = glow
	}
	switch {
	case !r.On:
		r.Text = "Off"
	case r.Dims:
		r.Text = percent(r.Level)
	default:
		r.Text = "On"
	}
	return r
}

// blank is a picture to update later.
func blank() *ui.Bitmap { return ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1, 1))) }

func (a *App) lantern(key string, z look.Lantern, row func() view.Row) {
	l := &lantern{a: a, size: z, key: key, light: blank(), glow: blank()}
	a.onClose(l.end)
	ui.Watch(a.lamps.folded, func(_, _ bool) { l.end() }) // it moves away from under the finger
	l.now = derive(func() view.Row { return a.heldRow(key, row()) })
	l.rise = ui.NewAnimated(1, ui.Animation{Duration: liftFor, Ease: slowing})
	first := true
	ui.Watch(func() flame { return flameOf(l.now()) }, func(to, _ flame) {
		l.from, l.to = l.shown(), to
		if first || l.down {
			first = false
			l.rise.Jump(1)
			return
		}
		l.rise.Jump(0)
		l.rise.Set(1)
	})

	dims := l.dims()
	ui.Box().Style(s.Width(px(z.W)), s.Height(px(z.H)), s.NoShrink(true)).Children(func() {
		l.glass(dims)
		if dims {
			l.more()
		}
	})
}

// more is the button over the level and the name, which opens the page of the lamp.
func (l *lantern) more() {
	z := l.size
	ui.Show(func() bool { return l.now().Opens != "" }, func() {
		button(func() string { return l.now().Name + ", more" }, func() { l.a.toggle(l.now().Opens) }).
			Disabled(func() bool { return !l.a.live() }).
			Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(px(z.W)), s.Height(px(z.Cap)), s.Radius(px(z.W/2), px(z.W/2), 0, 0))
	})
}

// glass is what one touches to switch and to dim.
func (l *lantern) glass(dims bool) {
	z := l.size
	el := ui.Box().Style(s.Width(px(z.W)), s.Height(px(z.H)), s.Radius(px(z.W/2)), s.Overflow(s.Clip)).
		Focusable().Disabled(func() bool { return l.now().Dead }).
		Label(func() string { return l.now().Name }).
		Value(l.spoken).OnPointer(l.pointer).DragAxis(s.Vertical).OnKey(l.keys)
	if dims {
		el.Role(ui.RoleSlider).Style(s.Cursor(s.CursorResizeNS))
	} else {
		el.Role(ui.RoleSwitch).Checked(func() bool { return l.now().On }).Style(s.Cursor(s.CursorPointer))
	}
	el.Draw(l.drawGlass).Children(func() {
		fill := s.Of(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(px(z.W)), s.Height(px(z.H)))
		var glow, light, words ui.Element
		if dims {
			ui.Box().Ref(&glow).Style(fill, s.Radius(px(z.W/2)), s.Overflow(s.Clip), ui.LiveOpacity(l.glowing)).Draw(l.drawGlow).IgnoreInput(true)
		}
		ui.Box().Ref(&light).Style(fill, ui.LiveOpacity(func() float32 {
			l.rise.Get()
			l.now()
			return float32(l.shown().lit)
		})).Draw(l.drawLight).IgnoreInput(true)
		ui.Box().Ref(&words).Style(fill).Draw(l.drawWords).IgnoreInput(true)
		ui.Effect(func() {
			l.now()
			l.rise.Get()
			el.Repaint()
			if dims {
				glow.Repaint()
			}
			light.Repaint()
			words.Repaint()
		})
	})
}

// toggle opens a page, and closes it when it is the open one.
func (a *App) toggle(o view.Opens) {
	before := a.place.Peek()
	a.follow(o, "")
	if a.place.Peek().same(before) {
		a.open(place{page: homePage})
	}
}

// spoken is what the lantern says in words.
func (l *lantern) spoken() string {
	r := l.now()
	parts := []string{r.Text}
	if r.Warn != "" {
		parts[0] = r.Warn
	}
	if r.Note != "" {
		parts = append(parts, r.Note)
	}
	return strings.Join(parts, ", ")
}

func (l *lantern) shown() flame { return between(l.from, l.to, float64(l.rise.Peek())) }

func (l *lantern) dims() bool { return ui.Untrack(l.now).Dims }

func (l *lantern) height(level float64) float64 {
	if !l.dims() {
		return l.size.Width()
	}
	return l.size.Height(level)
}

// breaks puts a text that is wider than the lantern on two lines.
func (l *lantern) breaks(text string) string {
	if look.TextWidth(text, small) > l.size.W-10 {
		return strings.Replace(text, " ", "\n", 1)
	}
	return text
}

// noteInside reports whether the note stands in the light, and not above it.
func (l *lantern) noteInside(height float64) bool {
	room := 38.0
	if strings.Contains(l.breaks(ui.Untrack(l.now).Note), "\n") {
		room = 62
	}
	return l.dims() && height > l.size.Base+room
}

func (l *lantern) glowing() float32 {
	l.rise.Get()
	r, f := l.now(), l.shown()
	if r.Note != "" && r.Warn == "" && !l.noteInside(l.height(f.level)) {
		return float32(f.lit) * 0.25 // so that the note above the light can be read
	}
	return float32(f.lit)
}

func (l *lantern) drawGlass(p *ui.Painter, r ui.Rect) {
	row := ui.Untrack(l.now)
	if !row.Dims {
		r = ui.Rect{X: r.X, Y: r.Y + r.H - r.W, W: r.W, H: r.W}
	}
	radius := r.W / 2
	switch {
	case row.Dead:
		p.Border(r, dead, 2, radius)
	case !row.On:
		p.Fill(r, offFill, radius)
		p.Border(r, offLine, 1.5, radius)
	default:
		p.FillGradient(r, glass, radius)
	}
}

// prepare paints the pictures of the light when they changed. How far it is lit is their opacity, not a part of them.
func (l *lantern) prepare() (f flame, height float64) {
	f = l.shown()
	height = l.height(f.level)
	shape := f
	shape.lit = 0
	if f.lit == 0 || shape == l.painted {
		return f, height
	}
	l.painted = shape
	if !l.dims() {
		l.light.Update(look.Lamp(l.size.Width(), height, f.all(), knobLevel, math.Inf(1), 1))
		return f, height
	}
	l.light.Update(look.Lamp(l.size.Width(), height, f.all(), f.level/100, l.size.Base/2, 1))
	l.glow.Update(l.size.Glow(height, f.all()))
	return f, height
}

func (l *lantern) drawGlow(p *ui.Painter, r ui.Rect) {
	if f, _ := l.prepare(); f.lit > 0 {
		p.Image(l.glow, r, ui.FillBox)
	}
}

func (l *lantern) drawLight(p *ui.Painter, r ui.Rect) {
	f, height := l.prepare()
	if f.lit == 0 {
		return
	}
	z := l.size
	box := ui.Rect{X: r.X + px(z.Pad), Y: r.Y + px(z.H-z.Pad-height), W: px(z.Width()), H: px(height)}
	inside := ui.Rect{X: box.X, Y: r.Y + px(z.Pad), W: box.W, H: px(z.H - 2*z.Pad)}
	if !l.dims() {
		p.Clip(box, box.W/2, func() { p.Image(l.light, box, ui.FillBox) })
		return
	}
	p.Clip(inside, box.W/2, func() {
		dome(p, box, px(z.Dome(height)), func() { p.Image(l.light, box, ui.FillBox) })
	})
	if row := ui.Untrack(l.now); row.Note == "" || row.Warn != "" || !l.noteInside(height) {
		p.Fill(ui.Rect{X: box.X + box.W/2 - 15, Y: box.Y + 8, W: 30, H: 4}, bar, 2)
	}
}

// dome clips to a box whose top is half an ellipse, flatter than a circle when the light is low.
func dome(p *ui.Painter, box ui.Rect, high float32, fn func()) {
	if high >= box.W/2 {
		p.Clip(ui.Rect{X: box.X, Y: box.Y, W: box.W, H: box.H + box.W}, box.W/2, fn)
		return
	}
	const round = 0.5523 // of a quarter circle drawn as one curve
	rx, cx := box.W/2, box.X+box.W/2
	top, side := box.Y, box.Y+high
	path := new(ui.Path).MoveTo(box.X, box.Y+box.H).LineTo(box.X, side).
		CubeTo(box.X, side-high*round, cx-rx*round, top, cx, top).
		CubeTo(cx+rx*round, top, box.X+box.W, side-high*round, box.X+box.W, side).
		LineTo(box.X+box.W, box.Y+box.H).Close()
	p.ClipPath(path, fn)
}

// centred writes lines of text around the middle of a lantern, the first one's box at y.
func centred(p *ui.Painter, text string, look s.Attr, x, y, width float32, c s.Color) float32 {
	for part := range strings.SplitSeq(text, "\n") {
		t := p.ShapeText(part, look, width)
		p.Text(t, x-t.Width/2, y, c)
		y += t.Height
	}
	return y
}

var (
	levelLook = s.Of(s.Font(figures), s.FontSize(figure*0.72), s.FixedLineHeight(figure*0.58), s.SingleLine(true))
	nameLook  = s.Of(s.Font(words), s.FontSize(normal), s.FontWeight(s.Semibold), s.FixedLineHeight(normal*1.2), s.SingleLine(true))
	nameSmall = s.Of(s.Font(words), s.FontSize(small), s.FontWeight(s.Semibold), s.FixedLineHeight(small*1.2), s.SingleLine(true))
	noteLook  = s.Of(s.Font(words), s.FontSize(small), s.FontWeight(s.Semibold), s.FixedLineHeight(24), s.SingleLine(true))
	warnLook  = s.Of(s.Font(words), s.FontSize(small), s.FontWeight(650), s.FixedLineHeight(24), s.SingleLine(true))
	arrowLook = s.Of(s.Font(glyphs), s.FontSize(17), s.FixedLineHeight(17))
	iconLook  = s.Of(s.Font(glyphs), s.FontSize(24), s.FixedLineHeight(24), s.SingleLine(true))
	powerLook = s.Of(s.Font(glyphs), s.FontSize(icons-4), s.FixedLineHeight(icons-4), s.SingleLine(true))
)

func (l *lantern) drawWords(p *ui.Painter, r ui.Rect) {
	z, row, f := l.size, ui.Untrack(l.now), l.shown()
	live := ui.Untrack(l.a.live)
	middle, foot := r.X+r.W/2, r.Y+r.H

	main := cream
	if row.Dead {
		main = soft
	}
	centred(p, row.Text, levelLook, middle, r.Y+15, r.W, main)
	l.drawName(p, r, row, main, live)

	if !row.Dead && !row.On && row.Dims {
		const dot, gap = 9, 7
		n := min(len(row.Glow), mostLights)
		x := middle - float32(n*dot+(n-1)*gap)/2
		for _, light := range f.all()[:n] {
			p.Fill(ui.Rect{X: x, Y: foot - px(z.Pad+z.Base), W: dot, H: dot}, paint(light.Color), dot/2.0)
			x += dot + gap
		}
	}

	switch {
	case row.Warn != "" && live:
		text := l.breaks(row.Warn)
		high := float32(8 + 24*(1+strings.Count(text, "\n")))
		box := ui.Rect{X: r.X + 3, Y: r.Y + px(z.Cap+4), W: r.W - 6, H: high}
		p.Fill(ui.Rect{X: box.X - 2, Y: box.Y - 2, W: box.W + 4, H: box.H + 4}, night, 18)
		p.Fill(box, alarm, 16)
		centred(p, text, warnLook, middle, box.Y+4, box.W, ink)
	case row.Note != "" && row.Dims:
		text, height, c := l.breaks(row.Note), l.height(f.level), cream
		lines := 1 + strings.Count(text, "\n")
		bottom := z.Pad + z.Base
		switch {
		case f.lit < 0.5:
		case l.noteInside(height):
			bottom, c = z.Pad+height-34, dark
			if lines > 1 {
				bottom -= 24
			}
		default:
			bottom = z.Pad + height + 6
		}
		centred(p, text, noteLook, middle, foot-px(bottom)-float32(24*lines), r.W, c)
	}

	power := cream
	switch {
	case row.Dead:
		power = soft.Alpha(0.6)
	case row.On:
		power = dark
	}
	high := px(z.Pad + z.Base)
	if !row.Dims {
		high = r.W
	}
	centred(p, iconPower, powerLook, middle, foot-high/2-(icons-4)/2, r.W, power)
}

func (l *lantern) drawName(p *ui.Painter, r ui.Rect, row view.Row, c s.Color, live bool) {
	opens := row.Dims && row.Opens != "" && live
	if glyph := look.Icons[row.Icon]; glyph != "" {
		x := r.X + r.W/2
		if opens {
			x -= 4
			p.Text(p.ShapeText(iconGo, arrowLook, 0), x+10, r.Y+45, faint)
		}
		centred(p, glyph, iconLook, x, r.Y+41, r.W, c)
		return
	}
	style, room := nameLook, r.W-10
	if l.size.W < 90 {
		style, room = nameSmall, r.W-6
	}
	name := p.ShapeText(row.Name, style, room)
	x, y := r.X+(r.W-name.Width)/2, r.Y+43
	if opens {
		mark := p.ShapeText(iconGo, arrowLook, 0)
		// Without room for both, the name goes first. All of the cap is the button anyway.
		if more := mark.Width - 7; name.Width+more <= room {
			x -= more / 2
			p.Text(mark, x+name.Width-2, y+(name.Height-mark.Height)/2, faint)
		}
	}
	p.Text(name, x, y, c)
}

func (l *lantern) pointer(e ui.PointerEvent) {
	z, x, y := l.size, float64(e.X), float64(e.Y)
	switch e.Kind {
	case ui.PointerPress:
		row := l.now()
		if e.Button != 0 || row.Dead {
			return
		}
		l.down, l.moved, l.x, l.y, l.start = true, false, x, y, 0
		if row.On {
			l.start = float64(row.Level)
		}
		l.a.hold(l.key)
	case ui.PointerMove:
		if !l.down || !l.dims() {
			return
		}
		up := l.y - y
		switch {
		case l.moved:
			l.level(l.start + up/z.Travel()*100)
		case math.Abs(up) >= dimAfter:
			l.moved, l.y = true, y
		case math.Abs(x-l.x) > cancelAfter: // sideways is not a tap
			l.end()
		}
	case ui.PointerRelease:
		if l.down && !l.moved {
			switch up := z.H - l.y; {
			case !l.dims() && up < z.W, l.dims() && up < z.Pad+z.Base:
				l.down = false // the light rises by itself
				l.flip()
				l.a.release(l.key)
				return
			case l.dims():
				l.down = false
				l.level((up - z.Pad - z.Base) / z.Travel() * 100)
				l.a.release(l.key)
				return
			}
		}
		l.end()
	case ui.PointerCancel:
		l.end()
	}
}

func (l *lantern) end() {
	if l.down {
		l.down = false
		l.a.release(l.key)
	}
}

func (l *lantern) level(v float64) {
	l.a.drag(l.key, l.now().ID, home.Change{Settings: home.Settings{Level: new(int(clamp(math.Round(v), 1, 100)))}})
}

func (l *lantern) flip() {
	row := l.now()
	if row.On && row.Confirm {
		l.a.askPower(row.ID)
		return
	}
	l.a.drag(l.key, row.ID, switched(!row.On))
}

func (l *lantern) keys(e ui.KeyEvent) bool {
	if e.Mods != 0 {
		return false
	}
	by := map[ui.Key]int{ui.KeyUp: 5, ui.KeyRight: 5, ui.KeyDown: -5, ui.KeyLeft: -5}[e.Key]
	switch {
	case by != 0 && l.dims():
		row := l.now()
		from := 0
		if row.On {
			from = row.Level
		}
		l.level(float64(from + by))
		l.a.settle(l.key)
		return true
	case (e.Key == ui.KeyEnter || e.Key == ui.KeySpace) && !e.Repeat:
		l.flip()
		l.a.settle(l.key)
		return true
	}
	return false
}
