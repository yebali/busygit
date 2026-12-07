package ui

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Colors are taken verbatim from final.html :root.
const (
	cBg      = "#15171C"
	cBg2     = "#1E2128"
	cSel     = "#272D3A"
	cLine    = "#3A3F4B"
	cConn    = "#5A6070"
	cFg      = "#E6E8EE"
	cMut     = "#A3A9B6"
	cDim     = "#767D8B"
	cWt      = "#7EE0A1"
	cAhead   = "#8EC5FF"
	cBehind  = "#F2A879"
	cErr     = "#FF8E8E"
	cKey     = "#F5C451"
	cOwn     = "#1D2330"
	cInk     = "#111318"
	cChip    = "#262A33" // dark chip background (merged branch, origin)
	cFocus   = "#8FA3C8"
	cUnnamed = "#6E7480"
	cMark    = "#D7A6FF" // names of marked files in the Files pane: a hue no status letter uses
)

var rootColors = map[string]string{"develop": "#6CA8FF", "main": "#FF8A80", "release": "#B79CFF"}

// BPAL gives colors in order to non-root branches.
var BPAL = []string{"#FFA552", "#45D2E6", "#FF7DC0", "#C5E063", "#E07CF0", "#7BD88F", "#C9CED8", "#FF6F91", "#4FE0B6"}

func rgb(hex string) (r, g, b uint8) {
	v, _ := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	return uint8(v >> 16), uint8(v >> 8), uint8(v)
}

func toColor(hex string) color.Color {
	r, g, b := rgb(hex)
	return color.RGBA{r, g, b, 255}
}

// mix is CSS color-mix(fg t%, bg).
func mix(fg, bg string, t float64) string {
	fr, fgg, fb := rgb(fg)
	br, bgg, bb := rgb(bg)
	m := func(a, b uint8) uint8 { return uint8(float64(a)*t + float64(b)*(1-t) + 0.5) }
	return fmt.Sprintf("#%02X%02X%02X", m(fr, br), m(fgg, bgg), m(fb, bb))
}

// sty is the style of one run of text. It writes SGR directly instead of using lipgloss, so widths always match the text as is.
type sty struct {
	fg, bg string
	b, u   bool
}

func fg(c string) sty { return sty{fg: c} }

func (s sty) bold() sty        { s.b = true; return s }
func (s sty) under() sty       { s.u = true; return s }
func (s sty) on(bg string) sty { s.bg = bg; return s }
func (s sty) sgr() string {
	var p []string
	if s.b {
		p = append(p, "1")
	}
	if s.u {
		p = append(p, "4")
	}
	if s.fg != "" {
		r, g, b := rgb(s.fg)
		p = append(p, fmt.Sprintf("38;2;%d;%d;%d", r, g, b))
	}
	if s.bg != "" {
		r, g, b := rgb(s.bg)
		p = append(p, fmt.Sprintf("48;2;%d;%d;%d", r, g, b))
	}
	if len(p) == 0 {
		return ""
	}
	return "\x1b[" + strings.Join(p, ";") + "m"
}

func (s sty) r(t string) string {
	c := s.sgr()
	if t == "" || c == "" {
		return t
	}
	return c + t + reset
}

const reset = "\x1b[0m"

// paint lays the background over a whole line that contains already-painted segments (re-laying the background each segment cleared at its end).
func paint(line, bg string) string {
	c := sty{bg: bg}.sgr()
	return c + strings.ReplaceAll(line, reset, reset+c) + reset
}

// fit trims or pads a line to exactly w columns.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	return s + strings.Repeat(" ", max(0, w-ansi.StringWidth(s)))
}

// AssignColors gives root branches their fixed colors and the rest BPAL in order. Names already in prev keep their colors.
func AssignColors(names []string, prev map[string]string) map[string]string {
	out := map[string]string{}
	used := map[string]bool{}
	for _, n := range names {
		if c, ok := rootColors[n]; ok {
			out[n] = c
		} else if c, ok := prev[n]; ok {
			out[n] = c
			used[c] = true
		}
	}
	k := 0
	for _, n := range names {
		if _, ok := out[n]; ok {
			continue
		}
		c := ""
		for _, p := range BPAL {
			if !used[p] {
				c = p
				break
			}
		}
		if c == "" {
			c = BPAL[k%len(BPAL)]
			k++
		}
		out[n] = c
		used[c] = true
	}
	return out
}
