package art

import (
	"image/color"
	"testing"
)

// The face shows where the veil is lifted, and not where it is down, at
// the tray's smallest size too.
func TestTheVeilCoversTheFace(t *testing.T) {
	for _, size := range []int{16, 32, 256} {
		light := func(c color.NRGBA, cover float32) uint32 {
			r, g, b, _ := Mark(size, c, cover).At(size/2, size/2).RGBA()
			return min(r, g, b) >> 8
		}
		if v := light(Red, 0); v < 200 {
			t.Errorf("at %d, the face behind a lifted veil is only %d bright", size, v)
		}
		if v := light(Green, 1); v > 170 {
			t.Errorf("at %d, the face behind the veil is %d bright", size, v)
		}
	}
}

func BenchmarkMovingVeil(b *testing.B) {
	for b.Loop() {
		for _, p := range []Part{Cloth, Folds} {
			Shape{Part: p, Cover: 0.4, Sway: 0.3}.Coverage(60, 60)
		}
	}
}
