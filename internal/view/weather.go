package view

import (
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
)

const (
	rainLikely = 0.5
	rainMaybe  = 0.3
	rainWithin = 12 // hours
	evening    = 18 // from here on the night's low matters more than the day's high
	daysShown  = 5
)

// forecast is the weather while it is young enough to trust.
func (b *builder) forecast() *home.Forecast {
	t := b.first(func(t *home.Thing) bool { return t.Caps.Forecast })
	if t == nil || t.State.Forecast == nil || b.now.Sub(t.State.Forecast.At) > trusted {
		return nil
	}
	return t.State.Forecast
}

// ahead gives the hours of a forecast from the current one.
func (b *builder) ahead(f *home.Forecast) []home.Hour {
	for i, h := range f.Hours {
		if h.At.Add(time.Hour).After(b.now) {
			return f.Hours[i:min(len(f.Hours), i+rainWithin)]
		}
	}
	return nil
}

// forecastDays are those of a forecast from today on. After midnight the first one is over.
func (b *builder) forecastDays(f *home.Forecast) []home.Day {
	for i, d := range f.Days {
		if b.daysTo(d.Date) < 0 {
			continue
		}
		days := slices.Clone(f.Days[i:])
		if first := &days[0]; b.daysTo(first.Date) == 0 { // it can be warmer now than was expected
			first.Low, first.High = min(first.Low, f.Temperature), max(first.High, f.Temperature)
		}
		return days
	}
	return nil
}

func isWet(f *home.Forecast) (word string, wet bool) {
	switch f.Word {
	case "Snow", "Sleet", "Hail":
		return f.Word, true
	}
	return "Rain", f.Sky == look.Rain
}

// wetText is what the first line and the Weather page say about rain, and whether there is any.
func (b *builder) wetText(f *home.Forecast, likely, maybe string) (string, bool) {
	hours := b.ahead(f)
	word, wet := isWet(f)
	if wet {
		for _, h := range hours {
			if h.Rain < rainMaybe && h.At.After(b.now) {
				return word + " until " + b.hour(h.At), true
			}
		}
		return word + " for hours", true
	}
	for _, step := range []struct {
		chance float64
		text   string
	}{{rainLikely, likely}, {rainMaybe, maybe}} {
		for _, h := range hours {
			if h.Rain < step.chance {
				continue
			}
			if h.At.After(b.now) {
				return step.text + " " + b.hour(h.At), true
			}
			return "Rain soon", true
		}
	}
	return "No rain", false
}

func (b *builder) rain(f *home.Forecast) string {
	text, wet := b.wetText(f, "Rain likely,", "Rain possible,")
	days := b.forecastDays(f)
	if wet || len(days) == 0 {
		return text
	}
	if b.now.Hour() >= evening {
		return text + ", low " + b.degrees(days[0].Low)
	}
	return text + ", high " + b.degrees(days[0].High)
}

func (b *builder) weather(night bool) Weather {
	var w Weather
	if t := b.first(func(t *home.Thing) bool { return t.Caps.Forecast }); t != nil {
		w.Opens = chartOf(t)
	}
	f := b.forecast()
	if f == nil {
		w.Notice = b.noForecast()
		return w
	}
	w.Temp, w.Word = b.degrees(f.Temperature), skyWord(f, night)
	w.Rain, _ = b.wetText(f, "Rain from", "Maybe rain from")
	peak := 0
	for i, h := range b.ahead(f) {
		w.Hours = append(w.Hours, int(math.Round(h.Rain*100)))
		peak = max(peak, w.Hours[i])
		at := h.At.In(b.zone)
		switch {
		case i == 0:
			w.Marks = append(w.Marks, Mark{0, "now"})
		case i >= 3 && at.Hour()%4 == 0:
			w.Marks = append(w.Marks, Mark{i, b.markHour(at)})
		}
	}
	if peak >= 10 {
		w.Peak = "up to " + strconv.Itoa(peak) + "%"
	}
	days := b.forecastDays(f)
	days = days[:min(len(days), daysShown)]
	if len(days) == 0 {
		return w
	}
	w.Range = b.degrees(days[0].Low) + " to " + b.degrees(days[0].High) + " today"
	low, high := math.Inf(1), math.Inf(-1)
	for _, d := range days {
		low, high = min(low, d.Low), max(high, d.High)
	}
	span := max(high-low, 1)
	for _, d := range days {
		day := DayRange{
			Name: d.Date.In(b.zone).Format("Mon"), Rain: "dry", Low: b.degrees(d.Low), High: b.degrees(d.High),
			From: round((d.Low - low) / span), To: round((d.High - low) / span),
		}
		if b.daysTo(d.Date) == 0 {
			day.Name = "Today"
		}
		if d.Rain >= 0.095 {
			day.Rain = strconv.Itoa(int(math.Round(d.Rain*100))) + "%"
		}
		w.Days = append(w.Days, day)
	}
	return w
}

func (b *builder) markHour(at time.Time) string {
	if !b.s.House.Clock24 {
		switch at.Hour() {
		case 0:
			return "midnight"
		case 12:
			return "noon"
		}
	}
	return b.hour(at)
}

func (b *builder) noForecast() *Notice {
	t := b.first(func(t *home.Thing) bool { return t.Caps.Forecast })
	const hint = "The weather service does not answer. Hearth keeps trying."
	switch {
	case t == nil:
		return &Notice{Title: "No weather", Text: "Hearth's config names no weather service."}
	case t.Problem == home.NoKey:
		return &Notice{Title: "No key yet", Text: "The key of the weather service is missing in Hearth's secrets file."}
	case t.Problem == home.WrongKey:
		return &Notice{Title: "Wrong key", Text: "The weather service refuses the key in Hearth's secrets file."}
	case t.State.Forecast != nil:
		return &Notice{Title: "No forecast since " + b.since(t.State.Forecast.At), Text: hint}
	case t.Condition == home.Connecting:
		return &Notice{Title: "Connecting", Text: "The weather service has not answered yet."}
	}
	return &Notice{Title: "No forecast yet", Text: hint}
}

func skyWord(f *home.Forecast, night bool) string {
	if f.Word != "" {
		return f.Word
	}
	switch f.Sky {
	case look.Clear:
		if night {
			return "Clear"
		}
		return "Sunny"
	case look.Partly:
		return "Partly cloudy"
	case look.Rain:
		return "Rain"
	case look.Fog:
		return "Fog"
	}
	return "Cloudy"
}

func (b *builder) sky(w Weather) *Sky {
	f := b.forecast()
	if f == nil {
		return nil
	}
	lit, waning := moon(b.now)
	south := b.s.House.Latitude < 0 // there the moon is seen upside down
	return &Sky{Kind: string(f.Sky), Moon: math.Round(lit*100) / 100, Waning: waning != south, Temp: w.Temp, Word: w.Word}
}
