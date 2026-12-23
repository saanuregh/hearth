package ui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/view"
)

// pageState is what the user turned on the open page. It starts anew with each page.
type pageState struct {
	ask     *ui.Signal[string] // the plug whose cut is being asked about
	turn    *ui.Signal[int]    // months away from this one, on the calendar
	day     *ui.Signal[string] // the chosen date
	all     *ui.Signal[bool]   // every event and task
	adding  *ui.Signal[bool]
	draft   *ui.Signal[string]
	unsent  *ui.Signal[string] // why a task was not added
	history *ui.Signal[*view.History]
	noGraph *ui.Signal[bool] // the graphs of Room did not come
	chart   chartState
	months  *ui.Signal[map[string]*view.MonthDays] // by "2026-12"
	failed  *ui.Signal[string]                     // the month that did not come
	problem *ui.Signal[string]                     // of the sign-in that just ended
}

func newPageState() pageState {
	return pageState{
		ask: ui.NewSignal(""), turn: ui.NewSignal(0), day: ui.NewSignal(""),
		all: ui.NewSignal(false), adding: ui.NewSignal(false), draft: ui.NewSignal(""), unsent: ui.NewSignal(""),
		history: ui.NewSignal[*view.History](nil),
		noGraph: ui.NewSignal(false),
		chart:   newChartState(),
		months:  ui.NewSignalFunc(map[string]*view.MonthDays{}, nil),
		failed:  ui.NewSignal(""),
		problem: ui.NewSignal(""),
	}
}

func (p *pageState) reset() {
	p.ask.Set("")
	p.turn.Set(0)
	p.day.Set("")
	p.all.Set(false)
	p.adding.Set(false)
	p.problem.Set("")
	p.unsent.Set("")
}

// pageOf finds what a page shows and its title.
func (a *App) pageOf(p place) (body, title func(size)) {
	titled := func(name func() string, extra ...func()) func(size) {
		back := a.home()
		if p.from != nil {
			back = func() { a.open(*p.from) }
		}
		return func(z size) { a.head(name, z, back, extra...) }
	}
	named := func(name string, extra ...func()) func(size) { return titled(func() string { return name }, extra...) }
	switch view.Opens(p.page) {
	case "light":
		return func(z size) { a.lightPage(z, p.row) }, named(a.view.Peek().Light[p.row].Name, a.history(func(v *view.View) view.Opens { return v.Light[p.row].History }))
	case view.OpensRoom:
		return a.roomPage, named(a.view.Peek().Room.Title, a.allDevices)
	case view.OpensPower:
		return a.powerPage, named("Power", a.allDevices)
	case chartPage:
		return a.chartBody, titled(a.pages.chart.title)
	case view.OpensDevices:
		return a.devicesPage, named("Devices")
	case view.OpensScreens:
		return a.screensPage, named("This screen")
	case view.OpensWeather:
		return a.weatherPage, named("Weather", a.history(func(v *view.View) view.Opens { return v.Weather.Opens }))
	case view.OpensMusic:
		return a.musicPage, named("Music")
	case view.OpensTrouble:
		return a.troublePage, named("Needs attention")
	case view.OpensAccounts:
		return a.accountsPage, named("Accounts")
	}
	return a.dayPage, func(z size) { a.head(func() string { return "Coming up" }, z, a.home(), func() { a.addButton(z) }) }
}

// orNotice shows a notice in place of a page while there is one.
func (a *App) orNotice(n func() *view.Notice, page func()) {
	ui.Show(func() bool { return n() != nil }, func() {
		notice(func() string { return or(n()).Title }, func() string { return or(n()).Text }, func() {
			ui.Show(func() bool { return or(n()).Account != "" }, func() {
				mainButton("Sign in", func() { a.host.SignIn(or(n()).Account) })
			})
		})
	}, page)
}

func (a *App) troublePage(size) {
	lines := pick(a, func(v *view.View) []view.Line { return v.Trouble })
	ui.Show(func() bool { return len(lines()) == 0 }, func() { notice("All is well", "Nothing needs attention any more.") })
	each(lines, func(_ int, line func() view.Line) {
		a.band(func() view.Line {
			l := line()
			if l.Opens == view.OpensTrouble {
				l.Opens = "" // it is here
			}
			return l
		}, 0)
		hint := func() string { return line().Hint }
		ui.Text(hint).Style(s.FontSize(small), s.FixedLineHeight(23), s.TextColor(soft), s.Margin(10, 0, 0, 0), s.Width(s.Fill), s.NoShrink(true)).
			Hidden(func() bool { return hint() == "" })
		ui.Box().Style(s.Height(10), s.NoShrink(true))
	})
}

func (a *App) accountsPage(size) {
	ui.Show(func() bool { return a.pages.problem.Get() != "" }, func() {
		ui.Text(a.pages.problem.Get).Style(s.FontSize(normal), s.FixedLineHeight(26), s.TextColor(ink), s.Width(s.Fill),
			s.Padding(12, 16), s.Margin(0, 0, 24, 0), s.Radius(22), s.Background(alarm), s.NoShrink(true))
	})
	each(pick(a, func(v *view.View) []view.Account { return v.Accounts }), func(_ int, account func() view.Account) {
		ui.Column().Style(s.Align(s.Start), s.Padding(0, 0, 28, 0)).Children(func() {
			say(func() string { return account().Name }, large, s.Semibold, cream)
			ui.Text(func() string { return account().Text }).Style(s.FontSize(normal), s.FixedLineHeight(26), s.TextColor(soft), s.Margin(6, 0, 14, 0), s.Width(s.Fill))
			ui.DynamicOn(func() bool { return account().SignedIn }, func(in bool) {
				act := func() { a.host.SignIn(account().ID) }
				if in {
					button(func() string { return "Sign in again to " + account().Name }, act).Style(pillLook).
						Children(func() { say("Sign in again", small, s.Regular, cream) })
					return
				}
				mainButton("Sign in", act)
			})
		})
	})
}

// fetchHistory loads the graphs of Room now and each minute while the page is open.
func (a *App) fetchHistory() {
	if a.place.Peek().page != string(view.OpensRoom) {
		return
	}
	a.host.History(func(h *view.History, err error) {
		a.c.Post(func() {
			if a.pages.noGraph.Set(err != nil); err == nil {
				a.pages.history.Set(h)
			}
		})
	})
	a.again(a.fetchHistory)
}
