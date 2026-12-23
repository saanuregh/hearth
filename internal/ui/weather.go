package ui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/view"
)

func (a *App) weatherPage(size) {
	w := pick(a, func(v *view.View) view.Weather { return v.Weather })
	a.orNotice(func() *view.Notice { return w().Notice }, func() {
		ui.Row().Style(s.Justify(s.SpaceBetween), s.Align(s.End), s.Padding(6, 0, 0, 0)).Children(func() {
			figureText(func() string { return w().Temp }, 78)
			ui.Column().Style(s.Align(s.End)).Children(func() {
				say(func() string { return w().Word }, small, s.Medium, cream).Style(s.Height(23))
				say(func() string { return w().Range }, small, s.Regular, soft).Style(s.Height(23))
			})
		})
		ui.Row().Style(s.Justify(s.SpaceBetween), s.Align(s.Baseline), s.Margin(18, 0, 0, 0)).Children(func() {
			say(func() string { return w().Rain }, normal, s.Semibold, cream)
			say(func() string {
				if peak := w().Peak; peak != "" {
					return peak
				}
				return "next 12 hours"
			}, small, s.Regular, soft)
		})
		const high, gap = 44.0, 5.0
		ui.Row().Style(s.Height(high), s.Margin(8, 0, 0, 0), s.Gap(gap), s.Align(s.End), s.NoShrink(true)).Children(func() {
			each(func() []int { return w().Hours }, func(_ int, chance func() int) {
				ui.Box().Style(s.Grow(1), s.Basis(0), s.Radius(4), s.Background(cream), s.When(func() bool { return chance() < 10 }, s.Background(quiet)),
					s.Height(func() s.Length { return s.Px(px(high * float64(max(6, chance())) / 100)) }))
			})
		})
		ui.Box().Style(s.Height(22), s.Margin(5, 0, 6, 0), s.NoShrink(true)).Children(func() {
			each(func() []view.Mark { return w().Marks }, func(_ int, m func() view.Mark) {
				const cell = (inner + gap) / 12
				say(func() string { return m().Text }, small, s.Regular, soft).Style(s.Position(s.Absolute), s.Top(0),
					s.Left(func() s.Length { return s.Px(px(min(float64(m().Hour)*cell, inner-68))) }))
			})
		})
		each(func() []view.DayRange { return w().Days }, func(_ int, d func() view.DayRange) {
			ui.Row().Style(s.Height(32), s.NoShrink(true)).Children(func() {
				say(func() string { return d().Name }, small, s.Medium, cream).Style(s.Width(58), s.NoShrink(true))
				say(func() string { return d().Rain }, small, s.Regular, soft).Style(s.Width(48), s.NoShrink(true))
				say(func() string { return d().Low }, small, s.Regular, soft).Style(s.Width(32), s.NoShrink(true))
				const bar = inner - 58 - 48 - 32 - 38
				ui.Box().Style(s.Width(bar), s.Height(8), s.Radius(4), s.Background(s.RGBA(255, 255, 255, 0.12)), s.NoShrink(true)).Children(func() {
					ui.Box().Style(s.Position(s.Absolute), s.Top(0), s.Height(8), s.Radius(4), s.Background(cream),
						s.Left(func() s.Length { return s.Px(px(d().From * bar)) }),
						s.Width(func() s.Length { return s.Px(px(max(8, (d().To-d().From)*bar))) }))
				})
				say(func() string { return d().High }, small, s.Medium, cream).Style(s.Width(38), s.TextAlign(s.End), s.NoShrink(true))
			})
		})
	})
}
