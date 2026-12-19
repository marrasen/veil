package main

import (
	"image/color"
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/anim"
	"github.com/marrasen/gunim/geom"
	"github.com/marrasen/gunim/paint"
	"github.com/marrasen/gunim/widget"

	"github.com/marrasen/veil/art"
)

// swayTime is how long the veil takes to sway once while connecting.
const swayTime = 3 * time.Second

// mark is Veil's mark in a window. The veil comes down over the face as the
// VPN connects, sways halfway meanwhile, and lifts as it goes off.
type mark struct {
	anim.Group
	Size  float32
	phase Phase
	// cover is how far the veil is down, and tone how far the colour has
	// come from was.
	cover, tone *anim.Float
	was, now    color.NRGBA
	// sway is where in its swaying the veil is, and wind how hard it
	// sways.
	sway    float32
	wind    *anim.Float
	laid    bool
	painted bool
}

func newMark() *mark {
	m := &mark{Size: 24, cover: anim.NewFloat(0), tone: anim.NewFloat(1), wind: anim.NewFloat(0)}
	m.Add(m.cover, m.tone, m.wind)
	m.still(PhaseIdle)
	return m
}

// still shows p at once.
func (m *mark) still(p Phase) {
	c, cover := markOf(p)
	m.phase, m.now, m.was = p, c, c
	m.cover.Jump(cover)
	m.tone.Jump(1)
	m.wind.Jump(anim.OnOff(p == PhaseWorking))
}

// set moves the veil to where it is in p.
func (m *mark) set(p Phase, u *gunim.UI) {
	if p == m.phase {
		return
	}
	if !m.laid {
		m.still(p)
		return
	}
	c, cover := markOf(p)
	m.was, m.now, m.phase = m.color(), c, p
	m.tone.Jump(0)
	m.tone.Animate(1, widget.Settle.Get(u.Theme()))
	m.cover.Animate(cover, anim.Gentle)
	m.wind.Animate(anim.OnOff(p == PhaseWorking), anim.Gentle)
	u.Invalidate()
}

func (m *mark) color() color.NRGBA {
	return anim.MixColor(m.was, m.now, min(max(m.tone.Value(), 0), 1))
}

// Step implements [gunim.Animator]. The veil sways only where it is seen.
func (m *mark) Step(dt time.Duration) bool {
	moving := m.Group.Step(dt)
	step := float32(dt) / float32(swayTime)
	switch {
	case m.phase == PhaseWorking:
		sways := m.painted
		if dt > 0 {
			m.painted = false
			m.sway += step * m.wind.Value()
			m.sway -= float32(int(m.sway))
		}
		return moving || sways
	case m.sway > 0:
		// It comes to rest where a turn ends.
		m.sway += max((1-m.sway)*6, 0.3) * step
		if m.sway >= 1 {
			m.sway = 0
		}
		return true
	}
	return moving
}

// Ornament implements [gunim.Ornament].
func (m *mark) Ornament() {}

// Layout implements [gunim.Node].
func (m *mark) Layout(c gunim.Constraints, _ gunim.Frame, _ gunim.Children) geom.Size {
	m.laid = true
	return c.Constrain(geom.Sz(m.Size, m.Size))
}

// Paint implements [gunim.Node].
func (m *mark) Paint(p *paint.Painter, _ gunim.Frame, box geom.Size, _ gunim.Children) {
	m.painted = true
	r := geom.Rc((box.W-m.Size)/2, (box.H-m.Size)/2, m.Size, m.Size)
	cover := min(max(m.cover.Value(), 0), 1)
	art.Layers(m.color(), cover, m.sway, func(s art.Shape, c color.NRGBA) { p.Mask(s, r, c) })
}
