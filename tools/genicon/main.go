// Command genicon writes Veil's icon as a PNG, for go-winres to build
// into Veil.exe:
//
//	go run ./tools/genicon winres/icon.png
//	go run github.com/tc-hib/go-winres@v0.3.3 make
package main

import (
	"image/png"
	"log"
	"os"

	"github.com/marrasen/veil/art"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: genicon out.png")
	}
	f, err := os.Create(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	if err := png.Encode(f, art.Mark(256, art.Green, 1)); err != nil {
		log.Fatal(err)
	}
	if err := f.Close(); err != nil {
		log.Fatal(err)
	}
}
