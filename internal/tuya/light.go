package tuya

import (
	"errors"
	"fmt"
	"maps"
	"math"

	"github.com/saanuregh/hearth/internal/home"
	"github.com/saanuregh/hearth/internal/look"
	"github.com/saanuregh/hearth/internal/tuya/wire"
)

// The data points of a lamp.
const (
	pointOn     = 20
	pointMode   = 21
	pointLevel  = 22 // 10 to 1000, of the white
	pointWarmth = 23 // 0 warm to 1000 cool
	pointColor  = 24 // with the level of the colour in it
)

// The modes Hearth uses. A lamp also has "scene" and "music", in which its level and colour are its own affair.
const (
	modeWhite  = "white"
	modeColour = "colour"
)

const (
	stepsPerLevel          = 10
	darkest, full          = 10, 1000
	fullCircle, fullChroma = 360, 1000

	// What a lamp may report beside what it was sent, as a look.Difference and in steps of the warmth.
	colorTolerance  = 0.02
	warmthTolerance = 10
)

// lamp is a bulb or a strip that shows one colour at a time.
type lamp struct {
	caps home.Caps
	// painted and warmed are the last colour and the last white asked for. Tuya's steps are coarser than RGB, and some
	// lamps round what they are sent. One that reports about this shows it as it was asked for, so that nothing on a
	// screen jumps.
	painted *look.RGB
	warmed  *float64
}

func (l *lamp) Caps() home.Caps { return l.caps }

func (l *lamp) points() []int {
	points := []int{pointOn}
	if l.caps.Dim || l.caps.White || l.caps.Color {
		points = append(points, pointMode)
	}
	if l.caps.Dim {
		points = append(points, pointLevel)
	}
	if l.caps.White {
		points = append(points, pointWarmth)
	}
	if l.caps.Color {
		points = append(points, pointColor)
	}
	return points
}

func (l *lamp) refresh() []int { return nil }

// tone is a colour as a lamp keeps it.
type tone struct{ hue, chroma, level int }

func (t tone) String() string { return fmt.Sprintf("%04x%04x%04x", t.hue, t.chroma, t.level) }

func (t tone) sameColor(o tone) bool { return t.hue == o.hue && t.chroma == o.chroma }

func toneOf(now wire.Points) (tone, bool) {
	text, ok := wire.As[string](now, pointColor)
	if !ok || len(text) != 12 {
		return tone{}, false
	}
	var t tone
	if n, err := fmt.Sscanf(text, "%4x%4x%4x", &t.hue, &t.chroma, &t.level); err != nil || n != 3 {
		return tone{}, false
	}
	return t, true
}

// paint is a colour at full brightness, whatever the brightness of c.
func paint(c look.RGB) tone {
	r, g, b := float64(c.R), float64(c.G), float64(c.B)
	high, low := max(r, g, b), min(r, g, b)
	if high == low {
		return tone{level: full}
	}
	var hue float64
	switch high {
	case r:
		hue = math.Mod((g-b)/(high-low)+6, 6)
	case g:
		hue = (b-r)/(high-low) + 2
	default:
		hue = (r-g)/(high-low) + 4
	}
	return tone{int(math.Round(hue*60)) % fullCircle, int(math.Round((high - low) / high * fullChroma)), full}
}

func (t tone) rgb() look.RGB {
	part := func(offset float64) uint8 {
		k := math.Mod(offset+float64(t.hue)/60, 6)
		return uint8(math.Round(255 * (1 - float64(min(t.chroma, fullChroma))/fullChroma*max(0, min(k, 4-k, 1)))))
	}
	return look.RGB{R: part(5), G: part(3), B: part(1)}
}

// mode is the mode the lamp reports; one that has no such data point can only be white.
func (l *lamp) mode(now wire.Points) string {
	if mode, ok := wire.As[string](now, pointMode); ok {
		return mode
	}
	return modeWhite
}

// brightness is the level inside a mode, in the lamp's steps.
func brightness(mode string, now wire.Points) (int, bool) {
	switch mode {
	case modeColour:
		t, ok := toneOf(now)
		return t.level, ok
	case modeWhite:
		return wire.As[int](now, pointLevel)
	}
	return 0, false
}

func (l *lamp) state(now wire.Points) home.State {
	var s home.State
	if on, ok := wire.As[bool](now, pointOn); ok {
		s.On = &on
	}
	mode := l.mode(now)
	if steps, ok := brightness(mode, now); ok && l.caps.Dim {
		s.Level = new(min(100, max(1, (steps+stepsPerLevel/2)/stepsPerLevel)))
	}
	switch mode {
	case modeColour:
		if t, ok := toneOf(now); ok && l.caps.Color {
			s.Color = &home.Color{RGB: t.rgb()}
			if l.painted != nil && look.Difference(paint(*l.painted).rgb(), t.rgb()) < colorTolerance {
				s.Color.RGB = *l.painted
			}
		}
	case modeWhite:
		if warmth, ok := wire.As[int](now, pointWarmth); ok && l.caps.White {
			warmth = min(full, max(0, warmth))
			s.Color = &home.Color{White: true, Warmth: float64(warmth) / full}
			if l.warmed != nil && abs(warmthSteps(*l.warmed)-warmth) <= warmthTolerance {
				s.Color.Warmth = *l.warmed
			}
		}
	}
	return s
}

func warmthSteps(warmth float64) int { return int(math.Round(warmth * full)) }

func abs(n int) int { return max(n, -n) }

func (l *lamp) unmet(ask home.Settings, now wire.Points) []string {
	seen := l.state(now).Settings
	unmet := unmetSwitch(ask, seen)
	if ask.Level != nil && (seen.Level == nil || *seen.Level != *ask.Level) {
		if seen.Level == nil {
			unmet = append(unmet, "no level")
		} else {
			unmet = append(unmet, fmt.Sprintf("level %d", *seen.Level))
		}
	}
	if ask.Color != nil && !shows(*ask.Color, seen.Color) {
		switch {
		case seen.Color == nil:
			unmet = append(unmet, "no colour")
		case seen.Color.White:
			unmet = append(unmet, fmt.Sprintf("white %v", seen.Color.Warmth))
		default:
			unmet = append(unmet, "colour "+seen.Color.RGB.String())
		}
	}
	return unmet
}

// has reports whether a lamp is at a colour to the step. What state shows would hide a small change.
func (l *lamp) has(ask home.Color, now wire.Points) bool {
	if l.mode(now) == modeColour {
		t, ok := toneOf(now)
		return ok && l.caps.Color && !ask.White &&
			(paint(ask.RGB).sameColor(t) || paint(ask.RGB).sameColor(paint(t.rgb())))
	}
	warmth, ok := wire.As[int](now, pointWarmth)
	return ok && l.caps.White && l.mode(now) == modeWhite && ask.White && warmthSteps(ask.Warmth) == min(full, max(0, warmth))
}

// shows compares in the lamp's steps, because it cannot come closer than that.
func shows(ask home.Color, seen *home.Color) bool {
	switch {
	case seen == nil || seen.White != ask.White:
		return false
	case ask.White:
		return warmthSteps(ask.Warmth) == warmthSteps(seen.Warmth)
	}
	return paint(ask.RGB).sameColor(paint(seen.RGB))
}

func (l *lamp) command(ask home.Settings, now wire.Points) (wire.Points, error) {
	switch {
	case ask.Color == nil:
	case ask.Color.White:
		l.warmed = &ask.Color.Warmth
	default:
		l.painted = &ask.Color.RGB
	}
	want := wire.Points{}
	if ask.On != nil {
		want[pointOn] = wire.Of(*ask.On)
	}
	seen := l.state(now).Settings
	newLevel := ask.Level != nil && (seen.Level == nil || *seen.Level != *ask.Level)
	newColor := ask.Color != nil && !l.has(*ask.Color, now)
	if newLevel || newColor {
		mode := l.target(ask.Color, now)
		steps := l.stepsFor(mode, now)
		if newLevel {
			steps = *ask.Level * stepsPerLevel
		}
		_, hasMode := now[pointMode]
		if hasMode || newColor {
			want[pointMode] = wire.Of(mode)
		}
		if mode == modeColour {
			t, known := toneOf(now)
			if newColor {
				t = paint(ask.Color.RGB)
			} else if !known {
				return nil, errors.New("the lamp has not reported its colour, so it cannot be dimmed in it")
			}
			t.level = steps
			want[pointColor] = wire.Of(t.String())
		} else {
			if _, has := now[pointLevel]; has || newLevel {
				want[pointLevel] = wire.Of(steps)
			}
			if newColor {
				want[pointWarmth] = wire.Of(warmthSteps(ask.Color.Warmth))
			}
		}
	}
	maps.DeleteFunc(want, func(id int, v wire.Value) bool { return now[id] == v })
	return want, nil
}

// target is the mode for a change: the one the colour needs, else the present one. A lamp in a scene leaves it for the
// mode it has.
func (l *lamp) target(color *home.Color, now wire.Points) string {
	mode := l.mode(now)
	_, dimsWhite := now[pointLevel]
	_, paints := now[pointColor]
	switch {
	case color != nil && color.White:
		return modeWhite
	case color != nil || mode == modeColour:
		return modeColour
	case mode == modeWhite && dimsWhite:
		return modeWhite
	case paints && !l.caps.White:
		return modeColour
	}
	return modeWhite
}

// stepsFor keeps the level when only the colour changes, also into another mode.
func (l *lamp) stepsFor(target string, now wire.Points) int {
	for _, mode := range []string{l.mode(now), target} {
		if steps, ok := brightness(mode, now); ok {
			return min(full, max(darkest, steps))
		}
	}
	return full
}
