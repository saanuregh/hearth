package look

import (
	"image"
	"math"
)

// Lantern is the size of one lamp on a screen: a glass with a cap for its level and name, and a foot that switches.
type Lantern struct {
	W, H float64
	Pad  float64 // between the glass and its light
	Cap  float64 // height of the part the light never enters
	Base float64 // height of the light at its lowest, which is also the switch
	Gap  float64 // to the next lantern
}

// Travel is how far the light moves from its lowest to its highest.
func (l Lantern) Travel() float64 { return l.H - l.Cap - l.Pad - l.Base }

// Width is the width of the light.
func (l Lantern) Width() float64 { return l.W - 2*l.Pad }

// Height is the height of the light at a level from 0 to 100.
func (l Lantern) Height(level float64) float64 { return l.Base + l.Travel()*level/100 }

// Dome is the height of the rounded top of the light. It is flatter when the light is low.
func (l Lantern) Dome(height float64) float64 { return min(l.Width()/2, height-28) }

// Glow paints the light caught in the glass around a light of a height. It ends below the cap, so the text there
// keeps its contrast.
func (l Lantern) Glow(height float64, lights []Light) *image.RGBA {
	img := canvas(l.W, l.H, 1)
	r, foot := l.Width()/2, l.H-l.Pad
	bottom := foot - r
	top := min(bottom, foot-height+r)
	dome := l.Dome(height)
	reach := ends(lights)
	width := img.Rect.Dx()
	// The shape is the same on both sides, so one half is enough.
	fall := func(x, y, dy float64) float64 {
		rim := 0.0
		if height < 2*r {
			rim = foot - height + dome*(1-math.Sqrt(max(0, 1-x/r*(x/r)))) - y
		}
		d := max(0, math.Hypot(x, dy)-r, rim) / 22
		return math.Exp(-d * math.Sqrt(d))
	}
	for j := range img.Rect.Dy() {
		y := float64(j)
		hold := 0.38 * smooth(l.Cap-14, l.Cap+36, y)
		if hold == 0 {
			continue
		}
		c := blend(lights, reach, (foot-y)/height, func(l Light) vec { return l.Color.vec() })
		dy := y - clamp(y, top, bottom)
		line := img.Pix[j*img.Stride : j*img.Stride+width*4]
		for i := range (width + 1) / 2 {
			a := float32(255*hold*fall(float64(i)+0.5-l.W/2, y, dy)) + 0.5
			for _, x := range [2]int{i, width - 1 - i} {
				alpha := clamp32(a+noise[(j*width+x)&16383], 0, 255)
				p := line[x*4 : x*4+4 : x*4+4]
				p[0] = uint8(float32(c[0]) * alpha / 255)
				p[1] = uint8(float32(c[1]) * alpha / 255)
				p[2] = uint8(float32(c[2]) * alpha / 255)
				p[3] = uint8(alpha)
			}
		}
	}
	return img
}

func clamp32(x, low, high float32) float32 { return min(high, max(low, x)) }
