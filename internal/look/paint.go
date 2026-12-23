package look

import (
	"image"
	"math"
	"math/rand/v2"
	"slices"
	"sync"
)

// noise hides the bands of slow gradients. Its seed is fixed, so a picture is always the same.
var noise = func() (n [16384]float32) {
	r := rand.New(rand.NewPCG(1, 2))
	for i := range n {
		n[i] = float32((r.Float64() + r.Float64() - 1) * 0.9)
	}
	return n
}()

func canvas(w, h, scale float64) *image.RGBA {
	return image.NewRGBA(image.Rect(0, 0, max(1, int(math.Round(w*scale))), max(1, int(math.Round(h*scale)))))
}

func toByte(v float32) uint8 {
	switch {
	case v <= 0:
		return 0
	case v >= 255:
		return 255
	}
	return uint8(v)
}

// The steps of a lamp's light from the bulb outwards: near white, then the colour, then deeper, with the hue
// sinking to red or blue. Each has a place, a lightness, a chroma and a turn of the hue.
var rampSteps = [4][4]float64{{0, 0.97, 0.03, -9}, {0.33, 0.89, 0.088, -4}, {0.68, 0.775, 0.148, 2}, {1, 0.63, 0.158, 10}}

// The lightness of the same steps for a white lamp.
var paleSteps = [4]float64{0.99, 0.975, 0.945, 0.89}

type ramp [65]vec

var ramps = struct {
	sync.Mutex
	of map[RGB]*ramp
}{of: map[RGB]*ramp{}}

func rampOf(c RGB) *ramp {
	ramps.Lock()
	defer ramps.Unlock()
	if r := ramps.of[c]; r != nil {
		return r
	}
	lab := c.lab()
	chroma := math.Hypot(lab[1], lab[2])
	hue := math.Mod(math.Atan2(lab[2], lab[1])*180/math.Pi+360, 360)
	strength := min(1.1, chroma/0.135)
	k := min(1, strength)
	sink := -1.0
	if hue >= 110 && hue < 264 {
		sink = 1
	}
	lift := 0.13 * math.Exp(-math.Pow((hue-100)/32, 2)) // yellow turns to mustard unless it stays light
	r := new(ramp)
	for i := range r {
		u := float64(i) / 64
		n := 0
		for n < 2 && u > rampSteps[n+1][0] {
			n++
		}
		a, b := rampSteps[n], rampSteps[n+1]
		x := (u - a[0]) / (b[0] - a[0])
		t := (x + x*x*(3-2*x)) / 2
		from := paleSteps[n] + (a[1]-paleSteps[n])*k
		to := paleSteps[n+1] + (b[1]-paleSteps[n+1])*k
		r[i] = fromHue(from+(to-from)*t+lift*u*k, (a[2]+(b[2]-a[2])*t)*strength, hue+sink*(a[3]+(b[3]-a[3])*t))
	}
	if len(ramps.of) > 256 {
		clear(ramps.of)
	}
	ramps.of[c] = r
	return r
}

// Light is one lamp of a lantern: its colour and its share of the lantern's light.
type Light struct {
	Color RGB
	Share float64
}

// ends says how far up each lamp of a group reaches, as a part of the whole.
func ends(lights []Light) []float64 {
	sum, at := 0.0, 0.0
	for _, l := range lights {
		sum += l.Share
	}
	out := make([]float64, len(lights))
	for i, l := range lights {
		at += l.Share
		out[i] = at / max(sum, 1e-9)
	}
	return out
}

// blend mixes the colours of a group's lamps at a height from 0 to 1. reach is what ends gave.
func blend(lights []Light, reach []float64, up float64, color func(Light) vec) vec {
	c := color(lights[0])
	for i := 1; i < len(lights); i++ {
		c = mix(c, color(lights[i]), smooth(reach[i-1]-0.3, reach[i-1]+0.3, up))
	}
	return c
}

// across is the number of steps from the bulb outwards.
const across = 96

// shades are the colours in a lamp, by the step upwards and then by the step outwards.
type shades struct {
	lights []Light
	up     int
	table  []float32
}

// recent keeps the last shades: while a finger drags a lamp its colours stay the same.
var recent struct {
	sync.Mutex
	shades []*shades
}

func shadesOf(lights []Light) *shades {
	recent.Lock()
	defer recent.Unlock()
	for _, s := range recent.shades {
		if slices.Equal(s.lights, lights) {
			return s
		}
	}
	s := &shades{lights: slices.Clone(lights)}
	if len(lights) > 1 {
		s.up = 40
	}
	reach := ends(lights)
	s.table = make([]float32, (s.up+1)*(across+1)*3)
	for t := range s.up + 1 {
		for u := range across + 1 {
			k := float64(u) / across * 64
			f := min(63, int(k))
			at := func(l Light) vec { r := rampOf(l.Color); return mix(r[f], r[f+1], k-float64(f)) }
			c := labToLinear(blend(lights, reach, float64(t)/float64(max(1, s.up)), at))
			for q := range 3 {
				s.table[(t*(across+1)+u)*3+q] = float32(fromLinear(max(0, c[q])) * 255)
			}
		}
	}
	if len(recent.shades) >= 16 {
		recent.shades = slices.Delete(recent.shades, 0, 1)
	}
	recent.shades = append(recent.shades, s)
	return s
}

// Lamp paints the light in a lantern, w by h at a level from 0 to 1. The bulb sits at the foot, at most bulb
// above it. The lamps of a group follow each other upwards.
func Lamp(w, h float64, lights []Light, level, bulb, scale float64) *image.RGBA {
	colours := shadesOf(lights)
	up, table := colours.up, colours.table
	img := canvas(w, h, scale)
	width, height := img.Rect.Dx(), img.Rect.Dy()
	r := float32(width) / 2
	foot := float32(height) - min(r*1.16, float32(bulb*scale))
	above := max(r*1.5, foot)
	low := float32(0.3 * (1 - level) * (1 - level))
	for j := range height {
		y := float32(j) + 0.5
		dy := (y - foot) / (r * 1.75)
		if y < foot {
			dy = (y - foot) / above
		}
		row := int((1-y/float32(height))*float32(up)+0.5) * (across + 1)
		line := img.Pix[j*img.Stride : j*img.Stride+width*4]
		for i := range width {
			dx := (float32(i) + 0.5 - r) / (r * 1.95)
			u := min(1, low+(1-low)*float32(math.Sqrt(float64(dx*dx+dy*dy)))) * across
			f := min(across-1, int(u))
			g := u - float32(f)
			a := table[(row+f)*3 : (row+f)*3+6 : (row+f)*3+6]
			e := noise[(i*7+j*131)&16383] + 0.5
			p := line[i*4 : i*4+4 : i*4+4]
			p[0] = toByte(a[0] + (a[3]-a[0])*g + e)
			p[1] = toByte(a[1] + (a[4]-a[1])*g + e)
			p[2] = toByte(a[2] + (a[5]-a[2])*g + e)
			p[3] = 255
		}
	}
	return img
}
