package look

import (
	"flag"
	"image"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "write the reference pictures anew; compare them with the old ones by eye")

// TestPaintMatchesReference compares every painter with a small picture that was compared with the design by eye.
func TestPaintMatchesReference(t *testing.T) {
	violet, coral := FieldColor(0.95, 318./360), FieldColor(1, 38./360)
	mixed := []Light{{Color: coral, Share: 60}, {Color: violet, Share: 40}}
	lantern := Lantern{W: 98, H: 273, Pad: 6, Cap: 72, Base: 58, Gap: 13}
	for name, img := range map[string]*image.RGBA{
		"lamp-white":  Lamp(86, 120, []Light{{Color: White(0.1), Share: 100}}, 0.45, 29, 1),
		"lamp-colour": Lamp(86, 160, []Light{{Color: violet, Share: 100}}, 0.6, 29, 1),
		"lamp-mixed":  Lamp(86, 160, mixed, 0.6, 29, 1),
		"lamp-low":    Lamp(86, 60, mixed, 0.01, 29, 1),
		"glow":        lantern.Glow(150, mixed),
		"wall-night":  Wall(180, 390, Clear, true, nil, 0.5),
		"wall-day":    Wall(180, 390, Clear, false, nil, 0.5),
		"wall-rain":   Wall(180, 390, Rain, false, nil, 0.5),
		"moon-full":   Heaven(40, Clear, true, 1, false, 1),
		"moon-waxing": Heaven(40, Clear, true, 0.3, false, 1),
		"moon-waning": Heaven(40, Clear, true, 0.3, true, 1),
		"sun":         Heaven(40, Clear, false, 0, false, 1),
		"partly":      Heaven(40, Partly, false, 0, false, 1),
		"cloud":       Heaven(40, Cloud, true, 0.8, false, 1),
		"rain":        Heaven(40, Rain, false, 0, false, 1),
		"fog":         Heaven(40, Fog, false, 0, false, 1),
		"whites":      Whites(120, 23, 1),
		"field":       Field(90, 135, 1),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			file := filepath.Join("testdata", name+".png")
			if *update {
				writePicture(t, file, img)
				return
			}
			if worst, mean := apart(t, img, readPicture(t, file)); worst > 6 || mean > 0.5 {
				t.Errorf("it differs by up to %d and by %.2f on average; look at both, and run with -update if the new one is right", worst, mean)
			}
		})
	}
}

func writePicture(t *testing.T, file string, img image.Image) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func readPicture(t *testing.T, file string) *image.RGBA {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	out := image.NewRGBA(img.Bounds())
	draw.Draw(out, out.Bounds(), img, img.Bounds().Min, draw.Src)
	return out
}

func apart(t *testing.T, a, b *image.RGBA) (worst int, mean float64) {
	t.Helper()
	if a.Bounds().Size() != b.Bounds().Size() {
		t.Fatalf("it is %v, and the reference %v", a.Bounds().Size(), b.Bounds().Size())
	}
	sum := 0
	for i := range a.Pix {
		d := int(math.Abs(float64(a.Pix[i]) - float64(b.Pix[i])))
		worst, sum = max(worst, d), sum+d
	}
	return worst, float64(sum) / float64(len(a.Pix))
}
