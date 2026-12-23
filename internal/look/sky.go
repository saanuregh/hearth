package look

import (
	"image"
	"math"
)

// Sky is what stands behind a screen.
type Sky string

// The weather by day and by night. NoSky is a screen without a forecast or a connection.
const (
	Clear  Sky = "clear"
	Partly Sky = "partly"
	Cloud  Sky = "cloud"
	Rain   Sky = "rain"
	Fog    Sky = "fog"
	NoSky  Sky = ""
)

type scene struct {
	sky   Sky
	night bool
}

func colors(of ...string) (c [4]vec) {
	for i, text := range of {
		c[i] = mustRGB(text).linear()
	}
	return c
}

// The wall's colour from the top down.
var walls = map[scene][4]vec{
	{Clear, false}:  colors("#214a68", "#1a3546", "#131f28", "#0d1318"),
	{Clear, true}:   colors("#151d35", "#111627", "#0d0e16", "#0b0a0e"),
	{Partly, false}: colors("#2a4c63", "#203846", "#162128", "#0e1418"),
	{Partly, true}:  colors("#171f36", "#131828", "#0e0f17", "#0b0a0e"),
	{Cloud, false}:  colors("#3f4a55", "#2f3841", "#1e2429", "#14181b"),
	{Cloud, true}:   colors("#272c37", "#1d212a", "#13151b", "#0c0c10"),
	{Rain, false}:   colors("#343e49", "#272f38", "#191e24", "#101316"),
	{Rain, true}:    colors("#242b34", "#1b2128", "#12161a", "#0b0d10"),
	{Fog, false}:    colors("#475055", "#343c41", "#20262a", "#15191c"),
	{Fog, true}:     colors("#2b3138", "#21262c", "#15181c", "#0d0f11"),
	{NoSky, false}:  colors("#17181b", "#141517", "#101113", "#0d0d0f"),
	{NoSky, true}:   colors("#17181b", "#141517", "#101113", "#0d0d0f"),
}

// Gleam is the light one lamp throws on the wall: a column from Top to Bottom at X.
type Gleam struct {
	X, Top, Bottom, Reach float64
	Color                 RGB
	Strength              float64
}

// Wall paints the background of a screen: the sky's colour falling to near black, and the light of the lamps on it.
func Wall(w, h float64, sky Sky, night bool, gleams []Gleam, scale float64) *image.RGBA {
	const cell = 9
	stops := wallOf(sky, night)
	columns, rows := int(math.Ceil(w/cell))+2, int(math.Ceil(h/cell))+2
	grid := make([]float32, columns*rows*3)
	lamps := make([]vec, len(gleams))
	for i, g := range gleams {
		c := g.Color.linear()
		for q := range c {
			lamps[i][q] = math.Pow(c[q], 1.25)
		}
	}
	at := [4]float64{0, 0.4 * h, 0.72 * h, h}
	for j := range rows {
		y := float64(j * cell)
		n := 0
		for n < 2 && y > at[n+1] {
			n++
		}
		base := mix(stops[n], stops[n+1], smooth(at[n], at[n+1], y))
		for i := range columns {
			c := base
			for n, g := range gleams {
				d := math.Hypot(float64(i*cell)-g.X, y-clamp(y, g.Top, g.Bottom)) / g.Reach
				k := g.Strength / math.Pow(1+d*d, 1.6)
				for q := range c {
					c[q] += lamps[n][q] * k
				}
			}
			for q := range c {
				grid[(j*columns+i)*3+q] = float32(fromLinear(c[q]) * 255)
			}
		}
	}
	img := canvas(w, h, scale)
	width := img.Rect.Dx()
	step := float32(1 / scale / cell)
	for j := range img.Rect.Dy() {
		y := float32(j) * step
		row := int(y)
		v := y - float32(row)
		line := img.Pix[j*img.Stride : j*img.Stride+width*4]
		for i := range width {
			x := float32(i) * step
			column := int(x)
			u := x - float32(column)
			a := grid[(row*columns+column)*3:]
			b := grid[((row+1)*columns+column)*3:]
			e := noise[(i*13+j*977)&16383] + 0.5
			p := line[i*4 : i*4+4 : i*4+4]
			for q := range 3 {
				p[q] = toByte((a[q]*(1-u)+a[q+3]*u)*(1-v) + (b[q]*(1-u)+b[q+3]*u)*v + e)
			}
			p[3] = 255
		}
	}
	return img
}

// The dark seas of the Moon with north up: centre, radii and depth.
var seas = [][5]float64{
	{-0.28, -0.5, 0.29, 0.27, 0.9}, {0.26, -0.45, 0.18, 0.17, 0.9}, {0.44, -0.13, 0.21, 0.18, 1}, {0.8, -0.28, 0.08, 0.12, 0.8},
	{0.7, 0.1, 0.13, 0.18, 0.8}, {0.48, 0.27, 0.09, 0.09, 0.6}, {-0.68, -0.12, 0.2, 0.42, 0.8}, {-0.58, 0.4, 0.11, 0.11, 0.8},
	{-0.24, 0.36, 0.22, 0.17, 0.75}, {-0.35, 0.02, 0.26, 0.2, 0.55},
}

func sea(x, y float64) float64 {
	k := 1.0
	for _, s := range seas {
		k *= 1 - s[4]*smooth(1.7, 0.25, math.Hypot((x-s[0])/s[2], (y-s[1])/s[3]))
	}
	return 1 - k
}

// pill is a cloud or a drop: a rounded bar with a colour at its top and one at its foot, in parts of 72 of the
// sun's diameter from its centre.
type pill struct {
	x, y, w, h  float64
	top, bottom vec
}

// cover is how much of a pixel the bar hides, for a pixel of a size at a place.
func (p pill) cover(x, y, pixel float64) float64 {
	r := p.h / 2
	if p.w < p.h {
		r = p.w / 2
	}
	dx := x - clamp(x, p.x+r, p.x+p.w-r)
	dy := y - clamp(y, p.y+r, p.y+p.h-r)
	return clamp((r-math.Hypot(dx, dy))/pixel+0.5, 0, 1)
}

func cloudsOf(sky Sky, night bool) []pill {
	c := func(text string) vec { return mustRGB(text).vec() }
	back := [2]vec{c("#aab4bf"), c("#8590a0")}
	front := [2]vec{c("#ccd3da"), c("#929dab")}
	if night {
		back = [2]vec{c("#7a8395"), c("#5a6273")}
		front = [2]vec{c("#949dae"), c("#636b7c")}
	}
	switch sky {
	case Partly:
		return []pill{{-34, 13, 62, 24, front[0], front[1]}}
	case Cloud:
		return []pill{{-10, -9, 56, 26, back[0], back[1]}, {-46, 7, 84, 31, front[0], front[1]}}
	case Rain:
		drop := c("#b9c8e6")
		return []pill{
			{-10, -21, 56, 26, back[0], back[1]}, {-46, -5, 84, 31, front[0], front[1]},
			{-28, 33, 5, 18, drop, drop}, {-8, 33, 5, 18, drop, drop}, {12, 33, 5, 18, drop, drop},
		}
	}
	return nil
}

// SkyBox is how much larger the picture of the sky is than the sun or moon in it.
const SkyBox = 3.2

// Heaven paints the real sun or moon, veiled by what the weather puts in front of it. lit is the lit part of the moon;
// a waning moon is lit from the other side.
func Heaven(diameter float64, sky Sky, night bool, lit float64, waning bool, scale float64) *image.RGBA {
	img := canvas(diameter*SkyBox, diameter*SkyBox, scale)
	size := img.Rect.Dx()
	centre, r := float64(size)/2, diameter*scale/2
	halo := vec{255, 246, 228}
	strength := map[Sky]float64{Clear: 0.34, Fog: 0.3, Partly: 0.26, Cloud: 0.08, Rain: 0.05}[sky]
	if night {
		halo = vec{201, 214, 255}
		strength = map[Sky]float64{Clear: 0.06 + 0.11*lit, Fog: 0.1, Partly: 0.1, Cloud: 0.08, Rain: 0.05}[sky]
	}
	clouds := cloudsOf(sky, night)
	unit := diameter * scale / 72
	for j := range size {
		for i := range size {
			x, y := (float64(i)+0.5-centre)/r, (float64(j)+0.5-centre)/r
			d := math.Hypot(x, y)
			color := halo
			alpha := strength / math.Pow(1+(d/1.25)*(d/1.25), 1.5) * smooth(3.2, 1.3, d)
			if disc := clamp((1-d)*r+0.5, 0, 1); disc > 0 {
				cover := disc
				switch sky {
				case Fog:
					cover *= 1 - 0.82*smooth(-0.35, 1.05, y)
				case Cloud:
					cover *= 0.5
				case Rain:
					cover *= 0.22
				}
				all := cover + alpha*(1-cover)
				color, alpha = mix(color, face(x, y, d, sky, night, lit, waning), cover/all), all
			}
			for _, c := range clouds {
				px, py := x*36, y*36
				if k := c.cover(px, py, 1/unit); k > 0 {
					all := k + alpha*(1-k)
					color, alpha = mix(color, mix(c.top, c.bottom, clamp((py-c.y)/c.h, 0, 1)), k/all), all
				}
			}
			a := clamp(alpha*255+float64(noise[(i*7+j*131)&16383])+0.5, 0, 255)
			p := img.Pix[j*img.Stride+i*4:]
			for q := range 3 {
				p[q] = uint8(clamp(color[q], 0, 255) * a / 255)
			}
			p[3] = uint8(a)
		}
	}
	return img
}

func face(x, y, d float64, sky Sky, night bool, lit float64, waning bool) vec {
	if !night {
		if sky == Clear || sky == Partly {
			return mix(vec{255, 247, 222}, vec{255, 222, 150}, d*d)
		}
		return mix(vec{255, 240, 200}, vec{244, 216, 160}, d*d)
	}
	edge := 1.0
	if lit <= 0.99 {
		side := x
		if waning {
			side = -x
		}
		edge = smooth(-0.04, 0.04, side-(1-2*lit)*math.Sqrt(max(0, 1-y*y)))
	}
	ground := mix(vec{245, 240, 228}, vec{198, 199, 204}, sea(x, y))
	shade := 1 - 0.1*d*d*d*d
	return mix(vec{32, 38, 56}, vec{ground[0] * shade, ground[1] * shade, ground[2] * shade}, edge)
}

// Whites paints the strip of whites from warm to cool.
func Whites(w, h, scale float64) *image.RGBA {
	img := canvas(w, h, scale)
	width := img.Rect.Dx()
	for i := range width {
		c := White(float64(i) / float64(max(1, width-1))).vec()
		for j := range img.Rect.Dy() {
			e := noise[(i*7+j*131)&16383] + 0.5
			p := img.Pix[j*img.Stride+i*4:]
			p[0], p[1], p[2], p[3] = toByte(float32(c[0])+e), toByte(float32(c[1])+e), toByte(float32(c[2])+e), 255
		}
	}
	return img
}

// Field paints every colour a lamp can make, laid out as FieldColor says.
func Field(w, h, scale float64) *image.RGBA {
	const columns, rows = 16, 72
	var grid [rows + 1][columns + 1]vec
	for j := range grid {
		for i := range grid[j] {
			grid[j][i] = FieldColor(float64(i)/columns, float64(j)/rows).vec()
		}
	}
	img := canvas(w, h, scale)
	width, height := img.Rect.Dx(), img.Rect.Dy()
	for j := range height {
		y := float64(j) / float64(max(1, height-1)) * rows
		b := min(rows-1, int(y))
		for i := range width {
			x := float64(i) / float64(max(1, width-1)) * columns
			a := min(columns-1, int(x))
			c := mix(mix(grid[b][a], grid[b][a+1], x-float64(a)), mix(grid[b+1][a], grid[b+1][a+1], x-float64(a)), y-float64(b)).rgb()
			p := img.Pix[j*img.Stride+i*4:]
			p[0], p[1], p[2], p[3] = c.R, c.G, c.B, 255
		}
	}
	return img
}

func wallOf(sky Sky, night bool) [4]vec {
	if stops, ok := walls[scene{sky, night}]; ok {
		return stops
	}
	return walls[scene{Cloud, night}]
}

// WallTop is the colour at the top of a wall.
func WallTop(sky Sky, night bool) RGB {
	top := wallOf(sky, night)[0]
	of := func(v float64) uint8 { return uint8(math.Round(fromLinear(v) * 255)) }
	return RGB{of(top[0]), of(top[1]), of(top[2])}
}
