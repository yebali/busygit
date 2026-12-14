package ui

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// final.html의 :root 색상을 그대로 쓴다.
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
	cChip    = "#262A33" // 병합 브랜치와 원격 이름표의 어두운 배경
	cFocus   = "#8FA3C8"
	cUnnamed = "#6E7480"
	cMark    = "#D7A6FF" // 파일 상태 문자와 겹치지 않는 선택 파일명 색상
)

var rootColors = map[string]string{"develop": "#6CA8FF", "main": "#FF8A80", "release": "#B79CFF"}

// BPAL 은 루트가 아닌 브랜치에 순서대로 할당할 색상 목록이다.
var BPAL = []string{"#FFA552", "#45D2E6", "#FF7DC0", "#C5E063", "#E07CF0", "#7BD88F", "#C9CED8", "#FF6F91", "#4FE0B6"}

func rgb(hex string) (r, g, b uint8) {
	v, _ := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	return uint8(v >> 16 & 0xff), uint8(v >> 8 & 0xff), uint8(v & 0xff)
}

func toColor(hex string) color.Color {
	r, g, b := rgb(hex)
	return color.RGBA{r, g, b, 255}
}

// mix 는 CSS의 color-mix(fg t%, bg)처럼 두 색을 섞는다.
func mix(fg, bg string, t float64) string {
	fr, fgg, fb := rgb(fg)
	br, bgg, bb := rgb(bg)
	m := func(a, b uint8) uint8 { return uint8(float64(a)*t + float64(b)*(1-t) + 0.5) }
	return fmt.Sprintf("#%02X%02X%02X", m(fr, br), m(fgg, bgg), m(fb, bb))
}

// sty 는 연속 텍스트의 스타일이다. 원래 너비를 유지하도록 SGR을 직접 쓴다.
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

// paint 는 이미 색을 입힌 줄의 각 구간에서 초기화된 배경색을 다시 적용한다.
func paint(line, bg string) string {
	c := sty{bg: bg}.sgr()
	return c + strings.ReplaceAll(line, reset, reset+c) + reset
}

// fit 은 줄을 자르거나 채워 정확히 w칸에 맞춘다.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	width := ansi.StringWidth(s)
	if width > w {
		s = ansi.Truncate(s, w, "…")
		width = ansi.StringWidth(s)
	}
	return s + strings.Repeat(" ", max(0, w-width))
}

// AssignColors 는 루트에 고정색을, 나머지에 BPAL을 순서대로 할당하며 기존 이름의 색은 유지한다.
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
