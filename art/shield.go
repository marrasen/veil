// Package art draws Veil's shield, for the tray, the installer and the
// program's icon.
package art

import (
	"image"
	"image/color"

	"golang.org/x/image/vector"
)

// Green is the shield's colour when Veil is protected, and its icon's.
var Green = color.NRGBA{R: 0x2f, G: 0xb3, B: 0x6b, A: 0xff}

// Shield draws the shield in c, size pixels square.
func Shield(size int, c color.NRGBA) image.Image {
	k := float32(size) / 24
	r := vector.NewRasterizer(size, size)
	r.MoveTo(12*k, 1.5*k)
	r.QuadTo(15.5*k, 4*k, 21*k, 4.5*k)
	r.LineTo(21*k, 12*k)
	r.QuadTo(20.5*k, 19.5*k, 12*k, 22.8*k)
	r.QuadTo(3.5*k, 19.5*k, 3*k, 12*k)
	r.LineTo(3*k, 4.5*k)
	r.QuadTo(8.5*k, 4*k, 12*k, 1.5*k)
	r.ClosePath()
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	r.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{})
	// A light check mark on the shield, once there is room for it.
	if size >= 20 {
		ck := vector.NewRasterizer(size, size)
		const w = 2.2
		ck.MoveTo(7.2*k, 12.2*k)
		ck.LineTo(10.6*k, 15.6*k)
		ck.LineTo(16.8*k, 9.0*k)
		ck.LineTo((16.8+w*0.7)*k, (9.0+w*0.7)*k)
		ck.LineTo(10.6*k, (15.6+w)*k)
		ck.LineTo((7.2-w*0.7)*k, (12.2+w*0.7)*k)
		ck.ClosePath()
		ck.Draw(img, img.Bounds(), image.NewUniform(color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xf0}), image.Point{})
	}
	return img
}
