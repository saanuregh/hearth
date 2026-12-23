// Package look holds the colours, sizes and pictures of Hearth's screens. It draws pixels only and
// knows neither devices nor the toolkit that shows them.
package look

import (
	"fmt"
	"math"
	"strconv"
	"sync"
)

// RGB is an sRGB colour with 8 bits per channel.
type RGB struct{ R, G, B uint8 }

func (c RGB) String() string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// ParseRGB reads "#rrggbb".
func ParseRGB(text string) (RGB, error) {
	if len(text) != 7 || text[0] != '#' {
		return RGB{}, fmt.Errorf("colour %q is not of the form #rrggbb", text)
	}
	n, err := strconv.ParseUint(text[1:], 16, 32)
	if err != nil {
		return RGB{}, fmt.Errorf("colour %q is not of the form #rrggbb", text)
	}
	return RGB{uint8(n >> 16), uint8(n >> 8), uint8(n)}, nil
}

// MarshalText writes "#rrggbb".
func (c RGB) MarshalText() ([]byte, error) { return []byte(c.String()), nil }

// UnmarshalText reads "#rrggbb".
func (c *RGB) UnmarshalText(text []byte) (err error) {
	*c, err = ParseRGB(string(text))
	return err
}

func mustRGB(text string) RGB {
	c, err := ParseRGB(text)
	if err != nil {
		panic(err)
	}
	return c
}

type vec [3]float64

func (c RGB) vec() vec { return vec{float64(c.R), float64(c.G), float64(c.B)} }

func (v vec) rgb() RGB {
	return RGB{uint8(clamp(v[0], 0, 255) + 0.5), uint8(clamp(v[1], 0, 255) + 0.5), uint8(clamp(v[2], 0, 255) + 0.5)}
}

func mix(a, b vec, t float64) vec {
	return vec{a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t, a[2] + (b[2]-a[2])*t}
}

func clamp(x, low, high float64) float64 { return min(high, max(low, x)) }

func smooth(a, b, x float64) float64 {
	x = clamp((x-a)/(b-a), 0, 1)
	return x * x * (3 - 2*x)
}

func toLinear(v float64) float64 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func fromLinear(v float64) float64 {
	if v <= 0.0031308 {
		return 12.92 * v
	}
	return 1.055*math.Pow(v, 1/2.4) - 0.055
}

func (c RGB) linear() vec {
	v := c.vec()
	return vec{toLinear(v[0] / 255), toLinear(v[1] / 255), toLinear(v[2] / 255)}
}

// Oklab: lightness, green to red, blue to yellow. Mixing here keeps colours clean.
func (c RGB) lab() vec {
	v := c.linear()
	l := math.Cbrt(0.4122*v[0] + 0.5363*v[1] + 0.0515*v[2])
	m := math.Cbrt(0.2119*v[0] + 0.6807*v[1] + 0.1074*v[2])
	s := math.Cbrt(0.0883*v[0] + 0.2817*v[1] + 0.63*v[2])
	return vec{0.2105*l + 0.7936*m - 0.0041*s, 1.978*l - 2.4286*m + 0.4506*s, 0.0259*l + 0.7828*m - 0.8087*s}
}

func labToLinear(v vec) vec {
	l := v[0] + 0.3963*v[1] + 0.2158*v[2]
	m := v[0] - 0.1056*v[1] - 0.0639*v[2]
	s := v[0] - 0.0895*v[1] - 1.2915*v[2]
	l, m, s = l*l*l, m*m*m, s*s*s
	return vec{4.0767*l - 3.3077*m + 0.231*s, -1.2684*l + 2.6098*m - 0.3413*s, -0.0042*l - 0.7034*m + 1.7076*s}
}

func labToRGB(v vec) RGB {
	c := labToLinear(v)
	for i := range c {
		c[i] = clamp(fromLinear(max(0, c[i])), 0, 1) * 255
	}
	return c.rgb()
}

// fromHue gives a colour of a lightness, chroma and hue in degrees. The chroma shrinks until a screen can show it.
func fromHue(light, chroma, hue float64) vec {
	sin, cos := math.Sincos(hue * math.Pi / 180)
	var v vec
	for k := chroma; k >= 0; k -= 0.004 {
		v = vec{light, k * cos, k * sin}
		c := labToLinear(v)
		if min(c[0], c[1], c[2]) >= -0.001 && max(c[0], c[1], c[2]) <= 1.001 {
			break
		}
	}
	return v
}

// Between mixes two colours the way light changes from one to the other.
func Between(a, b RGB, t float64) RGB { return labToRGB(mix(a.lab(), b.lab(), t)) }

// Difference is how far apart two colours look; below 0.02 they pass for the same.
func Difference(a, b RGB) float64 {
	p, q := a.lab(), b.lab()
	return math.Hypot(p[0]-q[0], math.Hypot(p[1]-q[1], p[2]-q[2]))
}

var (
	warmest = mustRGB("#ff9a3c").vec()
	middle  = mustRGB("#ffe2bd").vec()
	coolest = mustRGB("#cfe0ff").vec()
)

// White is the white of a warmth from 0, warm, to 1, cool.
func White(warmth float64) RGB {
	if warmth < 0.5 {
		return mix(warmest, middle, warmth*2).rgb()
	}
	return mix(middle, coolest, warmth*2-1).rgb()
}

// Warmth finds the white nearest to a colour, and how far that white is from it.
func Warmth(c RGB) (warmth, distance float64) {
	distance = math.Inf(1)
	for i := range 101 {
		w := float64(i) / 100
		if d := Difference(White(w), c); d < distance {
			warmth, distance = w, d
		}
	}
	return warmth, distance
}

// FieldColor is the colour at a place of the colour field: hue downwards, from pale on the left to strong on the right.
func FieldColor(x, y float64) RGB {
	return labToRGB(fromHue(0.88-0.14*x, 0.02+0.14*x, y*360))
}

const fieldColumns, fieldRows = 32, 72

var fieldColors = sync.OnceValue(func() []vec {
	labs := make([]vec, 0, (fieldRows+1)*(fieldColumns+1))
	for j := range fieldRows + 1 {
		for i := range fieldColumns + 1 {
			labs = append(labs, FieldColor(float64(i)/fieldColumns, float64(j)/fieldRows).lab())
		}
	}
	return labs
})

// FieldPlace is the place on the colour field that looks most like a colour.
func FieldPlace(c RGB) (x, y float64) {
	want, best := c.lab(), math.Inf(1)
	for i, v := range fieldColors() {
		// Hue matters more than lightness, because the field shows one lightness per column.
		d := (v[0]-want[0])*(v[0]-want[0])/4 + (v[1]-want[1])*(v[1]-want[1]) + (v[2]-want[2])*(v[2]-want[2])
		if d < best {
			best = d
			x, y = float64(i%(fieldColumns+1))/fieldColumns, float64(i/(fieldColumns+1))/fieldRows
		}
	}
	return x, y
}
