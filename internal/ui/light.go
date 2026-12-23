package ui

import (
	"math"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
	"github.com/saanuregh/hearth/internal/view"
)

const pinWide = 44.0

func (a *App) lightPage(z size, row string) {
	page := pick(a, func(v *view.View) view.LightPage { return v.Light[row] })
	a.orNotice(func() *view.Notice { return page().Notice }, func() {
		type shape struct {
			own          int
			field, strip bool
		}
		ui.DynamicOn(func() shape { p := page(); return shape{own(p), len(p.Field) > 0, len(p.Strip) > 0} }, func(is shape) {
			own := is.own
			lanterns := func() {
				for i := range own {
					a.lantern(lampKey(row, i), z.Small, nth(func() []view.Row { return page().Lamps }, i))
				}
			}
			ui.Row().Style(s.Gap(px(z.Small.Gap)), s.Align(s.Start)).Children(func() {
				if own > 0 {
					ui.Row().Style(s.Gap(px(z.Small.Gap)), s.NoShrink(own < 4), s.Overflow(s.ScrollX)).Children(lanterns)
				}
				if is.field {
					wide := max(80, inner-float64(own)*(z.Small.W+z.Small.Gap))
					high := z.Field
					if own > 0 {
						high = z.Small.H
					}
					a.palette("Colour", row, page, wide, high, 43, false)
				}
			})
			if is.strip {
				line("White", func() { a.palette("White, warm to cool", row, page, inner-label, pill, 26, true) })
			}
			line(func() string {
				if off := page().FadeOff; off != "" {
					return "Off " + off
				}
				return "Fade out"
			}, func() { a.fadeButtons(row, page) })
		})
	})
}

func (a *App) fadeButtons(row string, page func() view.LightPage) {
	minutes := []int{15, 30, 60}
	dark := func() bool {
		return !slices.ContainsFunc(page().Lamps, func(l view.Row) bool { return l.On && !l.Dead })
	}
	options(derive(func() (out []option) {
		for _, m := range minutes {
			o := option{Name: strconv.Itoa(m) + " min", On: page().FadeMinutes == m && page().FadeOff != ""}
			if o.On {
				o.Name = "Stop"
			}
			o.Off = !o.On && dark() // a fade can always be stopped
			out = append(out, o)
		}
		return out
	}), func(i int) {
		m := minutes[i]
		if p := page(); p.FadeOff != "" && p.FadeMinutes == m {
			m = 0
		}
		a.press(row, home.Change{FadeOut: new(m)})
	}, s.Basis(0)) // all as wide, so that "Stop" moves none
}

// own is how many lanterns a page has. A single lamp has its lantern below already, unless no row shows it.
func own(p view.LightPage) int {
	if len(p.Lamps) > 1 || p.Alone {
		return len(p.Lamps)
	}
	return 0
}

// lampOnPage is the key of a lamp's finger, the same for its lantern and the palettes, so that all show the same.
func (a *App) lampOnPage(row string, p view.LightPage, id string) string {
	if i := slices.IndexFunc(p.Lamps, func(l view.Row) bool { return l.ID == id }); i >= 0 && own(p) > 0 {
		return lampKey(row, i)
	}
	return a.rowKey(row)
}

// palette is the field of colours or the strip of whites. A letter moves its own lamp; a touch elsewhere moves all that
// are lit.
func (a *App) palette(name, row string, page func() view.LightPage, wide, high, round float64, white bool) {
	pins := derive(func() (out []view.Pin) {
		for _, p := range page().Pins {
			if c := a.held.Get()[a.lampOnPage(row, page(), p.ID)].Color; c != nil {
				p.Color, p.White, p.X = c.Seen().String(), c.White, c.Warmth
				if !c.White {
					p.X, p.Y = look.FieldPlace(c.RGB)
				}
			}
			if p.White == white {
				out = append(out, p)
			}
		}
		return out
	})
	type spot struct {
		view.Pin
		x, y float64
	}
	spots := func() (out []spot) {
		for _, p := range ui.Untrack(pins) {
			at := spot{Pin: p, x: clamp(p.X*wide, pinWide/2+4, wide-pinWide/2-4), y: high / 2}
			if !white {
				at.y = clamp(p.Y*high, pinWide/2+4, high-pinWide/2-4)
				at.x, at.y = inCorner(at.x, at.y, wide, high, round, pinWide/2+4)
			}
			// Two lamps of one colour stand side by side.
			for tries := 0; tries < len(out); tries++ {
				for _, o := range out {
					if math.Hypot(o.x-at.x, o.y-at.y) < 40 {
						if at.x > wide/2 {
							at.x -= 40
						} else {
							at.x += 40
						}
					}
				}
			}
			out = append(out, at)
		}
		return out
	}

	var moving []string // the lamps under the finger
	put := func(x, y float64) {
		c := home.Color{White: white}
		if x, y = clamp(x/wide, 0, 1), clamp(y/high, 0, 1); white {
			c.Warmth = math.Round(x*100) / 100
		} else {
			c.RGB = look.FieldColor(x, y)
		}
		for _, id := range moving {
			a.drag(a.lampOnPage(row, page(), id), id, home.Change{Settings: home.Settings{Color: &c}})
		}
	}
	lit := func() (ids []string) {
		var here []string
		takes := page().Field
		if white {
			takes = page().Strip
		}
		for _, l := range page().Lamps {
			if l.Dead || !slices.Contains(takes, l.ID) {
				continue
			}
			here = append(here, l.ID)
			if l.On {
				ids = append(ids, l.ID)
			}
		}
		if len(ids) == 0 {
			return here
		}
		return ids
	}

	drop := func() {
		for _, id := range moving {
			a.release(a.lampOnPage(row, page(), id))
		}
		moving = nil
	}
	a.onClose(drop)

	var picture *ui.Bitmap
	var el ui.Element
	touch := ui.Box().Ref(&el).Style(s.Width(px(wide)), s.Height(px(high)), s.Radius(px(round)), s.NoShrink(true), s.Cursor(s.CursorCrosshair)).
		Focusable().Role(ui.RoleSlider).Label(name).
		Value(func() string {
			var said []string
			for _, p := range pins() {
				if white {
					said = append(said, p.Letter+" "+percent(int(math.Round(p.X*100)))+" cool")
				} else {
					said = append(said, p.Letter+" "+p.Color)
				}
			}
			return strings.Join(said, ", ")
		}).
		Draw(func(p *ui.Painter, r ui.Rect) {
			if picture == nil {
				if white {
					picture = ui.NewBitmap(look.Whites(wide, high, 1))
				} else {
					picture = ui.NewBitmap(look.Field(wide, high, 1))
				}
			}
			p.Clip(r, px(round), func() { p.Image(picture, r, ui.FillBox) })
			for _, at := range spots() {
				c, err := look.ParseRGB(at.Color)
				if err != nil {
					continue
				}
				pin := ui.Rect{X: r.X + px(at.x-pinWide/2), Y: r.Y + px(at.y-pinWide/2), W: pinWide, H: pinWide}
				p.Fill(ui.Rect{X: pin.X - 1.5, Y: pin.Y - 1.5, W: pinWide + 3, H: pinWide + 3}, s.RGBA(0, 0, 0, 0.45), pinWide)
				p.Fill(pin, s.RGB(255, 255, 255), pinWide/2)
				p.Fill(ui.Rect{X: pin.X + 3, Y: pin.Y + 3, W: pinWide - 6, H: pinWide - 6}, paint(c), pinWide/2)
				t := p.ShapeText(at.Letter, s.Of(s.Font(words), s.FontSize(small), s.FontWeight(s.Bold), s.FixedLineHeight(small*1.2)), 0)
				p.Text(t, pin.X+(pinWide-t.Width)/2, pin.Y+(pinWide-t.Height)/2, dark)
			}
		}).
		OnPointer(func(e ui.PointerEvent) {
			x, y := float64(e.X), float64(e.Y)
			switch e.Kind {
			case ui.PointerPress:
				if e.Button != 0 {
					return
				}
				moving = lit()
				onPin := false
				for _, at := range spots() {
					if math.Hypot(at.x-x, at.y-y) <= pinWide/2 {
						moving, onPin = []string{at.ID}, true
					}
				}
				for _, id := range moving {
					a.hold(a.lampOnPage(row, page(), id))
				}
				if !onPin {
					put(x, y)
				}
			case ui.PointerMove:
				if len(moving) > 0 {
					put(x, y)
				}
			case ui.PointerRelease, ui.PointerCancel:
				drop()
			}
		}).
		OnKey(func(e ui.KeyEvent) bool {
			by, ok := map[ui.Key][2]float64{ui.KeyRight: {0.05, 0}, ui.KeyLeft: {-0.05, 0}, ui.KeyDown: {0, 0.05}, ui.KeyUp: {0, -0.05}}[e.Key]
			if !ok || e.Mods != 0 {
				return false
			}
			at := map[string]view.Pin{}
			for _, p := range pins() {
				at[p.ID] = p
			}
			for _, id := range lit() { // each from its own place, so that two colours stay two
				p, known := at[id]
				if !known {
					p.X, p.Y = 0.5, 0.5
				}
				moving = []string{id}
				put((p.X+by[0])*wide, (p.Y+by[1])*high)
				a.settle(a.lampOnPage(row, page(), id))
			}
			moving = nil
			return true
		})
	if white {
		touch.DragAxis(s.Horizontal) // the field follows a finger both ways, which is what no axis means
	}
	ui.Effect(func() {
		pins()
		el.Repaint()
	})
}

// inCorner moves the middle of a pin that would stick out of a round corner.
func inCorner(x, y, wide, high, round, pin float64) (float64, float64) {
	cx, cy := clamp(x, round, wide-round), clamp(y, round, high-round)
	room, far := round-pin, math.Hypot(x-cx, y-cy)
	if far <= room {
		return x, y
	}
	return cx + (x-cx)*room/far, cy + (y-cy)*room/far
}

// lampKey is the key of the finger on a lantern of the page of a row.
func lampKey(row string, i int) string { return "lamp " + row + " " + strconv.Itoa(i) }

// rowKey is the key of the finger on a lantern of the first screen.
func (a *App) rowKey(id string) string {
	for i, r := range a.view.Get().Rows {
		if r.ID == id {
			return "row " + strconv.Itoa(i)
		}
	}
	return id
}
