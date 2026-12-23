package ui

import (
	"math"

	"github.com/saanuregh/hearth/internal/look"
)

// column is the width of the first screen and of every page. A wider or narrower phone zooms it.
const column = 360

// size is one table of measures for a window. It is comparable, so that the screens are made anew only when it changes.
type size struct {
	W, H float64 // of the window, zoomed
	Zoom float32
	Wide bool // home on the left and a page on the right

	X                 float64 // of the first column
	Low, LowX         float64 // where lamps and moods begin
	Upper             float64 // height of what stands above or beside them
	Two, Three, Small look.Lantern
	Field             float64 // height of the colours

	Top, Sky, Big, Moon float64 // of the first screen
	Gap1, Gap2          float64 // above the numbers and above the music
	Head                float64 // height of a page's title

	Folds bool    // the lamps make room for a page
	Page  float64 // height of a page that has the room
}

const (
	pad        = 20.0  // from the edge of a column
	step       = 111.0 // to the second and third column of figures
	figure     = 38.0
	large      = 21.0
	normal     = 18.0
	small      = 16.0
	icons      = 30.0
	hit        = 48.0
	label      = 84.0 // of a control
	rowHigh    = 44.0
	numberHigh = 65.0 // of a number on the first screen, with its name
	pill       = 46.0 // height of a wide button
	gutter     = 24.0 // between the two halves of a laptop's screen
	footing    = 20.0 // below the lamps
	barHigh    = 64.0 // of the folded lamps
)

const inner = column - 2*pad

// sizeOf finds the measures for a window in device independent pixels.
func sizeOf(w, h float64) size {
	z, side := size{}, false // side is a phone held sideways: the lamps stand beside the page
	switch {
	case w >= 760 && h >= 600:
		z.Wide = true
		z.Zoom = float32(clamp(min(w/900, h/760), 1, 1.6))
	case w > h && w >= 560:
		side = true
		z.Zoom = float32(clamp(min(w/(2*column+gutter), h/340), 0.75, 1.3))
	default:
		z.Zoom = float32(clamp(min(w/column, h/560), 0.7, 1.6))
	}
	z.W, z.H = w/float64(z.Zoom), h/float64(z.Zoom)

	high := clamp(math.Round(z.H*0.35), 224, 300)
	z.X = math.Round((z.W - column) / 2)
	if z.Wide || side {
		z.X = math.Round((z.W - 2*column - gutter) / 2)
	}
	z.Low, z.LowX = z.H-footing-high, z.X
	z.Upper = z.Low
	if side {
		high = clamp(math.Round(z.H-2*footing), 224, 300)
		z.LowX = z.X + column + gutter
		z.Low, z.Upper = math.Round((z.H-high)/2), z.H
	}
	z.Two = look.Lantern{W: 98, H: high, Pad: 6, Cap: 72, Base: 58, Gap: 13}
	z.Three = look.Lantern{W: 68, H: high, Pad: 5, Cap: 72, Base: 54, Gap: 8}
	z.Field = 226
	z.Small = look.Lantern{W: 74, H: z.Field, Pad: 5, Cap: 70, Base: 54, Gap: 10}

	z.Page, z.Folds = z.H, !z.Wide && !side
	if z.Folds {
		z.Page -= barHigh + footing + 8
	}
	z.Head = 92
	tall := z.tall()
	z.Top, z.Sky, z.Big, z.Moon = 24+22*tall, 72+40*tall, 72+40*tall, 52+20*tall
	if z.H < 700 {
		z.Head = 76
	}
	if side {
		z.Head, z.Top = 64, 8
	}
	if !z.Wide {
		// So that the whites and the fade below are in sight. A lamp cannot be as low as a field.
		z.Field = clamp(z.Upper-z.Head-2*(pill+10)-4, 150, z.Field)
		z.Small.H = max(190, z.Field)
	}
	// What is left above the lamps becomes three gaps that look the same: the numbers begin 15 below the text of the last
	// line, and the music 4 below that of the numbers.
	gap := max(16, math.Round((z.Upper-z.Top-z.Sky-3*rowHigh-numberHigh-hit+15+4)/3))
	z.Gap1, z.Gap2 = gap-15, gap-4
	return z
}

// tall goes from 0 for the shortest phones to 1 for usual ones.
func (z size) tall() float64 { return clamp((z.H-640)/140, 0, 1) }

func clamp(x, low, high float64) float64 { return min(high, max(low, x)) }
