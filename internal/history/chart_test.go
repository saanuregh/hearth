package history

import (
	"encoding/csv"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/saanuregh/hearth/internal/home"
)

func TestRise(t *testing.T) {
	for _, c := range []struct{ from, to, gain, last float64 }{
		{5, 7, 2, 7}, {5, 5, 0, 5}, {5, 0, 0, 0}, {5, 0.3, 0.3, 0.3}, {100, 99, 0, 100}, {100, 89, 89, 89}, {0, 0, 0, 0},
	} {
		if gain, last := rise(c.from, c.to); gain != c.gain || last != c.last {
			t.Errorf("from %v to %v it gains %v and goes on from %v", c.from, c.to, gain, last)
		}
	}
}

func TestEnergyOfAMonth(t *testing.T) {
	t.Parallel()
	r := newRig(t, "Europe/Berlin", "2026-11-29 00:00:00")
	r.record("pc.energy", "0")
	r.record("fridge.energy", "0")
	total := 0.0
	hour := func() {
		total += 0.25
		r.record("pc.energy", trim(total))
		r.record("fridge.energy", trim(total/2))
		r.pass(time.Hour)
	}
	for range 24 * 5 {
		hour()
	}
	month := r.chart("pc", "energy", home.SpanMonth) // it is the first moment of 4 December
	near(t, "December", month.Whole.Gain, 18)
	near(t, "the same days of November", month.Same.Gain, 0)
	near(t, "the second bar", month.Pieces[1].Gain, 6)
	if len(month.Pieces) != 31 || len(month.Before) != 30 || month.Whole.Gap {
		t.Errorf("%d and %d bars, a gap: %v", len(month.Pieces), len(month.Before), month.Whole.Gap)
	}
	near(t, "the last of November", month.Before[29].Gain, 6)
	all := r.chart("", "power", home.SpanYear)
	near(t, "the year of both", all.Whole.Gain, 45)
	near(t, "the fridge", all.Parts["fridge"].Gain, 15)
	near(t, "its November", all.Pieces[10].Gain, 18)
	if len(all.Pieces) != 12 {
		t.Errorf("%d months", len(all.Pieces))
	}

	// After a start the count begins at zero, and what was used in between is missing.
	r.close()
	r.now = r.now.Add(20 * time.Minute)
	total = 0
	r.record("pc.energy", "0")
	r.pass(time.Hour)
	hour()
	c := r.chart("pc", "energy", home.SpanMonth)
	near(t, "December after a start", c.Whole.Gain, 18.25)
	if !c.Whole.Gap || c.Pieces[0].Gap || !c.Pieces[3].Gap {
		t.Error("the gap is marked in the wrong place")
	}
}

// Days on which Hearth was off are missing. Days before a plug came are not.
func TestMissingDays(t *testing.T) {
	t.Parallel()
	r := newRig(t, "Europe/Berlin", "2026-12-01 00:00:00")
	r.record("pc.energy", "1")
	r.pass(24 * time.Hour)
	r.record("new.energy", "0")
	r.pass(24 * time.Hour)
	if c := r.chart("pc", "energy", home.SpanMonth); c.Whole.Gap {
		t.Error("the plug that was always there has a gap")
	}
	r.close()
	r.set("2026-12-06 00:00:00")
	r.record("pc.energy", "0")
	r.pass(time.Hour)
	for id, first := range map[string]int{"pc": 3, "new": 3} {
		c := r.chart(id, "energy", home.SpanMonth)
		if !c.Whole.Gap || c.Pieces[0].Gap || !c.Pieces[first].Gap {
			t.Errorf("%s: %+v", id, c.Pieces[:6])
		}
	}
}

func TestNewID(t *testing.T) {
	t.Parallel()
	r := newRig(t, "Europe/Berlin", "2026-12-20 00:00:00")
	r.record("old.energy", "50")
	r.record("old.temperature", "20")
	r.pass(36 * time.Hour)
	r.record("old.energy", "51")
	r.pass(time.Hour)
	r.close()
	r.record("new.energy", "70") // another count, which is no rise
	r.record("new.temperature", "22")
	r.pass(35 * time.Hour)
	r.record("new.energy", "72")
	r.pass(time.Hour)
	c := r.chart("new,old", "energy", home.SpanMonth)
	near(t, "the month", c.Whole.Gain, 3)
	near(t, "the day of the change", c.Pieces[20].Gain, 1)
	w := r.chart("new,old", "temperature", home.SpanMonth).Whole
	near(t, "the lowest", w.Low, 20)
	near(t, "the highest", w.High, 22)
}

// Every day of the year has its midnights, also where the clocks change at midnight.
func TestSpansWhereClocksChange(t *testing.T) {
	t.Parallel()
	for _, zone := range []string{"Europe/Berlin", "America/New_York", "Africa/Cairo", "Asia/Kolkata", "Pacific/Apia"} {
		z := zoneOf(t, zone)
		for at := time.Date(2026, 1, 1, 13, 0, 0, 0, z); at.Year() == 2026; at = at.AddDate(0, 0, 1) {
			for _, span := range []home.Span{home.SpanDay, home.SpanWeek, home.SpanMonth, home.SpanYear} {
				from, to := begin(span, at, true, z, 0), begin(span, at, true, z, 1)
				if from.After(at) || !to.After(at) || !begin(span, from, true, z, 1).Equal(to) || !begin(span, to, true, z, -1).Equal(from) {
					t.Fatalf("%s, %s at %v is from %v to %v", zone, span, at, from, to)
				}
				bounds := steps(from, to, z, 6*time.Hour)
				for i := range bounds[1:] {
					if !bounds[i].Before(bounds[i+1]) {
						t.Fatalf("%s, %s at %v: bound %d is %v", zone, span, at, i+1, bounds[i+1])
					}
				}
			}
		}
	}
	r := newRig(t, "Europe/Berlin", "2026-10-25 00:00:00") // 25 hours
	r.record("lamp.on", "1")
	r.pass(25 * time.Hour)
	at := r.now.Add(-time.Hour)
	c, err := r.Chart(Ask{Of: Of{Things: []string{"lamp"}, Fact: "on"}, Span: home.SpanWeek, At: at, Monday: true}, r.now)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "the time on", c.Pieces[6].On, 25*3600)
}

func TestLampOnADay(t *testing.T) {
	r := newRig(t, "Europe/Berlin", "2026-12-23 08:00:00")
	r.record("lamp.on", "0")
	r.pass(time.Hour)
	r.record("lamp.level", "45")
	r.record("lamp.color", "rgb:ff8800")
	r.record("lamp.on", "1")
	r.pass(time.Hour)
	r.record("lamp.level", "80")
	r.pass(time.Hour)
	r.record("lamp.on", "0")
	r.pass(time.Hour)
	c := r.chart("lamp", "on", home.SpanDay)
	near(t, "the time on", c.Whole.On, 7200)
	if c.Whole.Times != 1 || len(c.Lit) != 4 {
		t.Fatalf("on %d times, %+v", c.Whole.Times, c.Lit)
	}
	if l := c.Lit[1]; !l.On || l.Level != 45 || l.Color == nil || l.Color.RGB.R != 0xff || l.From.Hour() != 9 || l.To.Hour() != 10 {
		t.Errorf("at nine it is %+v", l)
	}
	if l := c.Lit[2]; l.Level != 80 || l.Color == nil {
		t.Errorf("at ten it is %+v", l)
	}
	if l := c.Lit[3]; l.On || !l.To.Equal(r.now) {
		t.Errorf("now it is %+v", l)
	}
}

// Over midnight a lamp that stays on did not go on again.
func TestTimesOverMidnight(t *testing.T) {
	t.Parallel()
	r := newRig(t, "Europe/Berlin", "2026-12-21 08:00:00")
	r.record("lamp.on", "0")
	r.pass(time.Hour)
	r.record("lamp.on", "1")
	r.pass(48 * time.Hour)
	if c := r.chart("lamp", "on", home.SpanWeek); c.Whole.Times != 1 || c.Whole.On != 48*3600 {
		t.Errorf("on %d times for %v s", c.Whole.Times, c.Whole.On)
	}
}

func TestExport(t *testing.T) {
	r := newRig(t, "Europe/Berlin", "2026-12-22 23:00:00")
	r.record("air.temperature", "20.5")
	r.record("air.fault", "door,open")
	r.record("lamp.on", "1")
	r.pass(2 * time.Hour)
	var out strings.Builder
	w := csv.NewWriter(&out)
	if err := r.Export("2026-12-23", "", func(name string) bool { return name != "lamp.on" }, w.Write); err != nil {
		t.Fatal(err)
	}
	w.Flush()
	want := `2026-12-23T00:00:00+01:00,air.fault,"door,open"
2026-12-23T01:00:00+01:00,air.fault,
2026-12-23T00:00:00+01:00,air.temperature,20.5
2026-12-23T01:00:00+01:00,air.temperature,
`
	if out.String() != want {
		t.Errorf("the export is\n%s", out.String())
	}
}

func trim(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func TestTotalOfPlugs(t *testing.T) {
	t.Parallel()
	r := newRig(t, "Europe/Berlin", "2026-12-23 00:00:00")
	r.record("a.power", "10")
	r.record("b.power", "10")
	r.pass(time.Hour)
	r.record("a.power", "2000")
	r.pass(time.Hour)
	r.record("a.power", "10")
	r.pass(time.Hour)
	c := r.chart("", "power", home.SpanDay)
	near(t, "the peak", c.Whole.High, 2010)
	r.record("a.power", Unknown)
	r.pass(time.Hour)
	if p := r.chart("", "power", home.SpanDay).Pieces[42]; !p.Gap || p.Mean != 10 {
		t.Errorf("without one of them it is %+v", p)
	}
}

// What a new plug did not do before it came is not missing.
func TestPlugThatComesDuringADay(t *testing.T) {
	t.Parallel()
	r := newRig(t, "Europe/Berlin", "2026-12-21 00:00:00")
	r.record("a.energy", "0")
	r.pass(36 * time.Hour)
	r.record("b.energy", "0")
	r.pass(time.Hour)
	for _, when := range []string{"today", "after packing"} {
		if c := r.chart("", "energy", home.SpanMonth); c.Whole.Gap || r.chart("b", "energy", home.SpanMonth).Whole.Gap {
			t.Errorf("%s something is said to be missing", when)
		}
		r.pass(24 * time.Hour)
	}
	r.record("b.energy", Unknown)
	r.pass(time.Hour)
	if !r.chart("", "energy", home.SpanMonth).Whole.Gap {
		t.Error("a silent plug is not missed")
	}
}

func TestNewIDWithinADay(t *testing.T) {
	t.Parallel()
	r := newRig(t, "Europe/Berlin", "2026-12-20 08:00:00")
	r.record("old.energy", "50")
	r.pass(time.Hour)
	r.close()
	r.record("new.energy", "70")
	r.pass(2 * time.Hour)
	near(t, "the day", r.chart("new,old", "energy", home.SpanDay).Whole.Gain, 0)
}

// The time before a thing came is neither known nor missed, which is how a chart sees that it has nothing to compare with.
func TestTimeBeforeAThingCame(t *testing.T) {
	t.Parallel()
	r := newRig(t, "UTC", "2026-12-10 00:00:00")
	r.record("old.energy", "0")
	r.pass(8 * 24 * time.Hour) // Friday
	r.record("new.energy", "0")
	r.pass(24 * time.Hour)
	r.record("new.energy", "1")
	r.pass(4 * 24 * time.Hour)
	week := r.chart("new", "energy", home.SpanWeek)
	if p := week.Before[0]; p.Known != 0 || p.Gap {
		t.Errorf("the Sunday before it came is %+v", p)
	}
	if p := r.chart("old", "energy", home.SpanWeek).Before[0]; p.Known < 86000 {
		t.Errorf("the old one's Sunday is %+v", p)
	}
}
