package ui

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/view"
)

func (a *App) musicPage(size) {
	music := pick(a, func(v *view.View) view.Music { return or(v.Music) })
	ui.DynamicOn(func() view.MusicState { return music().State }, func(state view.MusicState) {
		service := ui.Untrack(music).Service
		switch state {
		case view.MusicSignedOut:
			notice(service+" signed out", "Your music returns after you sign in.", func() {
				mainButton("Sign in", func() { a.host.SignIn(music().Account) })
			})
		case view.MusicIdle:
			notice("Nothing playing", func() string {
				text := "Start " + service + " on a device, or choose one here."
				if len(music().Devices) == 0 {
					text = "Start " + service + " on a device."
				}
				return orWarn(music(), text)
			})
			a.devices(music)
		case view.MusicPlaying:
			a.nowPlaying(music)
		default:
			notice("No answer yet", "Hearth keeps trying to reach the music service.")
		}
	})
}

func (a *App) nowPlaying(music func() view.Music) {
	const cover = 112
	ui.Row().Style(s.Gap(20), s.Align(s.Start), s.Padding(4, 0, 0, 0)).Children(func() {
		ui.DynamicOn(func() string { return music().Art }, func(art string) { a.cover(art, cover, music) })
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(cover), s.Gap(4)).Children(func() {
			ui.Text(func() string { return music().Title }).Style(s.FontSize(25), s.FontWeight(s.Semibold), s.FixedLineHeight(29), s.MaxLines(2))
			cut(func() string { return artist(music()) }, small, s.Regular, soft).Style(tinted(warned(music), alarm))
			cut(func() string { return music().Album }, small, s.Regular, soft).Hidden(func() bool { return music().Album == "" })
			ui.Row().Style(s.Gap(6), s.Margin(s.AutoMargin, 0, 0, 0)).Children(func() {
				icon(serviceIcon(ui.Untrack(music).Service), small, soft)
				say(ui.Untrack(music).Service, small, s.Regular, soft)
			})
		})
	})
	a.position(music)
	ui.Row().Style(s.Justify(s.Center), s.Gap(30), s.Height(60)).Hidden(func() bool { return music().Fixed }).Children(func() {
		a.skipButton(music, home.Previous)
		a.playButton(music, 58, dark).Style(s.Radius(29), s.Background(cream))
		a.skipButton(music, home.Next)
	})
	ui.Show(func() bool { return music().Volume != nil }, func() {
		line("Volume", func() {
			a.volume(ui.Untrack(music).ID, func() int { return or(music().Volume) })
		})
	})
	a.devices(music)
}

func (a *App) devices(music func() view.Music) {
	devices := func() []view.Device { return music().Devices }
	ui.Show(func() bool { return len(devices()) > 0 }, func() {
		line("Play on", func() {
			options(func() []option {
				out := make([]option, len(devices()))
				for i, d := range devices() {
					out[i] = option{Name: d.Name, On: d.On}
				}
				return out
			}, func(i int) { a.press(music().ID, home.Change{Device: new(devices()[i].ID)}) })
		})
	})
}

// position is how far the song is. It counts on by itself between two views.
func (a *App) position(music func() view.Music) {
	tick := ui.NewSignal(0)
	ui.Effect(func() { // once a second while a song plays, and never otherwise
		tick.Get()
		if music().Playing {
			ui.OnCleanup(a.c.After(time.Second, func() { tick.Update(func(n int) int { return n + 1 }) }))
		}
	})
	seconds := func() float64 {
		m := music()
		tick.Get()
		if at := a.held.Get()[seekKey].Seek; at != nil {
			return float64(*at)
		}
		at := float64(m.Position)
		if m.Playing && !m.At.IsZero() {
			at += a.now().Sub(m.At).Seconds()
		}
		return clamp(at, 0, float64(m.Length))
	}
	part := func() float64 { return seconds() / float64(max(1, music().Length)) }
	set := func(v float64) {
		m := music()
		a.drag(seekKey, m.ID, home.Change{Seek: new(int(v * float64(m.Length)))})
	}
	d := &slide{a: a, key: seekKey, length: inner, value: part, set: set}
	a.onClose(d.end)
	clock := func(sec float64) string {
		if hours := int(sec) / 3600; hours > 0 {
			return fmt.Sprintf("%d:%02d:%02d", hours, int(sec)/60%60, int(sec)%60)
		}
		return fmt.Sprintf("%d:%02d", int(sec)/60, int(sec)%60)
	}
	ui.Column().Style(s.Margin(10, 0, 0, 0), s.Padding(19, 0, 0, 0), s.Cursor(s.CursorResizeEW), s.NoShrink(true)).
		Focusable().Role(ui.RoleSlider).Label("Position").Value(func() string { return clock(seconds()) }).
		Disabled(func() bool { return music().Fixed }).
		DragAxis(s.Horizontal).OnPointer(d.on).OnKey(arrows(part, set)).Children(func() {
		ui.Box().Style(s.Height(6), s.Radius(3), s.Background(s.RGBA(255, 255, 255, 0.2))).Children(func() {
			ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Height(6), s.Radius(3), s.Background(cream),
				s.Width(func() s.Length { return s.Px(px(part() * inner)) }))
			ui.Box().Style(s.Position(s.Absolute), s.Top(-5), s.Width(16), s.Height(16), s.Radius(8), s.Background(cream),
				s.Left(func() s.Length { return s.Offset(px(part()*inner - 8)) }))
		})
		ui.Row().Style(s.Justify(s.SpaceBetween), s.Margin(8, 0, 0, 0)).Children(func() {
			say(func() string { return clock(seconds()) }, small, s.Regular, soft)
			say(func() string { return clock(float64(music().Length)) }, small, s.Regular, soft)
		})
	})
}
