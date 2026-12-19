package main

import (
	"fmt"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/anim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/paint"
	"github.com/marrasen/gunim/widget"

	"github.com/marrasen/veil/engine"
)

// A download's health: how well it can be had from the peers Veil is
// connected to, as bars like a phone's signal and a word.

// health is the level to show: a download that waits for the VPN has none.
func (t *tableItem) health() engine.HealthLevel {
	if s := t.state(); s != dlRunning && s != dlFinding {
		return engine.HealthUnknown
	}
	return t.Health.Level
}

func healthWord(l engine.HealthLevel) string {
	switch l {
	case engine.HealthChecking:
		return "Checking"
	case engine.HealthNone:
		return "No peers"
	case engine.HealthPoor:
		return "Poor"
	case engine.HealthFair:
		return "Fair"
	case engine.HealthGood:
		return "Good"
	case engine.HealthGreat:
		return "Great"
	}
	return ""
}

// healthLook is how many of the four bars are lit, and their colour.
func healthLook(l engine.HealthLevel) (bars int, ink inkToken) {
	switch l {
	case engine.HealthPoor:
		return 1, badInk
	case engine.HealthFair:
		return 2, warnInk
	case engine.HealthGood:
		return 3, goodInk
	case engine.HealthGreat:
		return 4, goodInk
	case engine.HealthNone:
		return 0, badInk
	}
	return 0, faintInk
}

// healthSays explains a level.
func healthSays(l engine.HealthLevel, h engine.Health) string {
	peers := plural(h.Peers, "connected peer", "connected peers")
	switch l {
	case engine.HealthUnknown:
		return "Health shows while a download runs"
	case engine.HealthChecking:
		return "Looking for peers that have it"
	case engine.HealthNone:
		return "Nobody who has it has answered for 2 minutes. It goes on looking."
	case engine.HealthPoor:
		// Never 100%: something is missing.
		return fmt.Sprintf("Only %d%% of it can be had from the %s. It can't finish until someone with the rest comes.", min(int(h.Reach*100), 99), peers)
	case engine.HealthFair:
		if h.Seeds == 0 {
			return "None of the " + peers + " has all of it, but together they do"
		}
	}
	return fmt.Sprintf("%d of %s %s all of it", h.Seeds, peers, map[bool]string{true: "has", false: "have"}[h.Seeds == 1])
}

// healthCell is four bars and a word.
type healthCell struct {
	anim.Group
	says *widget.Label
	ink  inkToken
	// lit is how far each bar is lit.
	lit [4]*anim.Float
	// shown says there is anything to show.
	shown bool
}

// The bars' measures.
const (
	healthBar  = 3
	healthGap  = 2
	healthHigh = 14
	healthWide = 4*healthBar + 3*healthGap
)

func newHealthCell() *healthCell {
	c := &healthCell{says: widget.NewLabel("–"), ink: faintInk}
	c.says.Size, c.says.MaxLines, c.says.Fades = smallText, 1, true
	for i := range c.lit {
		c.lit[i] = anim.NewFloat(0)
		c.Add(c.lit[i])
	}
	return c
}

func (c *healthCell) set(l engine.HealthLevel, u *gunim.UI) {
	bars, ink := healthLook(l)
	c.shown, c.ink = l != engine.HealthUnknown, ink
	c.says.Text, c.says.Color = "–", faintInk
	if c.shown {
		c.says.Text = healthWord(l)
		if l != engine.HealthChecking {
			c.says.Color = widget.Ink
		}
	}
	for i, f := range c.lit {
		to := float32(0)
		if i < bars {
			to = 1
		}
		if u == nil {
			f.Jump(to)
		} else {
			f.Animate(to, widget.Quick.Get(u.Theme()))
		}
	}
}

// Children implements [gunim.Composite].
func (c *healthCell) Children() []gunim.Node { return []gunim.Node{c.says} }

// Layout implements [gunim.Node].
func (c *healthCell) Layout(cs gunim.Constraints, _ gunim.Frame, kids gunim.Children) geom.Size {
	x := float32(0)
	if c.shown {
		x = healthWide + 7
	}
	s := kids.At(0).Layout(gunim.Loose(geom.Sz(max(cs.Max.W-x, 0), cs.Max.H)))
	h := max(s.H, healthHigh)
	kids.At(0).Place(geom.Pt(x, (h-s.H)/2))
	return cs.Constrain(geom.Sz(cs.Max.W, h))
}

// Paint implements [gunim.Node].
func (c *healthCell) Paint(p *paint.Painter, f gunim.Frame, box geom.Size, kids gunim.Children) {
	if c.shown && box.W >= healthWide {
		dim, ink := widget.Ink.Get(f.Theme), c.ink.Get(f.Theme)
		dim.A = 0x26
		low := (box.H + healthHigh) / 2
		for i, l := range c.lit {
			h := float32(healthHigh) * float32(i+1) / 4
			at := geom.Rc(float32(i)*(healthBar+healthGap), low-h, healthBar, h)
			p.RRect(at, 1, paint.Solid(dim))
			if v := min(max(l.Value(), 0), 1); v > 0.01 {
				lit := ink
				lit.A = uint8(float32(lit.A) * v)
				p.RRect(at, 1, paint.Solid(lit))
			}
		}
	}
	kids.At(0).Paint(p)
}
