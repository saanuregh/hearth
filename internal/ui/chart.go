package ui

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
	"github.com/saanuregh/hearth/internal/view"
)

const chartPage = "chart"

// chartState is which chart the user wants, the last one that came, and where a finger is on it.
type chartState struct {
	name, from string // from is a day in it; "" follows the clock
	span       home.Span

	shown  *ui.Signal[*view.Chart]
	failed *ui.Signal[bool]
	late   *ui.Signal[bool] // the first answer takes its time
	inTime func()           // stops the timer that says so
	called string           // what was touched to open it
	touch  *ui.Signal[int]  // the moment that is read; -1 is none
	asked  int              // counts the questions, so that a late answer to an old one is dropped
}

func newChartState() chartState {
	return chartState{shown: ui.NewSignal[*view.Chart](nil), failed: ui.NewSignal(false), late: ui.NewSignal(false), touch: ui.NewSignal(-1)}
}

// title is the name of the chart. Until it comes, and only if that takes a while, it is the name of what was touched.
func (c *chartState) title() string {
	if got := c.shown.Get(); got != nil {
		return got.Title
	}
	if c.late.Get() || c.failed.Get() {
		return c.called
	}
	return ""
}

// touched is the moment that a finger reads; false is none.
func (c *chartState) touched() (view.Moment, bool) {
	all, i := or(c.shown.Get()).Moments, c.touch.Get()
	if i < 0 || len(all) == 0 {
		return view.Moment{}, false
	}
	return all[min(i, len(all)-1)], true
}

// openChart shows a fact, such as "purifier.pm25". From one chart to the next the old one stays until the new one is there.
func (a *App) openChart(name, called string, span home.Span) {
	c := &a.pages.chart
	if a.place.Peek().page != chartPage {
		c.shown.Set(nil)
		c.from = ""
		a.awaitChart()
	}
	c.name, c.called, c.span = name, called, span
	a.open(place{page: chartPage, row: name, from: a.behind()})
	a.fetchChart()
}

// awaitChart says after a moment that the first answer takes its time.
func (a *App) awaitChart() {
	c := &a.pages.chart
	c.failed.Set(false)
	c.late.Set(false)
	if c.inTime != nil {
		c.inTime()
	}
	c.inTime = a.c.After(settingAfter, func() { c.late.Set(true) })
}

// turnChart changes the span or the time of the open chart.
func (a *App) turnChart(span home.Span, from string) {
	a.pages.chart.span, a.pages.chart.from = span, from
	a.fetchChart()
}

// fetchChart loads the open chart now and each minute.
func (a *App) fetchChart() {
	c := &a.pages.chart
	if a.place.Peek().page != chartPage {
		return
	}
	c.asked++
	mine := c.asked
	a.host.Chart(c.name, c.span, c.from, func(got *view.Chart, err error) {
		a.c.Post(func() {
			if mine != c.asked {
				return
			}
			c.failed.Set(err != nil)
			if err == nil {
				if before := c.shown.Peek(); before == nil || before.Name != got.Name || before.Span != got.Span || before.From != got.From {
					c.touch.Set(-1)
				}
				if c.shown.Set(got); got.Later == "" { // it holds the present, and goes on with it after midnight
					c.from = ""
				}
			}
		})
	})
	a.again(a.fetchChart)
}

func (a *App) chartBody(z size) {
	c := &a.pages.chart
	shown := func() view.Chart { return or(c.shown.Get()) }
	ready := func() bool { return c.shown.Get() != nil }
	ui.Show(func() bool { return !ready() && c.failed.Get() }, func() {
		notice("No answer", "The chart did not come. Hearth asks again in a minute.", func() {
			mainButton("Try again", func() {
				a.awaitChart()
				a.fetchChart()
			})
		})
	})
	ui.Show(func() bool { return !ready() && !c.failed.Get() && c.late.Get() }, func() {
		say("Loading", normal, s.Regular, soft).Style(s.Margin(24, 0, 0, 0))
	})
	ui.Show(ready, func() {
		read := func() view.Moment {
			if m, ok := c.touched(); ok {
				return m
			}
			return view.Moment{Figure: shown().Figure, When: shown().Of, Before: shown().More}
		}
		text := func(part func(view.Moment) string) func() string {
			return func() string { return part(read()) }
		}
		ui.Row().Style(s.Height(62), s.Align(s.End), s.Justify(s.SpaceBetween), s.NoShrink(true)).Children(func() {
			// A long comparison beside it takes room from the figure.
			figure := text(func(m view.Moment) string { return m.Figure })
			beside := text(func(m view.Moment) string { return m.Before })
			figureText(figure, 60).Style(s.NoShrink(true), sizing(func() float64 {
				if len(figure())*14+int(look.TextWidth(beside(), small)) > 240 {
					return 40
				}
				return 60
			}))
			ui.Column().Style(s.Align(s.End), s.NoShrink(true)).Children(func() {
				say(text(func(m view.Moment) string { return m.When }), small, s.Medium, cream).Style(s.Height(20))
				say(text(func(m view.Moment) string { return m.Before }), small, s.Regular, soft).Style(s.Height(20))
			})
		})
		a.chartPicture(z, shown)
		a.chartTurns(shown)
		ui.Row().Style(s.Margin(2, 0, 0, 0), s.NoShrink(true)).Children(func() { a.chartSpans(shown) })
		ui.Box().Style(s.Height(4), s.NoShrink(true))
		each(func() []view.ChartRow { return shown().Rows }, func(_ int, row func() view.ChartRow) { a.chartRow(row) })
	})
}

// chartPicture is the chart with the ends of its axis and the words below it.
func (a *App) chartPicture(z size, shown func() view.Chart) {
	const ends, wide = 44.0, inner - 44.0
	high := 138.0
	switch {
	case z.Wide:
		high = 230
	case z.Folds && z.H < 700:
		high -= rowHigh // for one row more below it
	}
	touch := a.pages.chart.touch
	at := func(x float32) {
		if c := shown(); len(c.Moments) > 0 && c.Parts > 0 {
			touch.Set(min(int(clamp(float64(x)/wide, 0, 0.9999)*float64(c.Parts)), len(c.Moments)-1))
		}
	}
	leave := func() { touch.Set(-1) }
	var el ui.Element
	down := false
	ui.Row().Style(s.Height(px(high)), s.Margin(18, 0, 0, 0), s.NoShrink(true)).Children(func() {
		ui.Box().Ref(&el).Style(s.Width(wide), s.Height(px(high)), s.NoShrink(true)).
			Focusable().Role(ui.RoleSlider).Label("Chart").
			Value(func() string {
				if m, ok := a.pages.chart.touched(); ok {
					return m.When + ", " + m.Figure
				}
				return shown().Period + ", " + shown().Figure
			}).
			DragAxis(s.Horizontal).
			OnPointer(func(e ui.PointerEvent) {
				switch e.Kind {
				case ui.PointerPress:
					down = e.Button == 0
					fallthrough
				case ui.PointerMove:
					if down {
						at(e.X)
					}
				case ui.PointerRelease, ui.PointerCancel:
					down = false
					leave()
				}
			}).
			OnPointerMove(func(x, _ float32) { at(x) }).
			OnHover(func(in bool) {
				if !in && !down {
					leave()
				}
			}).
			OnFocus(func(in bool) {
				if !in {
					leave()
				}
			}).
			OnKey(func(e ui.KeyEvent) bool {
				by := map[ui.Key]int{ui.KeyLeft: -1, ui.KeyRight: 1}[e.Key]
				last := len(shown().Moments) - 1
				if by == 0 || e.Mods != 0 || last < 0 {
					return false
				}
				i := touch.Peek()
				if i < 0 {
					i = last + 1
				}
				touch.Set(min(max(0, i+by), last))
				return true
			}).
			Draw(func(p *ui.Painter, r ui.Rect) {
				if c := a.pages.chart.shown.Peek(); c != nil {
					drawChart(p, r, c, touch.Peek())
				}
			}).Children(func() {
			ui.Show(func() bool { return shown().Notice != nil }, func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.Center)).Children(func() {
					say(func() string { return or(shown().Notice).Title }, normal, s.Medium, soft)
				})
			})
		})
		ui.Column().Style(s.Width(ends), s.Height(px(high)), s.Justify(s.SpaceBetween), s.Align(s.End)).Children(func() {
			for _, text := range []func() string{func() string { return shown().High }, func() string { return shown().Low }} {
				say(text, small, s.Regular, soft).Style(s.FixedLineHeight(small))
			}
		})
	})
	ui.Effect(func() {
		a.pages.chart.shown.Get()
		touch.Get()
		el.Repaint()
	})
	const cell = 80.0 // each word stands in the middle of one, and the first may begin before the chart
	ui.Box().Style(s.Height(24), s.Width(wide+cell), s.Margin(0, 0, 0, -cell/2), s.NoShrink(true)).Children(func() {
		each(func() []view.Tick { return shown().Marks }, func(_ int, m func() view.Tick) {
			left := func() s.Length {
				half := look.TextWidth(m().Text, small) / 2
				return s.Px(px(max(half, m().At*wide)))
			}
			ui.Row().Style(s.Position(s.Absolute), s.Top(4), s.Left(left), s.Width(cell), s.Justify(s.Center)).
				Children(func() { say(func() string { return m().Text }, small, s.Regular, soft) })
		})
	})
}

// chartTurns names the time that is shown, and goes to the one before and after.
func (a *App) chartTurns(shown func() view.Chart) {
	failed := a.pages.chart.failed
	ui.Row().Style(s.Height(rowHigh), s.Margin(2, -10, 0, 0), s.NoShrink(true)).Children(func() {
		say(func() string {
			if failed.Get() {
				return "No answer"
			}
			return shown().Period
		}, normal, s.Medium, cream).Style(s.Grow(1), tinted(failed.Get, alarm))
		turn := func(name, glyph string, to func() string) {
			none := func() bool { return to() == "" }
			button(name, func() { a.turnChart(shown().Span, to()) }).Disabled(none).
				Style(s.Width(hit), s.Height(rowHigh), s.Justify(s.Center), s.NoShrink(true)).
				Children(func() { icon(glyph, 26, soft).Style(tinted(none, dead)) })
		}
		turn("Earlier", iconBack, func() string { return shown().Earlier })
		turn("Later", iconGo, func() string { return shown().Later })
	})
}

func (a *App) chartSpans(shown func() view.Chart) {
	spans := []home.Span{home.SpanDay, home.SpanWeek, home.SpanMonth, home.SpanYear}
	names := []string{"Day", "Week", "Month", "Year"}
	options(func() []option {
		out := make([]option, len(spans))
		for i, span := range spans {
			out[i] = option{Name: names[i], On: shown().Span == span}
		}
		return out
	}, func(i int) {
		from := shown().From
		if shown().Later == "" { // what holds the present stays with it
			from = ""
		}
		a.turnChart(spans[i], from)
	})
}

func (a *App) chartRow(row func() view.ChartRow) {
	words := func() {
		// The same faint line that stands for it in the chart.
		ui.Box().Style(s.Width(14), s.Height(2), s.Radius(1), s.Background(soft), s.NoShrink(true)).Hidden(func() bool { return !row().Past })
		cut(func() string { return row().Left }, small, s.Regular, soft).Style(s.Grow(1))
		say(func() string { return row().Right }, normal, s.Medium, cream).Style(s.NoShrink(true))
	}
	ui.DynamicOn(func() bool { return row().Opens != "" }, func(opens bool) {
		look := s.Of(s.Height(rowHigh), s.Width(s.Fill), s.Gap(10), s.NoShrink(true))
		if !opens {
			ui.Row().Style(look).Children(words)
			return
		}
		button(func() string { return row().Left + ", " + row().Right + ", chart" }, func() { a.follow(row().Opens, row().Left) }).Style(look).Children(func() {
			words()
			arrow().Style(s.Margin(0, -7, 0, -11))
		})
	})
}

// again runs something a minute from now, unless another page opens first or it is asked for again.
func (a *App) again(load func()) {
	if a.reload != nil {
		a.reload()
	}
	a.reload = a.c.After(time.Minute, load)
}

// drawChart paints one of the four shapes, and the place of a finger.
func drawChart(p *ui.Painter, r ui.Rect, c *view.Chart, touch int) {
	touch = min(touch, len(c.Moments)-1)
	switch c.Shape {
	case view.ShapeLine:
		drawLine(p, r, c, touch)
	case view.ShapeBars:
		drawBars(p, r, c, touch)
		return // the bar itself lights up
	case view.ShapeStrip:
		drawStrip(p, r, c)
	case view.ShapeLamp:
		drawLamp(p, r, c)
	}
	if touch >= 0 {
		x := r.X + r.W*(float32(touch)+0.5)/float32(c.Parts)
		p.Line(x, r.Y, x, r.Y+r.H, 1.5, soft)
	}
}

// edge keeps a line inside of its box.
const edge = 4

func drawLine(p *ui.Painter, r ui.Rect, c *view.Chart, touch int) {
	x := func(i int) float32 { return r.X + r.W*(float32(i)+0.5)/float32(c.Parts) }
	y := func(v float64) float32 { return r.Y + r.H - edge - px(v)*(r.H-2*edge) }
	nan := float32(math.NaN())
	stroke := func(values []*float64, wide float32, color s.Color) {
		var line [][2]float32
		for i, v := range values {
			if v == nil || i >= c.Parts {
				line = append(line, [2]float32{nan, nan})
				continue
			}
			line = append(line, [2]float32{x(i), y(*v)})
		}
		p.StrokePolyline(line, wide, color)
	}
	// Each stretch without a gap has an area of its own.
	stretches(c.Values, func(from, to int) {
		area := new(ui.Path)
		if len(c.Lows) > 0 {
			area.MoveTo(x(from), y(*c.Highs[from]))
			for i := from + 1; i < to; i++ {
				area.LineTo(x(i), y(*c.Highs[i]))
			}
			for i := to - 1; i >= from; i-- {
				area.LineTo(x(i), y(*c.Lows[i]))
			}
			p.FillPath(area.Close(), cream.Alpha(0.16))
			return
		}
		area.MoveTo(x(from), r.Y+r.H)
		for i := from; i < to; i++ {
			area.LineTo(x(i), y(*c.Values[i]))
		}
		area.LineTo(x(to-1), r.Y+r.H).Close()
		p.Clip(r, 0, func() {
			p.FillPathGradient(area, ui.LinearGradient{Angle: 180, From: cream.Alpha(0.2), To: cream.Alpha(0)})
		})
	})
	stroke(c.Before, 1.5, pale)
	stroke(c.Values, 2.5, cream)
	dot := func(i int, half float32) {
		if i >= 0 && i < len(c.Values) && c.Values[i] != nil {
			p.Fill(ui.Rect{X: x(i) - half, Y: y(*c.Values[i]) - half, W: 2 * half, H: 2 * half}, cream, half)
		}
	}
	if c.Later == "" {
		dot(len(c.Moments)-1, 4.5)
	}
	dot(touch, 6)
}

// stretches finds the parts of a line without a gap.
func stretches(values []*float64, do func(from, to int)) {
	from := -1
	for i := range len(values) + 1 {
		known := i < len(values) && values[i] != nil
		switch {
		case known && from < 0:
			from = i
		case !known && from >= 0:
			do(from, i)
			from = -1
		}
	}
}

const mostMarked = 12 // more marks of the span before would look like dust

func drawBars(p *ui.Painter, r ui.Rect, c *view.Chart, touch int) {
	wide := r.W / float32(c.Parts)
	gap := min(4, wide*0.3)
	if touch < 0 && c.Later == "" {
		touch = len(c.Moments) - 1
	}
	for i := range c.Parts {
		x := r.X + wide*float32(i) + gap/2
		if i < len(c.Values) && c.Values[i] != nil {
			high := max(2, px(*c.Values[i])*(r.H-edge))
			color := pale
			if i == touch {
				color = cream
			}
			p.Fill(ui.Rect{X: x, Y: r.Y + r.H - high, W: wide - gap, H: high}, color, min(5, (wide-gap)/2, high/2))
		}
		if c.Parts <= mostMarked && i < len(c.Before) && c.Before[i] != nil {
			color := soft
			if i < len(c.Values) && c.Values[i] != nil && *c.Values[i] > *c.Before[i] {
				color = night.Alpha(0.6) // it lies on the bar
			}
			p.Fill(ui.Rect{X: x, Y: r.Y + r.H - px(*c.Before[i])*(r.H-edge) - 1, W: wide - gap, H: 2}, color, 1)
		}
	}
}

func drawStrip(p *ui.Painter, r ui.Rect, c *view.Chart) {
	const high, below = 56, 14
	top := r.Y + (r.H-high)/2
	place := func(b view.Block, y, h, least float32) ui.Rect {
		return ui.Rect{X: r.X + r.W*px(b.From), Y: y, W: max(least, r.W*px(b.To-b.From)), H: h}
	}
	known, now := joined(c.Blocks), float64(len(c.Moments))/float64(max(1, c.Parts))
	for _, b := range known {
		p.Fill(place(b, top, high, 1), quiet, 6)
	}
	// Dots where Hearth did not hear from it, which is not the same as off.
	from := 0.0
	for _, b := range append(known, view.Block{From: now, To: now}) {
		for x := r.X + r.W*px(from) + 4; x+3 < r.X+r.W*px(b.From); x += 8 {
			p.Fill(ui.Rect{X: x, Y: top + high/2 - 1.5, W: 3, H: 3}, soft, 1.5)
		}
		from = b.To
	}
	for _, b := range c.Blocks {
		if b.Level > 0 {
			p.Fill(place(b, top, high, 3), cream, 3)
		}
	}
	for _, b := range c.Past {
		if b.Level > 0 {
			p.Fill(place(b, top+high+10, below, 2), pale, 2)
		}
	}
}

// joined are the times in which something is known, on or off.
func joined(all []view.Block) (out []view.Block) {
	for _, b := range all {
		if n := len(out) - 1; n >= 0 && b.From <= out[n].To {
			out[n].To = b.To
			continue
		}
		out = append(out, b)
	}
	return out
}

func drawLamp(p *ui.Painter, r ui.Rect, c *view.Chart) {
	for _, b := range joined(c.Blocks) {
		p.Fill(ui.Rect{X: r.X + r.W*px(b.From), Y: r.Y + r.H - 3, W: r.W * px(b.To-b.From), H: 3}, s.RGBA(255, 255, 255, 0.2), 1)
	}
	line := func(b view.Block) float32 { return r.Y + r.H - px(b.Level)*(r.H-edge) }
	for _, b := range c.Blocks {
		if b.Level > 0 {
			p.Fill(ui.Rect{X: r.X + r.W*px(b.From), Y: line(b), W: max(2, r.W*px(b.To-b.From)), H: r.Y + r.H - line(b)}, s.Hex(b.Color).Alpha(0.9), 1)
		}
	}
}
