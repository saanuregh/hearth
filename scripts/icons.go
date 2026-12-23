//go:build ignore

// Draws the icon of the web app with its own painter: go run scripts/icons.go
package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"math"
	"os"

	"github.com/saanuregh/hearth/internal/look"
)

func main() {
	for name, size := range map[string]float64{"192": 192, "512": 512} {
		if err := write("internal/server/app/icon-"+name+".png", icon(size)); err != nil {
			log.Fatal(err)
		}
	}
}

func write(name string, img image.Image) error {
	f, err := os.Create(name)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		return err
	}
	return f.Close()
}

// icon is two lamps, inside the circle that a phone may cut out of it.
func icon(size float64) image.Image {
	unit := size / 100
	img := image.NewRGBA(image.Rect(0, 0, int(size), int(size)))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{0x17, 0x19, 0x33, 0xff}), image.Point{}, draw.Src)
	lamp := func(x, level float64, lights []look.Light) {
		const w, h, top, edge = 20.0, 52.0, 24.0, 1.6
		pill(img, x*unit, top*unit, w*unit, h*unit, image.NewUniform(color.RGBA{0x3c, 0x3b, 0x50, 0xff}))
		full := (h - 2*edge) * level
		light := look.Lamp((w-2*edge)*unit, full*unit, lights, level, 9*unit, 1)
		pill(img, (x+edge)*unit, (top+h-edge-full)*unit, (w-2*edge)*unit, full*unit, light)
	}
	lamp(27, 0.62, []look.Light{{Color: look.White(0.1), Share: 100}})
	lamp(53, 0.86, []look.Light{{Color: look.FieldColor(1, 0.1), Share: 50}, {Color: look.FieldColor(0.9, 0.85), Share: 50}})
	return img
}

// pill draws a picture through a shape with round ends.
func pill(on *image.RGBA, x, y, w, h float64, picture image.Image) {
	mask := image.NewAlpha(on.Bounds())
	r := w / 2
	for py := int(y); py <= int(y+h); py++ {
		for px := int(x); px <= int(x+w); px++ {
			fx, fy := float64(px)+0.5, float64(py)+0.5
			nearest := math.Min(y+h-r, math.Max(y+r, fy))
			away := math.Hypot(fx-(x+r), fy-nearest) - r
			mask.SetAlpha(px, py, color.Alpha{uint8(255 * math.Min(1, math.Max(0, 0.5-away)))})
		}
	}
	at := image.Pt(int(x), int(y))
	draw.DrawMask(on, image.Rect(at.X, at.Y, int(x+w)+1, int(y+h)+1), picture, image.Point{}, mask, at, draw.Over)
}
