package look

// The colours of the screens.
var (
	Cream = mustRGB("#f4efe5") // text and main buttons
	Soft  = mustRGB("#c3beb4") // second text
	Faint = mustRGB("#969188") // arrows and past days
	Alarm = mustRGB("#ffc24a") // trouble and danger
	Dark  = mustRGB("#140b06") // text on light
	Ink   = mustRGB("#1b1204") // text on yellow
	Dead  = mustRGB("#7b766d") // outline of what does not answer
	Night = mustRGB("#0b0a0e") // behind everything
	Bulb  = mustRGB("#ffeedd") // the light of a thing that only switches
)

// TextWidth is about how wide a semibold text is at a font size.
func TextWidth(text string, size float64) float64 {
	sum := 0
	for _, r := range text {
		w, ok := widths[r]
		if !ok {
			w = 700
		}
		sum += w
	}
	return float64(sum) * size / 1000
}

// NameFits reports whether a name fits on a lamp of the first screen; with three lamps each is narrower.
func NameFits(name string, three bool) bool {
	if three {
		return TextWidth(name, 16) <= 62
	}
	return TextWidth(name, 18) <= 88
}
