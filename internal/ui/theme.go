package ui

import (
	_ "embed"
	"fmt"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/look"
)

//go:embed fonts/clock.ttf
var clockFont []byte

//go:embed fonts/figures.ttf
var figuresFont []byte

//go:embed fonts/words.ttf
var wordsFont []byte

//go:embed fonts/icons.ttf
var iconsFont []byte

// The families of the screens' fonts.
const (
	clockFamily = "Hearth Clock"
	figures     = "Hearth Figures"
	words       = "Hearth Words"
	glyphs      = "Hearth Icons"
)

// registerFonts makes the fonts known, once.
var registerFonts = sync.OnceValue(func() error {
	for _, f := range []struct {
		family string
		data   []byte
	}{{clockFamily, clockFont}, {figures, figuresFont}, {words, wordsFont}, {glyphs, iconsFont}} {
		if err := ui.RegisterFont(f.data, f.family); err != nil {
			return fmt.Errorf("font %s: %w", f.family, err)
		}
	}
	return nil
})

func paint(c look.RGB) s.Color { return s.RGB(c.R, c.G, c.B) }

var (
	cream = paint(look.Cream)
	soft  = paint(look.Soft)
	faint = paint(look.Faint)
	alarm = paint(look.Alarm)
	dark  = paint(look.Dark)
	ink   = paint(look.Ink)
	dead  = paint(look.Dead)
	night = paint(look.Night)

	offFill, offLine = s.RGBA(255, 255, 255, 0.045), s.RGBA(255, 255, 255, 0.24)
	quiet            = s.RGBA(255, 255, 255, 0.24)
	pale             = s.RGBA(255, 255, 255, 0.4)  // bars that are not chosen, readable on every sky
	field            = s.RGBA(255, 255, 255, 0.11) // where one types
	touched          = s.RGBA(255, 255, 255, 0.08)
)

var (
	glass    = ui.LinearGradient{Angle: 180, From: s.RGBA(255, 255, 255, 0.2), To: s.RGBA(255, 255, 255, 0.12)}
	glassLit = ui.LinearGradient{Angle: 180, From: s.RGBA(255, 255, 255, 0.3), To: s.RGBA(255, 255, 255, 0.22)}
)

func theme() *ui.Theme {
	t := ui.DarkTheme()
	t.Background, t.Text, t.TextMuted = night, cream, soft
	t.Accent, t.AccentText, t.Focus = cream, dark, s.Hex("#9cc2ff")
	t.FocusRingWidth, t.FocusRingOffset = 3, 2
	t.Font, t.FontSize = words, small
	t.DisableAutoDimming = true
	t.Selection = s.RGBA(156, 194, 255, 0.35)
	return t
}
