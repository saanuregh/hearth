package ui

import (
	"math"

	"github.com/saanuregh/hearth/internal/look"
)

// column is the width of each block and of every page. A wider or narrower window zooms it.
const column = 360

// size is one table of measures for a window. It is comparable, so that the screens are made anew only when it changes.
//
// There are two blocks: one to look at, with the large figure, the lines and the numbers, and one to touch, with the music,
// the lamps and the moods. An upright window stacks them, a wide one puts them side by side. A page takes the place of the
// first. Upright, the second folds into a bar to make room for it.
type size struct {
	W, H float64 // of the window, zoomed
	Zoom float32
	Wide bool // the blocks stand side by side

	X, TouchX   float64 // of the two blocks
	Touch, Lamp float64 // where the second one begins, and in it the lamps and moods
	Music       bool    // the second one begins with it
	Two, Three  look.Lantern

	Top, Sky, Big, Moon float64 // of the first block
	Gap1, Gap2          float64 // above the lines and above the numbers

	PageTop, Page float64 // where a page begins that has the room, and where it ends
	Head          float64 // height of a page's title
	Beside        float64 // where a lamp's page ends, above the lamps
	Small         look.Lantern
	Field         float64 // height of the colours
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
	gutter     = 24.0 // between the two blocks of a wide window
	footing    = 20.0 // below the lamps
	barHigh    = 64.0 // of the folded lamps
)

const inner = column - 2*pad

const (
	wideFrom  = 560.0 // no narrower window is wide, or an upright one that makes room for a keyboard would turn
	pageNeeds = 500.0 // height that shows a month below what comes next
	lampsNeed = 190.0 // height of the lamps on a page of their own
	reads     = 3*rowHigh + numberHigh
)

// sizeOf finds the measures for a window in device independent pixels, on a screen with or without music.
func sizeOf(w, h float64, music bool) size {
	z := size{Wide: w > h && w >= wideFrom, Music: music}
	if z.Wide {
		z.Zoom = float32(clamp(min(w/(2*column+gutter), h/340), 0.5, clamp(h/pageNeeds, 1.5, 2.2)))
	} else {
		z.Zoom = float32(clamp(min(w/column, h/560), 0.7, 1.6))
	}
	z.W, z.H = w/float64(z.Zoom), h/float64(z.Zoom)
	tall := z.tall()
	z.Sky, z.Big, z.Moon = 72+40*tall, 72+40*tall, 52+20*tall
	song := 0.0 // height of the music and what is below it
	if music {
		song = hit + math.Round(14+8*tall)
	}
	var lamps float64
	if z.Wide {
		lamps = z.sideBySide(song)
	} else {
		lamps = z.stacked(song)
	}
	z.Two = look.Lantern{W: 98, H: lamps, Pad: 6, Cap: 72, Base: 58, Gap: 13}
	z.Three = look.Lantern{W: 68, H: lamps, Pad: 5, Cap: 72, Base: 54, Gap: 8}
	// So that the whites and the fade below are in sight. A lamp cannot be as low as a field.
	z.Field = clamp(z.fieldAbove(z.Beside), 150, 226)
	z.Small = look.Lantern{W: 74, H: max(lampsNeed, z.Field), Pad: 5, Cap: 70, Base: 54, Gap: 10}
	return z
}

// sideBySide places both blocks at one height, in the middle of the window, and gives the height of the lamps.
func (z *size) sideBySide(song float64) float64 {
	z.X = math.Round((z.W - 2*column - gutter) / 2)
	z.TouchX = z.X + column + gutter
	block := math.Round(clamp(z.H-32-max(0, (z.H-344)*0.25), 288, 440))
	z.Touch = max(0, math.Round((z.H-block)/2))
	z.Lamp = z.Touch + song
	// The figure is drawn 8 below its top, and the numbers end where the lamps do.
	z.Top = z.Touch - 8
	left := block + 8 - z.Sky - reads
	z.Gap1 = math.Round(left * 0.35)
	z.Gap2 = math.Round(left) - z.Gap1 - 12
	z.Head = 64
	z.PageTop, z.Page = clamp(z.H-pageNeeds, 0, max(0, z.Touch-8)), z.H
	z.Beside = z.H
	return block - song
}

// stacked places the second block at the foot of the window, where a thumb reaches it, and gives the height of the lamps.
func (z *size) stacked(song float64) float64 {
	z.X = math.Round((z.W - column) / 2)
	z.TouchX = z.X
	lamps := clamp(math.Round(z.H*0.35), 224, 300)
	if song == 0 {
		lamps = clamp(math.Round(z.H*0.4), 224, 340)
	}
	z.Lamp = z.H - footing - lamps
	z.Touch = z.Lamp - song
	z.Top = 24 + 22*z.tall()
	left := max(16, z.Touch-z.Top-z.Sky-reads)
	z.Gap1, z.Gap2 = math.Round(left*0.08), math.Round(left*0.42)
	z.Head = 92
	if z.H < 700 {
		z.Head = 76
	}
	z.Page = z.H - barHigh - footing - 8
	if z.Beside = z.Touch - 14; z.fieldAbove(z.Beside) < lampsNeed {
		z.Beside = z.Lamp // the music makes room
	}
	return lamps
}

// fieldAbove is the height left for the colours of a lamp's page that ends at some place.
func (z *size) fieldAbove(end float64) float64 { return end - z.PageTop - z.Head - 2*(pill+10) - 4 }

// tall goes from 0 for the lowest windows to 1 for usual ones.
func (z *size) tall() float64 {
	if z.Wide {
		return clamp((z.H-360)/140, 0, 1)
	}
	return clamp((z.H-640)/140, 0, 1)
}

func clamp(x, low, high float64) float64 { return min(high, max(low, x)) }
