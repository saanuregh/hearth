package view

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

// Shape is how a chart is drawn.
type Shape string

// The shapes.
const (
	ShapeLine  Shape = "line"
	ShapeBars  Shape = "bars"
	ShapeStrip Shape = "strip" // when something was on
	ShapeLamp  Shape = "lamp"  // the same, as high as the level and in its colour
)

// Chart is the page of one fact over a day, week, month or year.
type Chart struct {
	Name  string    `json:"name"` // the fact, such as "purifier.pm25"
	Title string    `json:"title"`
	Span  home.Span `json:"span"`

	Figure  string `json:"figure"`
	Of      string `json:"of"`             // what the figure is, such as "now"
	More    string `json:"more,omitempty"` // "24.1° to 27.0° today"
	Period  string `json:"period"`         // "Today"
	From    string `json:"from"`           // a day in it, such as "2026-12-23"
	Earlier string `json:"earlier,omitempty"`
	Later   string `json:"later,omitempty"`

	Shape  Shape      `json:"shape"`
	High   string     `json:"high,omitempty"`
	Low    string     `json:"low,omitempty"`
	Values []*float64 `json:"values,omitempty"` // of the line or the bars, 0 to 1; nil is not known
	Lows   []*float64 `json:"lows,omitempty"`
	Highs  []*float64 `json:"highs,omitempty"`
	Before []*float64 `json:"before,omitempty"` // the span before
	Blocks []Block    `json:"blocks,omitempty"` // of a strip or a lamp
	Past   []Block    `json:"past,omitempty"`   // of a strip, the day before
	Marks  []Tick     `json:"marks,omitempty"`

	Moments []Moment   `json:"moments,omitempty"` // what a finger reads, from the left; none is after now
	Parts   int        `json:"parts"`             // how many there will be when the span is over
	Rows    []ChartRow `json:"rows,omitempty"`
	Notice  *Notice    `json:"notice,omitempty"`
}

// Block is a time in which something stayed as it was, from 0 to 1.
type Block struct {
	From  float64 `json:"from"`
	To    float64 `json:"to"`
	Level float64 `json:"level,omitempty"` // 0 is off
	Color string  `json:"color,omitempty"` // of a lamp that is on
}

// Tick is a word under a chart, around its place from 0 to 1.
type Tick struct {
	At   float64 `json:"at"`
	Text string  `json:"text"`
}

// Moment is what a chart says at one place.
type Moment struct {
	Figure string `json:"figure"`
	When   string `json:"when"`
	Before string `json:"before,omitempty"`
}

// ChartRow is a line below a chart.
type ChartRow struct {
	Left  string `json:"left"`
	Right string `json:"right"`
	Opens Opens  `json:"opens,omitempty"`
	Past  bool   `json:"past,omitempty"` // about the span that the chart draws faintly
}

const (
	changesShown = 6
	lowestLight  = 0.04 // of the height, so that a dim lamp is still seen
)

// drawing is one chart in the making.
type drawing struct {
	*builder
	home.Chart
	out      Chart
	thing    *home.Thing // nil is all plugs
	fact     string
	quantity home.Quantity // of the pieces
	kind     home.FactKind // of the pieces
	running  bool          // the span is not over
	begun    int           // how many pieces began
}

// BuildChart makes the page of one fact.
func BuildChart(s *home.Snapshot, name string, c home.Chart) Chart {
	id, fact, one := strings.Cut(name, ".")
	d := &drawing{builder: newBuilder(s, c.Now), Chart: c, fact: fact, running: c.Now.Before(c.To)}
	if one {
		d.thing = s.Thing(id)
	} else {
		d.fact = name
	}
	d.quantity, d.kind = home.Quantity(d.fact), home.KindOf(d.fact)
	if d.quantity == home.Power && c.Span != home.SpanDay {
		d.quantity, d.kind = home.EnergyUsed, home.KindCounter
	}
	for _, at := range c.Bounds[:max(0, len(c.Bounds)-1)] {
		if !at.After(c.Now) {
			d.begun++
		}
	}
	d.out = Chart{
		Name: name, Title: d.title(), Span: c.Span, From: c.From.In(d.zone).Format(time.DateOnly), Parts: len(c.Pieces),
		Period: d.period(), Marks: d.marks(), Shape: d.shape(),
	}
	if !c.Began.IsZero() && c.From.After(c.Began) {
		d.out.Earlier = c.From.Add(-time.Hour).In(d.zone).Format(time.DateOnly)
	}
	if !d.running {
		d.out.Later = c.To.Add(time.Hour).In(d.zone).Format(time.DateOnly)
	}
	d.head()
	d.draw()
	d.moments()
	d.rows()
	if d.Whole.Known == 0 && !slices.ContainsFunc(c.Pieces, func(p home.Piece) bool { return p.Known > 0 }) {
		d.out.Notice = &Notice{Title: "Nothing was recorded", Text: "Hearth did not hear from it in this time."}
	}
	return d.out
}

func (d *drawing) shape() Shape {
	switch {
	case d.kind == home.KindSwitch && d.Span == home.SpanDay && d.thing != nil && d.thing.Caps.Dim:
		return ShapeLamp
	case d.kind == home.KindSwitch && d.Span == home.SpanDay:
		return ShapeStrip
	case d.kind == home.KindSwitch || d.kind == home.KindCounter:
		return ShapeBars
	}
	return ShapeLine
}

func (d *drawing) marks() (all []Tick) {
	bars := d.shape() == ShapeBars
	place := func(from, to time.Time) float64 {
		at := from
		if bars || d.Span == home.SpanWeek {
			at = from.Add(to.Sub(from) / 2)
		}
		return d.part(at)
	}
	for at := d.From; at.Before(d.To); at = home.Midnight(at, d.zone, 1) {
		here, next := at.In(d.zone), home.Midnight(at, d.zone, 1)
		switch d.Span {
		case home.SpanDay:
			y, m, day := here.Date()
			for _, hour := range []int{6, 12, 18} {
				t := time.Date(y, m, day, hour, 0, 0, 0, d.zone)
				text := d.hour(t)
				if hour == 12 && !d.s.House.Clock24 {
					text = "noon"
				}
				all = append(all, Tick{round(place(t, t.Add(time.Hour))), text})
			}
		case home.SpanWeek:
			all = append(all, Tick{round(place(at, next)), here.Format("Mon")})
		case home.SpanMonth:
			if here.Day()%7 == 1 {
				all = append(all, Tick{round(place(at, next)), here.Format("2")})
			}
		case home.SpanYear:
			if here.Day() == 1 && (here.Month()-1)%3 == 0 {
				all = append(all, Tick{round(place(at, at.AddDate(0, 1, 0))), here.Format("Jan")})
			}
		}
	}
	return all
}

// part is the place of a moment in the chart. Bars are all equally wide, so a month has the place of its bar.
func (d *drawing) part(at time.Time) float64 {
	if n := len(d.Bounds) - 1; d.shape() == ShapeBars && n > 0 {
		for i := range n {
			if from, to := d.Bounds[i], d.Bounds[i+1]; at.Before(to) {
				return (float64(i) + at.Sub(from).Seconds()/to.Sub(from).Seconds()) / float64(n)
			}
		}
		return 1
	}
	return at.Sub(d.From).Seconds() / d.To.Sub(d.From).Seconds()
}

// amount is what a piece comes to: a mean, what was used, or the hours that something was on.
func (d *drawing) amount(p home.Piece) (float64, bool) {
	if p.Known == 0 {
		return 0, false
	}
	switch d.kind {
	case home.KindCounter:
		return p.Gain, true
	case home.KindSwitch:
		return p.On / 3600, true
	case home.KindNumber, home.KindWord:
	}
	return d.inHouse(d.quantity, p.Mean), true
}

// head writes the large figure and the two lines beside it.
func (d *drawing) head() {
	o, day := &d.out, d.Span == home.SpanDay
	unit := ""
	if u := home.Quantities[d.quantity].Unit; d.kind == home.KindNumber && !stands(u) {
		unit = ", " + u
	}
	total := "in all"
	switch {
	case day && d.running:
		total = "today"
	case day:
		total = "that day"
	case d.running:
		total = "so far"
	}
	o.Figure = d.said(d.Whole)
	switch {
	case d.kind == home.KindSwitch:
		o.Of = "on " + total
		if n := len(d.Lit); day && d.running && n > 0 {
			last := d.Lit[n-1]
			state, since := onOff(last.On), last.From
			for i := n - 2; i >= 0 && d.Lit[i].On == last.On && d.Lit[i].To.Equal(since); i-- {
				since = d.Lit[i].From
			}
			o.More = state + " since " + d.clock(since)
			if since.Equal(d.From) {
				o.More = state + " all day"
			}
			if !d.thing.Known || !answers(d.thing) {
				o.More = silence(d.thing)
			}
		} else if d.Whole.Times > 0 {
			o.More = "switched on " + times(d.Whole.Times)
		}
	case d.kind == home.KindCounter:
		o.Of = total
		if v, ok := d.amount(d.Whole); ok && !day {
			o.More = number(v/d.daysKnown(), 1) + " a day"
		}
	case d.fact == string(home.Power): // of a day
		o.Figure, o.Of = unknown, total
		if d.Used.Known > 0 {
			o.Figure = used(d.Used.Gain, d.Used.Gap)
		}
		if d.running {
			o.More = d.present() + " now"
		} else if d.Whole.Known > 0 {
			o.More = "up to " + d.figure(d.quantity, d.Whole.High)
		}
	default:
		o.Of = "average" + unit
		if d.Whole.Known > 0 {
			o.More = d.figure(d.quantity, d.Whole.Low) + " to " + d.figure(d.quantity, d.Whole.High)
		}
		if day && d.running {
			o.Figure, o.Of = d.present(), "now"+unit
			if o.More != "" {
				o.More += " today"
			}
		}
	}
}

// daysKnown counts the days that a sum is about.
func (d *drawing) daysKnown() float64 {
	from, to := d.From, d.To
	if d.Began.After(from) {
		from = d.Began
	}
	if d.running {
		to = d.Now
	}
	return max(1, math.Ceil(to.Sub(from).Hours()/24-0.1))
}

// present is the value now, as every other page shows it.
func (d *drawing) present() string {
	if d.thing == nil {
		text, _ := d.watts()
		return text
	}
	if f := d.thing.State.Forecast; f != nil && d.quantity == home.Temperature && answers(d.thing) {
		return d.figure(d.quantity, f.Temperature)
	}
	v, ok := value(d.thing, d.quantity)
	if !ok {
		return unknown
	}
	return d.figure(d.quantity, v)
}

// draw fills the shape.
func (d *drawing) draw() {
	o := &d.out
	switch o.Shape {
	case ShapeStrip, ShapeLamp:
		o.Blocks = d.blocks(d.Lit, d.From, d.To)
		if o.Shape == ShapeLamp {
			o.High, o.Low = "100%", "0%"
		} else {
			o.Past = d.blocks(d.LitBefore, home.Midnight(d.From, d.zone, -1), d.From)
		}
		return
	case ShapeLine, ShapeBars:
	}
	low, high := math.Inf(1), math.Inf(-1)
	see := func(v float64) { low, high = min(low, v), max(high, v) }
	line := o.Shape == ShapeLine
	for _, p := range d.Pieces {
		if v, ok := d.amount(p); ok {
			see(v)
			if line {
				see(d.inHouse(d.quantity, p.Low))
				see(d.inHouse(d.quantity, p.High))
			}
		}
	}
	for _, p := range d.Before {
		if v, ok := d.amount(p); ok {
			see(v)
		}
	}
	if math.IsInf(low, 1) {
		return
	}
	low, high = d.ends(low, high)
	scaled := func(v float64) *float64 { return new(round((v - low) / (high - low))) }
	all := func(pieces []home.Piece, of func(home.Piece) float64) []*float64 {
		out := make([]*float64, len(pieces))
		for i, p := range pieces {
			if p.Known > 0 {
				out[i] = scaled(of(p))
			}
		}
		return out
	}
	amount := func(p home.Piece) float64 { v, _ := d.amount(p); return v }
	o.Values, o.Before = all(d.Pieces, amount), all(d.Before, amount)
	if line && d.Span != home.SpanDay {
		o.Lows = all(d.Pieces, func(p home.Piece) float64 { return d.inHouse(d.quantity, p.Low) })
		o.Highs = all(d.Pieces, func(p home.Piece) float64 { return d.inHouse(d.quantity, p.High) })
	}
	switch d.kind {
	case home.KindCounter:
		o.Low, o.High = "0", energy(high)
	case home.KindSwitch:
		o.Low, o.High = "0", number(high, 0)+" h"
	case home.KindNumber, home.KindWord:
		o.Low, o.High = d.end(low), d.end(high)
	}
}

// ends are those of the axis.
func (d *drawing) ends(low, high float64) (float64, float64) {
	switch d.kind {
	case home.KindCounter:
		return 0, max(high, 0.01)
	case home.KindSwitch:
		return 0, max(1, math.Ceil(high))
	case home.KindNumber, home.KindWord:
	}
	return axis(d.quantity, low, high)
}

// axis rounds the ends of a reading outwards. What can be added up begins at zero.
func axis(q home.Quantity, low, high float64) (float64, float64) {
	step := math.Pow10(-max(0, home.Quantities[q].Decimals-1))
	if q == home.Power || q == home.Current {
		return 0, max(step, math.Ceil(high/step)*step)
	}
	from, to := math.Floor(low/step)*step, math.Ceil(high/step)*step
	if to-from < 2*step {
		from, to = from-step, to+step
	}
	if low >= 0 && q != home.Temperature {
		from = max(0, from)
	}
	if high <= 100 && home.Quantities[q].Unit == "%" {
		to = min(100, to)
	}
	return from, to
}

func (d *drawing) blocks(all []home.Lit, from, to time.Time) (out []Block) {
	whole := to.Sub(from).Seconds()
	for _, l := range all {
		b := Block{From: round(l.From.Sub(from).Seconds() / whole), To: round(l.To.Sub(from).Seconds() / whole)}
		if l.On {
			b.Level = 1
			if d.shape() == ShapeLamp {
				b.Color = seen(l.Color).String()
				if l.Level != 0 {
					b.Level = max(lowestLight, l.Level/100)
				}
			}
		}
		if n := len(out) - 1; n >= 0 && d.shape() == ShapeStrip && out[n].Level == b.Level && out[n].To == b.From {
			out[n].To = b.To
			continue
		}
		out = append(out, b)
	}
	return out
}

// moments writes what a finger reads at each piece.
func (d *drawing) moments() {
	for i := range d.begun {
		at := d.Bounds[i].In(d.zone)
		m := Moment{Figure: d.said(d.Pieces[i]), When: d.when(at)}
		if d.shape() == ShapeStrip || d.shape() == ShapeLamp {
			m.Figure = d.state(at)
		} else if d.knownBefore(i) && d.Before[i].Known > 0 {
			m.Before = d.said(d.Before[i]) + " " + d.beforeWord()
		}
		d.out.Moments = append(d.out.Moments, m)
	}
}

func (d *drawing) state(at time.Time) string {
	for _, l := range d.Lit {
		if !l.From.After(at) && l.To.After(at) {
			return litWord(l)
		}
	}
	return unknown
}

// rows are what stands below a chart: a comparison, then what changed, then what else there is.
func (d *drawing) rows() {
	add := func(left, right string, opens Opens) {
		d.out.Rows = append(d.out.Rows, ChartRow{Left: left, Right: right, Opens: opens})
	}
	past := func(text string) {
		if !d.knownBefore(0) {
			return // only a part of it is known
		}
		add(d.beforeName(), text, "")
		d.out.Rows[len(d.out.Rows)-1].Past = true
	}
	power := d.fact == string(home.Power) && d.Span == home.SpanDay
	line := d.shape() == ShapeLine && !power
	if line && d.Span == home.SpanDay && d.running && d.Whole.Known > 0 {
		add("Average", d.said(d.Whole), "")
	}
	switch {
	case power && d.UsedBefore.Known > 0:
		past(used(d.UsedBefore.Gain, d.UsedBefore.Gap))
	case !power && d.Same.Known > 0:
		text := d.said(d.Same)
		if line {
			text += " on average"
		} else if d.kind == home.KindSwitch {
			text += " on"
		}
		past(text)
	}
	shown := 0
	for i := len(d.Lit) - 1; i > 0 && shown < changesShown; i-- {
		if l, before := d.Lit[i], d.Lit[i-1]; litWord(l) != litWord(before) || !l.From.Equal(before.To) {
			add(d.clock(l.From), litWord(l), "")
			if shown++; !l.From.Equal(before.To) && shown < changesShown {
				add(d.clock(before.To), "No answer", "")
				shown++
			}
		}
	}
	if d.thing == nil {
		d.plugRows(add)
		return
	}
	for _, fact := range d.thing.Caps.Facts() {
		if fact == d.fact || fact == string(home.EnergyUsed) && d.thing.Caps.Metered() || !charted(fact) {
			continue
		}
		text := capital(onOff(d.thing.On()))
		if fact != home.FactOn {
			v, ok := value(d.thing, home.Quantity(fact))
			if text = unknown; ok {
				text = d.reading(home.Quantity(fact), v)
			}
		} else if !d.thing.Known || !answers(d.thing) {
			text = unknown
		}
		add(capital(factWord(fact)), text, OpensChart+Opens(d.thing.ID+"."+fact))
	}
}

// knownBefore reports whether a piece of the span before is known, or was missed. One of a time before the thing came is
// neither, and does not compare. The first piece speaks for the whole span.
func (d *drawing) knownBefore(i int) bool {
	if i >= len(d.Before) {
		return false
	}
	long := d.Bounds[1].Sub(d.Bounds[0])
	if d.Span == home.SpanYear && d.shape() == ShapeBars {
		first := d.From.In(d.zone).AddDate(-1, i, 0)
		long = first.AddDate(0, 1, 0).Sub(first)
	}
	p := d.Before[i]
	return p.Gap || p.Known > 0.9*long.Seconds()
}

// plugRows splits a total, the largest part first.
func (d *drawing) plugRows(add func(left, right string, opens Opens)) {
	ids := slices.SortedFunc(maps.Keys(d.Parts), func(a, b string) int {
		return cmp.Or(cmp.Compare(d.Parts[b].Gain, d.Parts[a].Gain), cmp.Compare(a, b))
	})
	for _, id := range ids {
		name, opens := id, Opens("") // one that is no longer in the config
		if t := d.s.Thing(id); t != nil {
			name, opens = d.called(t), chartOf(t)
		}
		add(name, used(d.Parts[id].Gain, d.Parts[id].Gap), opens)
	}
}

// charted reports whether a fact has a chart to open. The level of a lamp is drawn with its on and off.
func charted(fact string) bool { return home.KindOf(fact) != home.KindWord && fact != home.FactLevel }

// chartOf is the chart that a touch on a thing opens; "" is none.
func chartOf(t *home.Thing) Opens {
	if t.Private {
		return ""
	}
	facts := t.Caps.Facts()
	for _, fact := range append([]string{string(home.Power)}, facts...) {
		if slices.Contains(facts, fact) && charted(fact) {
			return OpensChart + Opens(t.ID+"."+fact)
		}
	}
	return ""
}
