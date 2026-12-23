package ui

import (
	"image"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
	"github.com/saanuregh/hearth/internal/view"
)

// faded makes the picture of a mood that is not chosen quieter.
func faded(img *image.RGBA, full bool) *image.RGBA {
	if full {
		return img
	}
	for i := range img.Pix {
		img.Pix[i] = uint8(uint16(img.Pix[i]) * 62 / 100)
	}
	return img
}

// first is what one looks at on the first screen: the weather, three lines, three numbers and the music.
func (a *App) first(z size) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(px(z.Top), pad, 0, pad), s.NoShrink(true)).Children(func() {
		a.sky(z)
		for i := range 3 {
			a.lineOf(i, z)
		}
		ui.Row().Style(s.Margin(px(z.Gap1), 0, 0, 0), s.Align(s.Start)).Children(func() {
			each(pick(a, func(v *view.View) []view.Number { return v.Numbers }), func(_ int, n func() view.Number) { a.number(n) })
		})
		ui.Show(func() bool { return a.view.Get().Music != nil }, func() {
			ui.Row().Style(s.Margin(px(z.Gap2), 0, 0, 0), s.Height(hit)).Children(func() { a.player() })
		})
	})
}

func (a *App) sky(z size) {
	sky := derive(func() *view.Sky {
		if a.live() {
			return a.view.Get().Sky
		}
		return nil
	})
	ui.Box().Style(s.Height(px(z.Sky)), s.NoShrink(true)).Children(func() {
		ui.Text(func() string {
			if now := sky(); now != nil {
				return now.Temp
			}
			return "–"
		}).Style(s.Font(clockFamily), s.FontSize(px(z.Big)), s.FixedLineHeight(px(z.Big)), s.NoWrap(true))
		ui.Show(func() bool { return sky() != nil }, func() {
			const box = 112
			var picture *ui.Bitmap
			var el ui.Element
			top := -4 + 10*z.tall()
			high := min(box, z.Sky-top) // it ends where the first line begins
			button(func() string {
				if now := sky(); now != nil {
					return now.Word + ", " + now.Temp
				}
				return ""
			}, func() { a.toggle(view.OpensWeather) }).Ref(&el).
				Style(s.Position(s.Absolute), s.Right(-8), s.Top(px(top)), s.Width(box), s.Height(px(high)), s.Overflow(s.Visible)).
				Draw(func(p *ui.Painter, r ui.Rect) {
					now := ui.Untrack(sky)
					if now == nil {
						return
					}
					if picture == nil {
						scale := min(3, float64(p.Scale())*float64(z.Zoom))
						picture = ui.NewBitmap(look.Heaven(z.Moon, look.Sky(now.Kind), a.view.Peek().Night, now.Moon, now.Waning, scale))
					}
					wide := px(z.Moon * look.SkyBox)
					p.Image(picture, ui.Rect{X: r.X + (r.W-wide)/2, Y: r.Y + (r.H-wide)/2, W: wide, H: wide}, ui.FillBox)
				})
			night := pick(a, func(v *view.View) bool { return v.Night })
			ui.Effect(func() {
				sky()
				night()
				picture = nil
				el.Repaint()
			})
		})
	})
}

// lineOf is one of the three lines. Trouble is a yellow band.
func (a *App) lineOf(i int, z size) {
	line := derive(func() view.Line {
		if refused := a.notDone(); i == 2 && refused.Trouble {
			return refused
		}
		if a.live() {
			return or(a.view.Get().Lines[i])
		}
		switch i {
		case 0:
			return view.Line{Left: a.now().Format("Mon 2 Jan")}
		case 2:
			if a.link.Get() == Lost {
				return view.Line{Left: "No connection", Right: "is Tailscale on?", Trouble: true}
			}
			return view.Line{Left: "Connecting"}
		}
		return view.Line{}
	})
	ui.DynamicOn(func() bool { return line().Trouble }, func(trouble bool) {
		if trouble {
			a.band(line, 6*(1-z.tall())) // on a short phone the numbers are close
			return
		}
		a.row(line)
	})
}

func (a *App) row(at func() view.Line) {
	none := func() bool { return at().Opens == "" }
	open := a.isOpen(func() view.Opens { return at().Opens })
	button(func() string { l := at(); return strings.TrimSpace(l.Left + " " + l.Right + " " + l.End) }, func() { a.openLine(at()) }).
		Disabled(none).Style(s.Height(rowHigh), s.Width(s.Fill), s.Align(s.Baseline), s.Padding(11, 0, 0, 0), s.When(none, s.Cursor(s.CursorDefault))).Children(func() {
		say(func() string { return at().Left }, small, s.Regular, soft).Style(s.Width(step), s.NoShrink(true), tinted(open, cream))
		cut(func() string { return at().Right }, large, s.Medium, cream)
		say(func() string {
			if end := at().End; end != "" {
				return ", " + end
			}
			return ""
		}, large, s.Medium, cream).Style(s.NoShrink(true))
		arrow().Hidden(none).Style(s.NoShrink(true))
	})
}

// isOpen reports on a laptop whether a page stands on the right.
func (a *App) isOpen(opens func() view.Opens) func() bool {
	return func() bool { return a.size.Get().Wide && a.place.Get().page == string(opens()) }
}

// openLine opens the page of a line. On a laptop the calendar is often there already, and then shows the day of the event.
func (a *App) openLine(l view.Line) {
	if a.size.Peek().Wide && l.Opens == view.OpensDay && l.Date != "" {
		a.open(place{page: string(view.OpensDay)})
		a.showDay(l.Date)
		return
	}
	a.toggle(l.Opens)
}

// band is a line of trouble. It can be drawn a little lower than a finger needs.
func (a *App) band(at func() view.Line, less float64) {
	none := func() bool { return at().Opens == "" }
	button(func() string { return at().Left + ", " + at().Right }, func() { a.toggle(at().Opens) }).
		Disabled(none).
		Style(s.Height(rowHigh), s.Margin(0, -14), s.Align(s.Start), s.NoShrink(true), s.Hover(s.Opacity(0.88))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(px(rowHigh-less)), s.Padding(0, 16, 0, 14), s.Radius(22), s.Background(alarm), s.Gap(10), s.Align(s.Center)).Children(func() {
			icon(iconAlert, 26, ink)
			cut(func() string { return at().Left }, normal+1, 650, ink)
			say(func() string { return at().Right }, small, s.Regular, ink).Style(s.Margin(0, 0, 0, s.AutoMargin), s.NoShrink(true))
		})
	})
}

func (a *App) number(n func() view.Number) {
	dead := func() bool { return !a.live() }
	value := func() string {
		if dead() {
			return "–"
		}
		return n().Value
	}
	under := func() string {
		if dead() {
			return n().Name
		}
		return n().Label
	}
	button(func() string { return under() + " " + value() }, func() { a.toggle(n().Opens) }).Disabled(dead).
		Style(s.Width(step), s.Direction(s.Vertical), s.Align(s.Start), s.Padding(4, 0, 0, 0), s.Height(numberHigh)).Children(func() {
		figureText(value, figure).Style(s.Margin(0, 0, 10, -2), tinted(func() bool { return n().Alarm && !dead() }, alarm))
		ui.Row().Children(func() {
			cut(under, small, s.Regular, soft).Style(tinted(a.isOpen(func() view.Opens { return n().Opens }), cream))
			arrow().Style(s.NoShrink(true)).Hidden(dead)
		})
	})
}

// player is the music on the first screen.
func (a *App) player() {
	music := derive(func() view.Music {
		if a.live() {
			return or(a.view.Get().Music)
		}
		return view.Music{}
	})
	ui.DynamicOn(func() view.MusicState { return music().State }, func(state view.MusicState) {
		two := func(title, text string) {
			a.cover("", hit, music)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Margin(0, 10, 0, 14)).Children(func() {
				cut(title, normal, s.Semibold, cream)
				cut(text, small, s.Regular, soft)
			})
		}
		service := ui.Untrack(music).Service
		switch state {
		case view.MusicPlaying:
			a.playing(music)
		case view.MusicIdle:
			ui.DynamicOn(func() bool { return len(music().Devices) > 0 }, func(here bool) {
				if !here {
					two("Nothing playing", "Start "+service+" on a device")
					return
				}
				a.cover("", hit, music)
				a.musicButton(func() string { return "Nothing playing, choose where to play" }, func() string { return "Nothing playing" }, func() {
					cut(func() string { return orWarn(music(), "Choose where to play") }, small, s.Regular, soft).Style(tinted(warned(music), alarm))
				})
			})
		case view.MusicSignedOut:
			two(service+" signed out", "Sign in for the music")
			mainButton("Sign in", func() { a.host.SignIn(music().Account) })
		default:
			a.cover("", hit, music)
			say("–", normal, s.Regular, soft).Style(s.Margin(0, 0, 0, 14))
		}
	})
}

// orWarn is a line about the music, or that the last command was not taken.
func orWarn(m view.Music, text string) string {
	if m.Warn != "" {
		return m.Warn
	}
	return text
}

func artist(m view.Music) string { return orWarn(m, m.Text) }

func warned(music func() view.Music) func() bool { return func() bool { return music().Warn != "" } }

// musicButton opens Music. It has a title and one line more.
func (a *App) musicButton(name, title func() string, under func()) {
	button(name, func() { a.toggle(view.OpensMusic) }).
		Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Padding(0, 10, 0, 14), s.Direction(s.Vertical), s.Align(s.Stretch), s.Justify(s.Center)).Children(func() {
		ui.Row().Children(func() {
			cut(title, normal, s.Semibold, cream)
			arrow().Style(s.NoShrink(true))
		})
		under()
	})
}

func (a *App) playing(music func() view.Music) {
	ui.DynamicOn(func() string { return music().Art }, func(art string) { a.cover(art, hit, music) })
	a.musicButton(func() string { return music().Title + ", " + artist(music()) }, func() string { return music().Title }, func() {
		ui.Row().Style(s.Gap(6)).Children(func() {
			icon(serviceIcon(ui.Untrack(music).Service), small, soft)
			cut(func() string { return artist(music()) }, small, s.Regular, soft).Style(tinted(warned(music), alarm))
		})
	})
	fixed := func() bool { return music().Fixed }
	a.playButton(music, hit, cream).Hidden(fixed)
	a.skipButton(music, home.Next).Hidden(fixed).Style(s.Margin(0, -10, 0, 0))
}

func (a *App) playButton(music func() view.Music, wide float64, c s.Color) ui.Element {
	name := func() string {
		if music().Playing {
			return "Pause"
		}
		return "Play"
	}
	return button(name, func() { a.press(music().ID, home.Change{Play: new(!music().Playing)}) }).
		Style(s.Width(px(wide)), s.Height(px(wide)), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
		icon(func() string {
			if music().Playing {
				return iconPause
			}
			return iconPlay
		}, icons, c)
	})
}

func (a *App) skipButton(music func() view.Music, to home.Skip) ui.Element {
	name, glyph := "Next song", iconNext
	if to == home.Previous {
		name, glyph = "Previous song", iconPrevious
	}
	return button(name, func() { a.press(music().ID, home.Change{Skip: new(to)}) }).
		Style(s.Width(hit), s.Height(hit), s.Justify(s.Center), s.NoShrink(true)).Children(func() { icon(glyph, icons, cream) })
}

// cover is the picture of an album, or the service's sign without one.
func (a *App) cover(art string, wide float64, music func() view.Music) {
	if art != "" {
		a.fetchArt(art)
	}
	ui.Box().Style(s.Width(px(wide)), s.Height(px(wide)), s.Radius(4), s.NoShrink(true), s.Overflow(s.Clip), s.Background(touched), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.DynamicOn(func() bool { a.artSeen.Get(); return a.arts[art] != nil }, func(here bool) {
			if here {
				ui.Image(a.arts[art]).Style(s.Width(px(wide)), s.Height(px(wide)))
				return
			}
			icon(func() string { return serviceIcon(music().Service) }, 28, soft)
		})
	})
}

func (a *App) fetchArt(id string) {
	if _, asked := a.arts[id]; asked {
		return
	}
	if len(a.arts) > 20 { // the pictures of a long evening
		clear(a.arts)
	}
	a.arts[id] = nil
	a.host.Art(id, func(img image.Image, err error) {
		a.c.Post(func() {
			if err != nil {
				delete(a.arts, id) // asked again when the song shows again
				return
			}
			a.arts[id] = ui.NewBitmap(img)
			a.artSeen.Update(func(n int) int { return n + 1 })
		})
	})
}
