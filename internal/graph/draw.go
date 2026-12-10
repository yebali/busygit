package graph

import (
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"
)

type pt struct{ x, y float64 }

type canvas struct{ im *image.NRGBA }

func hexColor(s string) color.NRGBA {
	v, _ := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 32)
	return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
}

// over composites c onto (x,y) with coverage a (0..1).
func (c canvas) over(x, y int, col color.NRGBA, a float64) {
	if a <= 0 || !(image.Point{x, y}).In(c.im.Rect) {
		return
	}
	a = min(a, 1)
	i := c.im.PixOffset(x, y)
	p := c.im.Pix[i : i+4 : i+4]
	da := float64(p[3]) / 255
	oa := a + da*(1-a)
	for k, s := range [3]uint8{col.R, col.G, col.B} {
		p[k] = uint8((float64(s)*a+float64(p[k])*da*(1-a))/oa + 0.5)
	}
	p[3] = uint8(oa*255 + 0.5)
}

func segDist(p, a, b pt) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	t := 0.0
	if l := dx*dx + dy*dy; l > 0 {
		t = max(0, min(1, ((p.x-a.x)*dx+(p.y-a.y)*dy)/l))
	}
	return math.Hypot(p.x-a.x-t*dx, p.y-a.y-t*dy)
}

// stroke draws a polyline with width w. Coverage is taken from the distance to the nearest segment, so overlapping joints do not darken.
func (c canvas) stroke(ps []pt, w float64, col color.NRGBA) {
	lo, hi := ps[0], ps[0]
	for _, p := range ps {
		lo, hi = pt{min(lo.x, p.x), min(lo.y, p.y)}, pt{max(hi.x, p.x), max(hi.y, p.y)}
	}
	pad := w/2 + 1
	for y := int(lo.y - pad); y <= int(hi.y+pad); y++ {
		for x := int(lo.x - pad); x <= int(hi.x+pad); x++ {
			p, d := pt{float64(x) + .5, float64(y) + .5}, math.MaxFloat64
			for i := 1; i < len(ps); i++ {
				d = min(d, segDist(p, ps[i-1], ps[i]))
			}
			c.over(x, y, col, w/2+.5-d)
		}
	}
}

// curve is a quadratic curve from a to b (control point q).
func curve(a, q, b pt) []pt {
	const n = 14
	out := make([]pt, n+1)
	for i := range out {
		t := float64(i) / n
		u := 1 - t
		out[i] = pt{u*u*a.x + 2*u*t*q.x + t*t*b.x, u*u*a.y + 2*u*t*q.y + t*t*b.y}
	}
	return out
}

// hole clears the area within radius r to transparent (so lines do not pass inside the ring).
func (c canvas) hole(o pt, r float64) {
	for y := int(o.y - r - 1); y <= int(o.y+r+1); y++ {
		for x := int(o.x - r - 1); x <= int(o.x+r+1); x++ {
			a := min(r+.5-math.Hypot(float64(x)+.5-o.x, float64(y)+.5-o.y), 1)
			if a > 0 && (image.Point{x, y}).In(c.im.Rect) {
				i := c.im.PixOffset(x, y) + 3
				c.im.Pix[i] = uint8(float64(c.im.Pix[i]) * (1 - a))
			}
		}
	}
}

// ring is a ring of radius r and thickness w. If w is 0 it is a filled circle; if dash is set, it draws that length and skips 0.8 times as much.
func (c canvas) ring(o pt, r, w, dash float64, col color.NRGBA) {
	for y := int(o.y - r - w - 1); y <= int(o.y+r+w+1); y++ {
		for x := int(o.x - r - w - 1); x <= int(o.x+r+w+1); x++ {
			dx, dy := float64(x)+.5-o.x, float64(y)+.5-o.y
			d := math.Hypot(dx, dy)
			if w == 0 {
				c.over(x, y, col, r+.5-d)
				continue
			}
			if dash > 0 && math.Mod((math.Atan2(dy, dx)+math.Pi)*r, dash*1.8) > dash {
				continue
			}
			c.over(x, y, col, w/2+.5-math.Abs(d-r))
		}
	}
}

// Draw draws the lanes for rows rows starting at row top, over cols cells from the left. One cell is cw×ch pixels (not always whole) and the background is transparent.
// Lines pass through the center of a cell, and where they split or join they are connected by curves. The inside of merge and change dots is cleared so the row's background color shows through.
func (l *Layout) Draw(top, rows, cols int, cw, ch float64) *image.NRGBA {
	c := canvas{image.NewNRGBA(image.Rect(0, 0, int(math.Round(float64(cols)*cw)), int(math.Round(float64(rows)*ch))))}
	k := cw / 7 // reference dimensions for a 7×16 cell
	X := func(slot int) float64 { return (float64(slot*LW) + .5) * cw }
	Y := func(i float64) float64 { return (i - float64(top) + .5) * ch }
	vis := func(a, b int) bool { return b >= top-1 && a <= top+rows }
	sw := 1.5 * k
	for _, s := range l.Segs {
		col := hexColor(s.Color)
		a, b := float64(s.S), float64(s.E)
		if s.Born {
			a++
			if vis(s.S, s.S+1) {
				d := l.DotSlot[s.S]
				c.stroke(curve(pt{X(d), Y(a - 1)}, pt{X(s.Slot), Y(a - 1)}, pt{X(s.Slot), Y(a)}), sw, col)
			}
		}
		if s.Fork {
			b--
			if vis(s.E-1, s.E) {
				d := l.DotSlot[s.E]
				c.stroke(curve(pt{X(s.Slot), Y(b)}, pt{X(s.Slot), Y(b + 1)}, pt{X(d), Y(b + 1)}), sw, col)
			}
		} else if s.Open {
			b += .5
		}
		a, b = max(a, float64(top-1)), min(b, float64(top+rows))
		if b > a {
			c.stroke([]pt{{X(s.Slot), Y(a)}, {X(s.Slot), Y(b)}}, sw, col)
		}
	}
	for _, j := range l.Joins {
		if vis(j.I, j.I+1) {
			y := float64(j.I)
			c.stroke(curve(pt{X(l.DotSlot[j.I]), Y(y)}, pt{X(j.Slot), Y(y)}, pt{X(j.Slot), Y(y + 1)}), sw, hexColor(j.Color))
		}
	}
	for i := max(top, 0); i < min(top+rows, len(l.Dots)); i++ {
		o, col := pt{X(l.DotSlot[i]), Y(float64(i))}, hexColor(l.DotC[i])
		switch l.Dots[i] {
		case 'm':
			c.hole(o, 3.6*k)
			c.ring(o, 3.6*k, sw, 0, col)
			c.ring(o, 1.4*k, 0, 0, col)
		case 'w':
			c.hole(o, 3.4*k)
			c.ring(o, 3.4*k, sw, 2*k, col)
		default:
			c.ring(o, 3.4*k, 0, 0, col)
		}
	}
	return c.im
}
