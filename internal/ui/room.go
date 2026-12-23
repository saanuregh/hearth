package ui

import (
	"math"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
	"github.com/saanuregh/hearth/internal/view"
)

func (a *App) roomPage(size) {
	room := pick(a, func(v *view.View) view.Room { return v.Room })
	each(func() []view.Graph { return room().Graphs }, a.graph)
	ui.Show(func() bool { return len(room().Graphs) > 0 }, a.hours)
	each(func() []view.RoomThing { return room().Things }, a.roomThing)
	ui.Show(func() bool { return len(room().Graphs)+len(room().Things) == 0 }, func() {
		notice("Nothing here yet", "Sensors and devices that are neither lamp nor plug show here.")
	})
}

func (a *App) graph(i int, g func() view.Graph) {
	const high, end, line = 88.0, 44.0, inner - step - 44 - 8
	opens := func() bool { return g().Opens != "" }
	button(func() string { return g().Name + ", " + g().Value }, func() { a.follow(g().Opens, g().Name) }).Disabled(func() bool { return !opens() }).
		Style(s.Height(px(high)), s.Width(s.Fill), s.NoShrink(true)).Children(func() {
		ui.Column().Style(s.Width(step), s.NoShrink(true)).Children(func() {
			figureText(func() string { return g().Value }, figure).Style(s.Margin(0, 0, 9, -2), tinted(func() bool { return g().Alarm }, alarm))
			ui.Row().Children(func() {
				say(func() string { return g().Name }, small, s.Regular, soft)
				arrow().Hidden(func() bool { return !opens() })
			})
		})
		graph := func(h *view.History) (l view.GraphLine) {
			if h != nil && i < len(h.Lines) {
				l = h.Lines[i]
			}
			return l
		}
		var el ui.Element
		ui.Box().Ref(&el).Style(s.Width(line), s.Height(px(high-16)), s.Justify(s.Center)).Draw(func(p *ui.Painter, r ui.Rect) {
			drawGraph(p, r, graph(a.pages.history.Peek()).Points)
		}).Children(func() {
			ui.Show(func() bool { return a.pages.noGraph.Get() && a.pages.history.Get() == nil }, func() { say("No answer", small, s.Regular, soft) })
		})
		ui.Effect(func() {
			a.pages.history.Get()
			el.Repaint()
		})
		ends := func(of func(view.GraphLine) string) func() string {
			return func() string { return of(graph(a.pages.history.Get())) }
		}
		ui.Column().Style(s.Width(end+8), s.Height(px(high-18)), s.Justify(s.SpaceBetween), s.Align(s.End)).Children(func() {
			for _, text := range []func() string{ends(func(l view.GraphLine) string { return l.High }), ends(func(l view.GraphLine) string { return l.Low })} {
				say(text, small, s.Regular, soft).Style(s.FixedLineHeight(small))
			}
		})
	})
}

// drawGraph draws a day as a line with a fading area below it. A gap stays empty.
func drawGraph(p *ui.Painter, r ui.Rect, points []*float64) {
	if len(points) == 0 {
		return
	}
	const edge, dot = 5, 4.5
	place := func(i int, v float64) (x, y float32) {
		return r.X + (r.W-dot)*float32(i)/float32(len(points)-1), r.Y + r.H - edge - px(v)*(r.H-2*edge)
	}
	area := ui.LinearGradient{Angle: 180, From: cream.Alpha(0.22), To: cream.Alpha(0)}
	nan := float32(math.NaN())
	var stroke [][2]float32
	var under *ui.Path
	var lastX float32
	end := func() {
		if under != nil {
			under.LineTo(lastX, r.Y+r.H).Close()
			// The gradient runs over the whole height, not only over this part's.
			p.Clip(r, 0, func() { p.FillPathGradient(under, area) })
			under = nil
			stroke = append(stroke, [2]float32{nan, nan})
		}
	}
	for i, v := range points {
		if v == nil {
			end()
			continue
		}
		x, y := place(i, *v)
		if under == nil {
			under = new(ui.Path).MoveTo(x, r.Y+r.H)
		}
		under.LineTo(x, y)
		stroke = append(stroke, [2]float32{x, y})
		lastX = x
	}
	end()
	p.StrokePolyline(stroke, 2.5, cream)
	if last := points[len(points)-1]; last != nil {
		x, y := place(len(points)-1, *last)
		p.Fill(ui.Rect{X: x - dot, Y: y - dot, W: 2 * dot, H: 2 * dot}, cream, dot)
	}
}

func (a *App) hours() {
	marks := func() []view.Mark { return or(a.pages.history.Get()).Marks }
	ui.Row().Style(s.Height(22), s.Padding(0, 52, 0, step), s.Justify(s.SpaceBetween), s.NoShrink(true)).Children(func() {
		each(marks, func(_ int, m func() view.Mark) { say(func() string { return m().Text }, small, s.Regular, soft) })
	})
	since := func() string { return or(a.pages.history.Get()).Since }
	ui.Show(func() bool { return since() != "" }, func() {
		say(func() string { return "Kept " + since() }, small, s.Regular, soft).Style(s.Padding(2, 0, 0, step))
	})
}

func (a *App) roomThing(i int, t func() view.RoomThing) {
	key := "room " + strconv.Itoa(i)
	warn := func() string {
		if w := t().Warn; w != "" {
			return w
		}
		return t().Text
	}
	trouble := func() bool { return t().Fault || t().Warn != "" }
	state := func() {
		icon(iconAlert, small+2, alarm).Hidden(func() bool { return !trouble() || t().Button && t().Dead }) // which has a larger one
		say(warn, small, s.Regular, soft).Style(tinted(trouble, alarm))
	}
	type shape struct{ button, dead, opens bool }
	ui.DynamicOn(func() shape { return shape{t().Button, t().Dead, t().Opens != ""} }, func(is shape) {
		if is.button {
			ui.Row().Style(s.Height(60), s.Margin(6, 0, 0, 0), s.NoShrink(true)).Children(func() {
				on := func() bool {
					if set := a.held.Get()[key]; set.On != nil {
						return *set.On
					}
					return t().On
				}
				if is.dead {
					sign(iconAlert, alarm, largeDisc)
				} else {
					a.disc(func() string { return t().Name }, largeDisc, 25, on, func() {
						a.drag(key, t().ID, switched(!on()))
						a.settle(key)
					})
				}
				cut(func() string { return t().Name }, normal, s.Semibold, cream).Style(s.Grow(1), s.Margin(0, 0, 0, 12))
				state()
			})
			return
		}
		words := func() {
			cut(func() string { return t().Name }, normal, s.Semibold, cream).Style(s.Grow(1))
			state()
		}
		if is.opens {
			button(func() string { return t().Name + ", " + warn() + ", chart" }, func() { a.follow(t().Opens, t().Name) }).
				Style(s.Height(rowHigh), s.Width(s.Fill), s.Gap(6), s.NoShrink(true)).Children(func() {
				words()
				arrow().Style(s.Margin(0, -7, 0, -7))
			})
			return
		}
		ui.Row().Style(s.Justify(s.SpaceBetween), s.Gap(6), s.Margin(12, 0, 8, 0), s.NoShrink(true)).Children(words)
		ui.Show(func() bool { return len(t().Choices) > 0 && !t().Dead }, func() {
			options(func() []option {
				out := make([]option, len(t().Choices))
				for i, c := range t().Choices {
					out[i] = option{Name: c.Name, On: c.On}
				}
				return out
			}, func(i int) {
				c := t().Choices[i]
				set := home.Settings{Mode: new(home.Mode(c.Mode))}
				if c.Mode == "" {
					set = home.Settings{On: new(false)}
				}
				a.press(t().ID, home.Change{Settings: set})
			})
		})
	})
}

// The two sizes of a round switch.
const (
	smallDisc = 38.0
	largeDisc = 50.0
)

var discLight = func() func(wide float64) *ui.Bitmap {
	made := map[float64]*ui.Bitmap{}
	return func(wide float64) *ui.Bitmap {
		if made[wide] == nil {
			made[wide] = ui.NewBitmap(look.Lamp(wide, wide, []look.Light{{Color: look.Bulb, Share: 1}}, knobLevel, math.Inf(1), 2))
		}
		return made[wide]
	}
}()

// disc is a round switch. It takes touches a little around what it draws where wide is less than a finger needs.
func (a *App) disc(name func() string, wide, points float64, on func() bool, act func()) {
	picture := discLight(wide)
	around := px(max(0, rowHigh-wide) / 2)
	var el ui.Element
	button(name, act).Ref(&el).Role(ui.RoleSwitch).Checked(on).
		Style(s.Width(px(wide)+2*around), s.Height(px(wide)+2*around), s.Radius(px(wide/2)+around), s.Justify(s.Center), s.NoShrink(true), s.Hover(s.Opacity(0.88))).
		Draw(func(p *ui.Painter, r ui.Rect) {
			r = ui.Rect{X: r.X + around, Y: r.Y + around, W: r.W - 2*around, H: r.H - 2*around}
			if ui.Untrack(on) {
				p.Clip(r, r.W/2, func() { p.Image(picture, r, ui.FillBox) })
				return
			}
			p.Border(r, offLine, 1.5, r.W/2)
		}).Children(func() {
		icon(iconPower, points, cream).Style(tinted(on, dark))
	})
	ui.Effect(func() {
		on()
		el.Repaint()
	})
}
