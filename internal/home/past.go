package home

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/saanuregh/hearth/internal/look"
)

// The facts that the history keeps besides the quantities. Their names stand in its files, such as "desk-lamp.level".
const (
	FactOn    = "on" // 1 or 0
	FactLevel = "level"
	FactColor = "color"
	FactMode  = "mode"
	FactFault = "fault"
)

// NoFault is the fault of a thing that has none, because an empty word cannot be told from a missing one.
const NoFault = "none"

// FactKind is how a fact is summed up and drawn.
type FactKind int

// The kinds of facts.
const (
	KindNumber  FactKind = iota
	KindCounter          // only grows, such as energy
	KindSwitch           // 1 or 0
	KindWord
)

// KindOf finds the kind of a fact by its name.
func KindOf(fact string) FactKind {
	switch {
	case fact == FactOn:
		return KindSwitch
	case fact == FactColor || fact == FactMode || fact == FactFault:
		return KindWord
	case Quantities[Quantity(fact)].Counter:
		return KindCounter
	}
	return KindNumber
}

// Facts are what the history keeps of a thing that can do this.
func (c Caps) Facts() (all []string) {
	add := func(has bool, fact string) {
		if has {
			all = append(all, fact)
		}
	}
	for _, q := range c.Readings {
		all = append(all, string(q))
	}
	add(c.Forecast, string(Temperature))
	add(c.Metered() && !slices.Contains(c.Readings, EnergyUsed), string(EnergyUsed))
	add(c.Switch, FactOn)
	add(c.Dim, FactLevel)
	add(c.White || c.Color, FactColor)
	add(len(c.Modes) > 0, FactMode)
	add(c.Device(), FactFault)
	return all
}

// Metered reports whether it is a plug that measures power.
func (c Caps) Metered() bool { return c.Class == Plug && slices.Contains(c.Readings, Power) }

// String writes a colour as "white:0.12" or "rgb:ff8800".
func (c Color) String() string {
	if c.White {
		return "white:" + strconv.FormatFloat(math.Round(c.Warmth*1000)/1000, 'f', -1, 64)
	}
	return "rgb:" + strings.TrimPrefix(c.RGB.String(), "#") // a "#" begins a comment for many tools
}

// ParseColor reads what String wrote.
func ParseColor(text string) (Color, error) {
	if warmth, white := strings.CutPrefix(text, "white:"); white {
		w, err := strconv.ParseFloat(warmth, 64)
		if err != nil {
			return Color{}, fmt.Errorf("the white %q: %w", text, err)
		}
		return Color{White: true, Warmth: w}, nil
	}
	c, err := look.ParseRGB("#" + strings.TrimPrefix(text, "rgb:"))
	return Color{RGB: c}, err
}

// Span is how much time a chart shows.
type Span string

// The spans.
const (
	SpanDay   Span = "day"
	SpanWeek  Span = "week"
	SpanMonth Span = "month"
	SpanYear  Span = "year"
)

// Piece sums up one fact over a part of a chart. Without a known second its numbers mean nothing.
type Piece struct {
	Known float64 `json:"known"` // seconds
	Low   float64 `json:"low"`
	Mean  float64 `json:"mean"`
	High  float64 `json:"high"`
	First float64 `json:"first"`
	Last  float64 `json:"last"`
	Gain  float64 `json:"gain,omitempty"`  // of a counter
	On    float64 `json:"on,omitempty"`    // seconds that a switch was on
	Times int     `json:"times,omitempty"` // that it went on
	Gap   bool    `json:"gap,omitempty"`   // some of it was missed
}

// Lit is a time in which a switch or a lamp stayed as it was.
type Lit struct {
	From, To time.Time
	On       bool
	Level    float64 // 1 to 100; 0 is unknown, or not a lamp that dims
	Color    *Color
}

// Chart is one fact over a span, and over the span before it.
type Chart struct {
	Span             Span
	From, To         time.Time
	Now, Began       time.Time   // Began is when the history began; zero is not yet
	Bounds           []time.Time // of the pieces, one more than there are
	Pieces, Before   []Piece
	Whole, Same      Piece            // Same is of the span before, until the place that this one has reached
	Used, UsedBefore Piece            // the energy of a day whose pieces are of power
	Lit, LitBefore   []Lit            // of a switch on one day
	Parts            map[string]Piece // of a total: by thing
}
