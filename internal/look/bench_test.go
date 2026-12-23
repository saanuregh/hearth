package look

import "testing"

func BenchmarkDraggedLamp(b *testing.B) {
	lights := []Light{{Color: FieldColor(1, 38./360), Share: 60}, {Color: FieldColor(0.95, 318./360), Share: 40}}
	z := Lantern{W: 98, H: 273, Pad: 6, Cap: 72, Base: 58, Gap: 13}
	b.Run("lamp", func(b *testing.B) {
		for b.Loop() {
			Lamp(z.Width(), 150, lights, 0.6, 29, 1)
		}
	})
	b.Run("glow", func(b *testing.B) {
		for b.Loop() {
			z.Glow(150, lights)
		}
	})
}
