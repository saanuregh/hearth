package view

import (
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/saanuregh/hearth/internal/home"
)

// unknown stands for a value nobody knows. It is never a zero.
const unknown = "–"

// format writes a time in one of two layouts, by the clock of the house.
func (b *builder) format(t time.Time, in24, in12 string) string {
	if b.s.House.Clock24 {
		return t.In(b.zone).Format(in24)
	}
	return t.In(b.zone).Format(in12)
}

func (b *builder) clock(t time.Time) string { return b.format(t, "15:04", "3:04 PM") }

// short is the time where AM or PM is clear without saying it.
func (b *builder) short(t time.Time) string { return b.format(t, "15:04", "3:04") }

// Clock is the time at home at a moment, and AM or PM, or "" for a clock of 24 hours.
func (v *View) Clock(at time.Time) (short, half string) {
	at = at.In(time.FixedZone("", v.Offset))
	if v.Clock24 {
		return at.Format("15:04"), ""
	}
	return at.Format("3:04"), at.Format("PM")
}

func (b *builder) hour(t time.Time) string { return b.format(t, "15:00", "3 PM") }

// daysTo counts the midnights between now and a time.
func (b *builder) daysTo(t time.Time) int {
	return int(math.Round(home.Midnight(t, b.zone, 0).Sub(home.Midnight(b.now, b.zone, 0)).Hours() / 24))
}

func (b *builder) day(t time.Time) string {
	t = t.In(b.zone)
	switch b.daysTo(t) {
	case 0:
		return "Today"
	case 1:
		return "Tomorrow"
	}
	if t.Year() == b.now.Year() && t.Month() == b.now.Month() {
		return t.Format("Mon 2")
	}
	return t.Format("Mon 2 Jan")
}

// since is the start of a state: the time today, else the day.
func (b *builder) since(t time.Time) string {
	if b.daysTo(t) == 0 {
		return b.clock(t)
	}
	return t.In(b.zone).Format("2 Jan")
}

// degrees writes a temperature in the unit of the house.
func (b *builder) degrees(celsius float64) string { return b.whole(home.Temperature, celsius) }

// inHouse is a value in the unit of the house.
func (b *builder) inHouse(q home.Quantity, v float64) float64 {
	if q == home.Temperature && b.s.House.Fahrenheit {
		return v*9/5 + 32
	}
	return v
}

func number(v float64, decimals int) string {
	text := strconv.FormatFloat(v, 'f', decimals, 64)
	if strings.Trim(text, "-0.") == "" {
		text = strings.TrimPrefix(text, "-")
	}
	whole, rest, _ := strings.Cut(text, ".")
	digits, negative := strings.CutPrefix(whole, "-")
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	whole = digits
	if negative {
		whole = "-" + digits
	}
	if rest != "" {
		return whole + "." + rest
	}
	return whole
}

// stands reports whether a unit is written right after the value and may stand beside a large figure.
func stands(unit string) bool { return unit == "°" || unit == "%" || unit == "W" }

// reading writes a value with its unit.
func (b *builder) reading(q home.Quantity, v float64) string {
	info := home.Quantities[q]
	text := number(b.inHouse(q, v), info.Decimals)
	if info.Unit == "°" || info.Unit == "%" {
		return text + info.Unit
	}
	return text + " " + info.Unit
}

// figure writes a value as a large figure, without a unit that would not fit beside it.
func (b *builder) figure(q home.Quantity, v float64) string {
	if stands(home.Quantities[q].Unit) {
		return b.reading(q, v)
	}
	return number(b.inHouse(q, v), home.Quantities[q].Decimals)
}

// whole writes a value without decimals.
func (b *builder) whole(q home.Quantity, v float64) string {
	text := number(b.inHouse(q, v), 0)
	if unit := home.Quantities[q].Unit; unit == "°" || unit == "%" {
		return text + unit
	}
	return text
}

// energy writes kilowatt hours with three significant digits.
func energy(kwh float64) string {
	switch {
	case kwh < 9.995:
		return number(kwh, 2)
	case kwh < 99.95:
		return number(kwh, 1)
	}
	return number(kwh, 0)
}

func capital(text string) string {
	r, size := utf8.DecodeRuneInString(text)
	if size == 0 {
		return ""
	}
	return string(unicode.ToUpper(r)) + text[size:]
}

// list joins words as a sentence does: "calendar, tasks and music".
func list(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}
