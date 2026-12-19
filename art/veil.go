// Package art draws Veil's mark, for the window, the tray, the installer
// and the program's icon: a hooded figure behind a veil. The veil is down
// over the face while Veil protects you, and lifted when it doesn't.
package art

import (
	"image"
	"image/color"
	"math"
)

// The mark's colours: protected, connecting and off.
var (
	Green = color.NRGBA{R: 0x2f, G: 0xb3, B: 0x6b, A: 0xff}
	Amber = color.NRGBA{R: 0xe0, G: 0xa1, B: 0x2b, A: 0xff}
	Red   = color.NRGBA{R: 0xe5, G: 0x48, B: 0x4d, A: 0xff}
)

// Part is one of the mark's layers, from the back to the front.
type Part uint8

// The layers: the hood, the dark inside it, the face, the veil, and the
// light on the veil's folds.
const (
	Hood Part = iota
	Inside
	Face
	Cloth
	Folds
	parts
)

// Shape is one layer of the mark as a mask, which gunim's painter tints.
type Shape struct {
	Part Part
	// Cover is how far the veil is down, from 0 to 1, and Sway how far
	// along its swaying it is, in turns.
	Cover, Sway float32
}

// Settled says the shape may be kept: it isn't one on the way between two
// others.
func (s Shape) Settled() bool {
	return s.Part <= Face || s.Sway == 0 && (s.Cover == 0 || s.Cover == 0.5 || s.Cover == 1)
}

// column is what the mark's edges are at one x, on a grid of 24: how far
// from the middle it is, how low the hood hangs, and the veil.
type column struct{ dx, edge, hem float64 }

// Coverage draws the layer w by h pixels large.
func (s Shape) Coverage(w, h int) []byte {
	if w <= 0 || h <= 0 {
		return nil
	}
	const n = 4 // samples each way in a pixel
	out := make([]byte, w*h)
	k := 24 / float64(min(w, h))
	ox, oy := (24-float64(w)*k)/2, (24-float64(h)*k)/2
	cover, turn := float64(s.Cover), 2*math.Pi*float64(s.Sway)
	cols := make([]column, w*n)
	for i := range cols {
		dx := ox + (float64(i)+0.5)/n*k - 12
		cols[i] = column{
			dx: dx,
			// The bottom edge hangs in folds.
			edge: 21.9 + 0.8*math.Cos(dx*math.Pi/3.2),
			// Lifted, the veil's edge rests over the brow; down, it is
			// past the bottom edge.
			hem: 5.2 + 18.4*cover + (1-cover)*dx*dx*0.05 + 0.7*math.Cos(dx*math.Pi/3.2+turn),
		}
	}
	sums := make([]float64, w)
	for y := range h {
		clear(sums)
		for j := range n {
			at := oy + (float64(y)+(float64(j)+0.5)/n)*k
			wide := half(at)
			for i, c := range cols {
				if math.Abs(c.dx) < wide && at <= c.edge {
					sums[i/n] += s.at(c, at, wide, turn)
				}
			}
		}
		for x, sum := range sums {
			out[y*w+x] = uint8(sum/(n*n)*255 + 0.5)
		}
	}
	return out
}

// half is how wide the hood is to each side at height y.
func half(y float64) float64 {
	const top, brow = 1.2, 9.5
	switch {
	case y <= top:
		return 0
	case y < brow:
		t := (brow - y) / (brow - top)
		return 7.4 * math.Sqrt(1-t*t)
	}
	return 7.4 + 2.6*math.Pow((y-brow)/12.5, 1.6)
}

// at is how much of the layer is in column c at height y, from 0 to 1,
// where the hood is wide to each side.
func (s Shape) at(c column, y, wide, turn float64) float64 {
	oval := func(mid, rx, ry float64) float64 {
		if ex, ey := c.dx/rx, (y-mid)/ry; ex*ex+ey*ey < 1 {
			return 1
		}
		return 0
	}
	switch s.Part {
	case Hood:
		return 1
	case Inside:
		return oval(12.2, 5.1, 6.3)
	case Face:
		return oval(12.4, 3.5, 4.3)
	}
	if y > c.hem {
		return 0
	}
	if s.Part == Cloth {
		return 1
	}
	// The folds spread from the crown to the edge, fainter at the top.
	f := 0.5 + 0.5*math.Cos(c.dx/wide*3*math.Pi+turn)
	return f * f * min(max((y-2.5)/7, 0), 1)
}

// Tint is the colour of a layer of a mark in c.
func Tint(p Part, c color.NRGBA) color.NRGBA {
	mix := func(to uint8, by float64, alpha uint8) color.NRGBA {
		m := func(v uint8) uint8 { return uint8(float64(v)*(1-by) + float64(to)*by + 0.5) }
		return color.NRGBA{R: m(c.R), G: m(c.G), B: m(c.B), A: alpha}
	}
	switch p {
	case Hood:
		return mix(0, 0.12, 0xff)
	case Inside:
		return mix(0, 0.78, 0xff)
	case Face:
		return color.NRGBA{R: 0xff, G: 0xf6, B: 0xe8, A: 0xff}
	case Cloth:
		return mix(0, 0.05, 0xd8)
	}
	return color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x60}
}

// Layers calls draw with each layer of a mark in c and its colour, from
// the back to the front.
func Layers(c color.NRGBA, cover, sway float32, draw func(Shape, color.NRGBA)) {
	for p := range parts {
		s := Shape{Part: p}
		if p >= Cloth {
			s.Cover, s.Sway = cover, sway
		}
		draw(s, Tint(p, c))
	}
}

// Mark draws the mark in c, size pixels square, its veil down as far as
// cover says.
func Mark(size int, c color.NRGBA, cover float32) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	// The hood is the outline; what is over it is inside it.
	Layers(c, cover, 0, func(s Shape, c color.NRGBA) {
		for i, v := range s.Coverage(size, size) {
			px := img.Pix[i*4 : i*4+4]
			if s.Part == Hood {
				px[0], px[1], px[2], px[3] = c.R, c.G, c.B, v
				continue
			}
			a := float64(v) / 255 * float64(c.A) / 255
			if px[3] > 0 {
				// Along the outline both layers cover the same part of
				// the pixel.
				a = min(a*255/float64(px[3]), float64(c.A)/255)
			}
			for j, to := range [3]uint8{c.R, c.G, c.B} {
				px[j] = uint8(float64(px[j])*(1-a) + float64(to)*a + 0.5)
			}
		}
	})
	return img
}
