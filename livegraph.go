package main

import (
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/paint"
	"github.com/marrasen/gunim/widget"
)

// speedGraph is gunim's live graph, left out where it has no room, as in
// a column being hidden. Left unpainted, it also asks for no frames, so
// the window can rest.
type speedGraph struct{ *widget.LiveGraph }

// leastGraph is the narrowest a graph is drawn.
const leastGraph = 8

func newSpeedGraph(span int) speedGraph {
	return speedGraph{widget.NewLiveGraph(time.Second, span)}
}

// Paint implements [gunim.Node].
func (g speedGraph) Paint(p *paint.Painter, f gunim.Frame, box geom.Size, kids gunim.Children) {
	// Not <, so a width that is no number is left out too.
	if !(box.W >= leastGraph) {
		return
	}
	g.LiveGraph.Paint(p, f, box, kids)
}
