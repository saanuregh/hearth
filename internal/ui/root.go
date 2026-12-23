package ui

import (
	"math"
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/look"
	"github.com/saanuregh/hearth/internal/view"
)

// ring is the room of the keyboard's ring around what stands at the top of a page.
const ring = 5

// quickStart is how long the hub may take to answer before the screens say that they are connecting.
const quickStart = 500 * time.Millisecond

// View is the whole window.
func (a *App) View() {
	a.c = ui.Current()
	a.c.SetThemes(theme(), theme())
	window := a.c.Size()
	first := window.Peek()
	a.size = ui.NewSignal(sizeOf(float64(first.Width), float64(first.Height), true))
	a.place = ui.NewSignal(place{page: homePage})
	a.foldLamps()
	type shape struct {
		ui.Size
		music bool
	}
	ui.Watch(func() shape {
		return shape{window.Get(), a.view.Get().Music != nil || a.view.Get().Run == ""} // most homes have it
	}, func(w, _ shape) {
		zoom := float64(ui.Untrack(a.c.Zoom)) // Size is in zoomed pixels
		z := sizeOf(math.Round(float64(w.Width)*zoom), math.Round(float64(w.Height)*zoom), w.music)
		a.size.Set(z)
		a.c.SetZoom(z.Zoom)
		if z.Wide && a.lamps.raised.Peek() {
			a.raise(false)
		}
	})

	a.clock.start(a)
	a.alone.start(a)
	a.shortcuts()
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Overflow(s.Clip), s.Background(night)).Children(func() {
		a.wall()
		slow := ui.NewSignal(false)
		a.c.After(quickStart, func() { slow.Set(true) })
		waiting := func() bool { return a.link.Get() == Starting && !slow.Get() }
		ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Invisible(waiting)).Children(func() { ui.DynamicOn(a.size.Get, a.screen) })
	})
	if a.mounted != nil {
		a.mounted()
	}
}

// screen places the parts for one size of the window.
func (a *App) screen(z size) {
	ui.DynamicOn(func() bool { return a.view.Get().Choose && a.live() }, func(choose bool) {
		if choose {
			ui.Column().Style(s.Position(s.Absolute), s.Left(px((z.W-column)/2)), s.Top(0), s.Width(column), s.Height(px(z.H))).Children(func() {
				a.head(func() string { return "Which screen?" }, z, nil)
				ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
					ui.Column().Style(s.Padding(0, pad, 4, pad), s.NoShrink(true)).Children(func() { a.screensPage(z) })
				})
			})
			return
		}
		a.blocks(z)
	})
}

// blocks places what one looks at and what one touches.
func (a *App) blocks(z size) {
	if !z.Wide {
		a.foldable(z)
		return
	}
	told := derive(func() view.Line { return a.told(true) }) // the page leaves the foot of its place to it
	ui.Box().Style(s.Position(s.Absolute), s.Left(px(z.X)), s.Top(0), s.Width(column), s.Height(func() s.Length {
		if told().Trouble {
			return s.Px(px(z.Page - rowHigh - 16))
		}
		return s.Px(px(z.Page))
	})).Children(func() { a.page(z, z.Page) })
	a.foot(z.X, told, func() float64 { return z.Page })
	a.touch(z)
}

// told is what an open page has to say at its foot, because it covers the first one, which has a line for it: that something
// was not done, or else trouble.
func (a *App) told(trouble bool) view.Line {
	here := a.place.Get()
	if here.page == homePage {
		return view.Line{}
	}
	if refused := a.notDone(); refused.Trouble {
		return refused
	}
	if l := or(a.view.Get().Lines[2]); trouble && l.Trouble && a.live() && !here.shows(l.Opens) {
		return l
	}
	return view.Line{}
}

// foot shows a line at the foot of a block while it tells of trouble.
func (a *App) foot(x float64, line func() view.Line, foot func() float64) {
	ui.Show(func() bool { return line().Trouble }, func() {
		ui.Box().Style(s.Position(s.Absolute), s.Left(px(x+pad)), s.Width(inner), s.Top(func() s.Length { return s.Offset(px(foot() - rowHigh - 8)) })).
			Children(func() { a.band(line, 0) })
	})
}

func (a *App) notDone() view.Line {
	if name := a.refused.Get(); name != "" && a.live() {
		return view.Line{Left: "Not done", Right: name, Trouble: true}
	}
	return view.Line{}
}

// page shows the open page, or the first one, in a part of the window that is so high.
func (a *App) page(z size, high float64) {
	ui.DynamicOn(a.place.Get, func(p place) {
		if p.page == homePage {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { a.first(z) })
			return
		}
		body, title := a.pageOf(p)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Box().Style(s.Height(px(z.PageTop)), s.NoShrink(true))
			title(z)
			scrolling(high-z.PageTop-z.Head).Style(s.Grow(1), s.MinHeight(0), s.Margin(-ring, 0, 0, 0)).Children(func() {
				covered := func() bool { return !z.Wide && a.refused.Get() != "" } // so that what the band covers can be scrolled out
				ui.Column().Style(s.Padding(ring, pad, 4, pad), s.NoShrink(true), s.When(covered, s.Padding(ring, pad, rowHigh+16, pad))).Children(func() {
					ui.DynamicOn(a.live, func(live bool) {
						if live {
							body(z)
						}
					})
				})
			})
		})
	})
}

// rows are the lamps. Without a connection nothing is known of them but what they are.
func (a *App) rows() []view.Row {
	all := a.view.Get().Rows
	if a.live() {
		return all
	}
	out := make([]view.Row, len(all))
	for i, r := range all {
		out[i] = view.Row{ID: r.ID, Name: r.Name, Icon: r.Icon, Dims: r.Dims, Dead: true, Text: "–"}
	}
	return out
}

// touch is what one touches: the music, the lamps and the moods.
func (a *App) touch(z size) ui.Element {
	return ui.Column().Style(s.Position(s.Absolute), s.Left(px(z.TouchX+pad)), s.Top(px(z.Touch)), s.Width(inner)).Children(func() {
		if z.Music {
			gone := func() bool { return a.place.Get().page == "light" && !z.Wide && z.Beside > z.Touch }
			ui.Row().Style(s.Height(px(z.Lamp-z.Touch)), s.Align(s.Start), s.NoShrink(true), s.Invisible(gone)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Height(hit)).Children(func() { a.player() })
			})
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Start)).Children(func() { a.lampsAndMoods(z) })
	})
}

func (a *App) lampsAndMoods(z size) {
	rows := derive(a.rows)
	type shape struct {
		n    int
		dims [3]bool // a row that begins to dim, such as after a new config, is another part
	}
	ui.DynamicOn(func() (out shape) {
		for i, r := range rows() {
			if i < len(out.dims) {
				out.n, out.dims[i] = i+1, r.Dims
			}
		}
		return out
	}, func(is shape) {
		lamp := z.Two
		if is.n > 2 {
			lamp = z.Three
		}
		ui.Row().Style(s.Gap(px(lamp.Gap)), s.NoShrink(true)).Children(func() {
			for i := range is.n {
				a.lantern("row "+strconv.Itoa(i), lamp, nth(rows, i))
			}
		})
		between := lamp.Gap
		if is.n > 2 {
			between += 2
		}
		// A long name may use most of the margin before it is cut.
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Margin(0, -14, 0, px(between))).Children(func() { a.moods(lamp, is.n > 2) })
	})
}

func (a *App) moods(lamp look.Lantern, three bool) {
	size, gap := normal, 9.0
	if three {
		size, gap = small, 7
	}
	look := s.Of(s.Height(px(lamp.H/4)), s.Width(s.Fill), s.MinWidth(0), s.Gap(px(gap)))
	a.eachMood(size, three, func(func() view.Mood) s.Attr { return look }, s.Of())
}

// eachMood makes one button per mood and for Off, with a small picture and the name.
func (a *App) eachMood(size float64, three bool, look func(mood func() view.Mood) s.Attr, name s.Attr) {
	list := derive(func() []view.Mood {
		v := a.view.Get()
		all := append([]view.Mood(nil), v.Moods...)
		if v.Off != nil {
			all = append(all, *v.Off)
		}
		return all
	})
	each(list, func(_ int, mood func() view.Mood) {
		on := func() bool { return mood().On && a.live() }
		button(func() string { return mood().Name }, func() { a.press(mood().ID, switched(!mood().Off)) }).
			Disabled(func() bool { return !a.live() }).Role(ui.RoleToggleButton).Checked(on).Style(look(mood)).Children(func() {
			a.miniature(mood, on, three)
			cut(func() string { return mood().Name }, size, s.Regular, soft).Style(tinted(on, cream), s.When(on, s.FontWeight(650)), name)
		})
	})
}

// miniature is a small copy of the lanterns as a mood makes them.
func (a *App) miniature(mood func() view.Mood, on func() bool, three bool) {
	const high, gap = 34.0, 3.0
	wide := 11.0
	if three {
		wide = 9
	}
	lamps := derive(func() []view.MoodLamp { return mood().Lamps })
	ui.DynamicOn(func() int { return len(lamps()) }, func(n int) {
		pictures := make([]*ui.Bitmap, n)
		var el ui.Element
		ui.Box().Ref(&el).Style(s.Width(px(max(0, float64(n)*(wide+gap)-gap))), s.Height(high), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
			all := ui.Untrack(lamps)
			for i := range min(n, len(all)) {
				glass := ui.Rect{X: r.X + px(float64(i)*(wide+gap)), Y: r.Y, W: px(wide), H: high}
				if !ui.Untrack(a.live) {
					p.Border(glass, dead, 2, px(wide/2))
					continue
				}
				p.Fill(glass, s.RGBA(255, 255, 255, 0.2), px(wide/2))
				if all[i].Level == 0 || len(all[i].Glow) == 0 {
					continue
				}
				level := float64(all[i].Level)
				tall := wide + (high-wide)*level/100
				if pictures[i] == nil {
					f := flameOf(view.Row{On: true, Dims: true, Level: all[i].Level, Glow: all[i].Glow})
					pictures[i] = ui.NewBitmap(faded(look.Lamp(wide, tall, f.all(), level/100, math.Inf(1), 4), ui.Untrack(on)))
				}
				box := ui.Rect{X: glass.X, Y: glass.Y + px(high-tall), W: glass.W, H: px(tall)}
				p.Clip(box, px(wide/2), func() { p.Image(pictures[i], box, ui.FillBox) })
			}
		}).AccessHidden(true)
		ui.Effect(func() {
			lamps()
			on()
			a.live()
			clear(pictures)
			el.Repaint()
		})
	})
}

// wall is the picture behind everything. It is painted anew a moment after the lamps settled, because it is large, but at
// once when the home appears or is lost. The light of the lamps goes with them when they fold: it is only in the upper one
// of two pictures.
func (a *App) wall() {
	const settled, most = 250 * time.Millisecond, 300_000.0 // pixels
	var lit, plain *ui.Bitmap                               // plain is nil where the lamps never fold
	layer := func(picture **ui.Bitmap) ui.Element {
		return ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
			if *picture != nil {
				p.Image(*picture, r, ui.FillBox)
			}
		})
	}
	under := layer(&plain)
	over := layer(&lit).Style(ui.LiveOpacity(func() float32 { return 1 - a.lamps.sunk.Get() }))
	type scene struct {
		link  Link
		size  size
		sky   look.Sky
		night bool
		rows  [3]flame
	}
	var plainOf scene // without its lamps
	paint := func(at scene) {
		var gleams []look.Gleam
		lamp := at.size.Two
		if at.rows[2].n > 0 {
			lamp = at.size.Three
		}
		for i, f := range at.rows {
			if f.lit == 0 || f.level == 0 {
				continue
			}
			foot := at.size.Lamp + lamp.H - lamp.Pad
			bottom := foot - lamp.Width()/2
			run := max(0, lamp.Height(f.level)-lamp.Width()) / float64(f.n)
			for n, light := range f.all() {
				gleams = append(gleams, look.Gleam{
					X:   at.size.TouchX + pad + float64(i)*(lamp.W+lamp.Gap) + lamp.W/2,
					Top: bottom - run*float64(n+1), Bottom: bottom - run*float64(n), Reach: lamp.W * 0.72,
					Color: light.Color, Strength: 0.07 * (0.45 + f.level/100) / float64(f.n),
				})
			}
		}
		a.host.Tint(look.WallTop(at.sky, at.night))
		w, h := at.size.W, at.size.H
		draw := func(gleams []look.Gleam) *ui.Bitmap {
			return ui.NewBitmap(look.Wall(w, h, at.sky, at.night, gleams, min(1, math.Sqrt(most/(w*h)))))
		}
		lit = draw(gleams)
		over.Repaint()
		at.rows = [3]flame{}
		if plain == nil || at != plainOf {
			plain, plainOf = nil, at
			if !at.size.Wide {
				plain = draw(nil)
			}
			under.Repaint()
		}
	}
	stop := func() {}
	ui.OnCleanup(func() { stop() })
	ui.Watch(func() scene {
		v := a.view.Get()
		now := scene{link: a.link.Get(), size: a.size.Get(), night: v.Night}
		if now.link != Connected {
			return now
		}
		if v.Sky != nil {
			now.sky = look.Sky(v.Sky.Kind)
		}
		for i, r := range v.Rows {
			if i < len(now.rows) {
				now.rows[i] = flameOf(r)
			}
		}
		return now
	}, func(now, before scene) {
		stop()
		if now.link == Starting {
			return // a sky without weather would only flash
		}
		if lit == nil || now.size != before.size || now.link != before.link {
			paint(now)
			return
		}
		stop = a.c.After(settled, func() { paint(now) })
	})
}
