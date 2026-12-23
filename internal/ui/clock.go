package ui

import (
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/view"
)

// clock is the time on a screen where it stands large.
type clock struct {
	now func() reading
}

type reading struct{ short, half string }

func (c *clock) start(a *App) {
	minute := ui.NewSignal(0)
	shown := pick(a, func(v *view.View) bool { return v.Time })
	c.now = derive(func() (now reading) {
		minute.Get()
		now.short, now.half = a.view.Get().Clock(a.now())
		return now
	})
	stop := func() {}
	ui.OnCleanup(func() { stop() })
	// Each view may bring a better idea of the hub's clock, so each sets the next minute anew.
	ui.Effect(func() {
		minute.Get()
		a.view.Get()
		stop()
		if stop = func() {}; shown() {
			now := a.now()
			stop = a.c.After(now.Truncate(time.Minute).Add(time.Minute).Sub(now), func() { minute.Update(func(n int) int { return n + 1 }) })
		}
	})
}

// bigClock is the time on the first page.
func (a *App) bigClock(z size) {
	points := z.Sky * 1.16 // so that 12:48 PM leaves room for the sun, and stands level with the temperature
	part := func(text func() string) ui.Element {
		return ui.Text(text).Style(s.Font(clockFamily), s.FontSize(px(points)), s.FixedLineHeight(px(points)), s.NoWrap(true)).AccessHidden(true)
	}
	hour := func() string { h, _, _ := strings.Cut(a.clock.now().short, ":"); return h }
	minute := func() string { _, m, _ := strings.Cut(a.clock.now().short, ":"); return m }
	ui.Row().Style(s.Align(s.Baseline), s.AlignSelf(s.Start), s.Width(s.Auto), s.Height(px(z.Sky))).Role(ui.RoleText).Label(func() string {
		now := a.clock.now()
		return strings.TrimSpace(now.short + " " + now.half)
	}).Children(func() {
		part(hour)
		part(func() string { return ":" }).Style(s.Top(s.Offset(px(-points * 0.115)))) // in the middle of the digits
		part(minute)
		say(func() string { return a.clock.now().half }, small, s.Medium, soft).Style(s.Margin(0, 0, 0, 7)).AccessHidden(true)
	})
}

// titleClock is the time beside the title of a page, which covers the large one.
func (a *App) titleClock() {
	ui.Show(pick(a, func(v *view.View) bool { return v.Time }), func() {
		figureText(func() string { return a.clock.now().short }, 32).Style(s.Margin(0, 0, 0, 12), s.NoShrink(true))
	})
}
