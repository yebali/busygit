package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestViewShowsStatusLine(t *testing.T) {
	t.Parallel()
	out := drive(t, fakeWith(fakeData(), 160, 50))
	for _, s := range []string{"✓ develop", "busygit", "shop-api", "all keys", "fetch 12m ago"} {
		if !strings.Contains(out, s) {
			t.Errorf("missing %q", s)
		}
	}
	lines := strings.Split(out, "\n")
	if len(lines) != 50 {
		t.Fatalf("lines=%d", len(lines))
	}
	for i, l := range lines {
		if w := ansi.StringWidth(l); w != 160 {
			t.Fatalf("line %d width %d: %q", i, w, l)
		}
	}
}

func TestViewTooSmall(t *testing.T) {
	t.Parallel()
	out := drive(t, fakeWith(fakeData(), 30, 10))
	if !strings.Contains(out, "Make the window a bit bigger") {
		t.Fatalf("%s", out)
	}
}

func TestAssignColorsStable(t *testing.T) {
	t.Parallel()
	c := AssignColors([]string{"develop", "a", "b"}, nil)
	if c["develop"] != "#6CA8FF" || c["a"] != BPAL[0] || c["b"] != BPAL[1] {
		t.Fatalf("%v", c)
	}
	c2 := AssignColors([]string{"b", "c", "a"}, c)
	if c2["a"] != BPAL[0] || c2["b"] != BPAL[1] || c2["c"] != BPAL[2] {
		t.Fatalf("%v", c2)
	}
}

func TestOverlayKeepsWidth(t *testing.T) {
	t.Parallel()
	base := []string{"가나다라마바사아자차", fg(cKey).r("한글") + "abcdef" + fg(cWt).r("한글한글"), "abcdefghijklmnopqrst"}
	top := []string{"XYZ", "가나"}
	for _, x := range []int{0, 1, 3, 17} {
		out := overlay(base, top, x, 1)
		for i, l := range out {
			if ansi.StringWidth(l) != ansi.StringWidth(base[i]) {
				t.Fatalf("x=%d line %d %q width %d", x, i, ansi.Strip(l), ansi.StringWidth(l))
			}
		}
		if x+3 <= ansi.StringWidth(base[1]) && !strings.Contains(ansi.Strip(out[1]), "XYZ") {
			t.Fatalf("x=%d %q", x, ansi.Strip(out[1]))
		}
	}
}

// TestErrorStaysResultExpires 에서는 오류는 뒤에 결과가 도착해도 닫을 때까지 유지되고 결과는 시간이 지나면 사라진다.
func TestErrorStaysResultExpires(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	m.toast(ToastErr, "fatal: unable to access 'origin'")
	out := drive(t, m)
	if !strings.Contains(out, "Error") || !strings.Contains(out, "unable to access") {
		t.Fatalf("error missing:\n%s", out)
	}
	m.toast(ToastOK, "가져왔어요")
	if out = drive(t, m, toastExpire{id: m.t.id}); !strings.Contains(out, "unable to access") || strings.Contains(out, "가져왔어요") {
		t.Fatalf("after a later result and its timer:\n%s", out)
	}
	if out = drive(t, m, key("esc")); strings.Contains(out, "unable to access") {
		t.Fatal("esc should close the error")
	}
}

// TestViewSurvivesWindowResize 에서는 창 크기를 반복해서 바꿔도 화면 크기가 맞고 보던 내용이 창 안에 남는다.
func TestViewSurvivesWindowResize(t *testing.T) {
	t.Parallel()
	for _, img := range []bool{false, true} {
		m := cartModel(t, false)
		m.img = img
		drive(t, m, key("enter"), key("left"), key("right"), key("down"), key("down"), key("down"), key("down")) // 파일 창을 거쳐 커밋 커서를 아래로 옮긴다.
		for _, h := range []int{50, 12, 30, 13, 24, 60} {
			for _, w := range []int{160, 40, 79, 80, 81, 100, 200, 120} {
				out := drive(t, m, tea.WindowSizeMsg{Width: w, Height: h})
				lines := strings.Split(m.View().Content, "\n")
				if len(lines) != h {
					t.Fatalf("%dx%d img=%v: %d lines", w, h, img, len(lines))
				}
				for i, l := range lines {
					if lw := ansi.StringWidth(l); lw != w {
						t.Fatalf("%dx%d img=%v: line %d width %d: %q", w, h, img, i, lw, ansi.Strip(l))
					}
				}
				if at := m.rowOf(m.gCursor) - m.gTop; at < 0 || at >= m.graphH() {
					t.Fatalf("%dx%d img=%v: cursor row out of the pane (%d of %d)", w, h, img, at, m.graphH())
				}
				if !strings.Contains(out, "Commits") || !strings.Contains(out, "Branches") {
					t.Fatalf("%dx%d img=%v: panes missing:\n%s", w, h, img, out)
				}
			}
		}
	}
}

// TestNoteChipSitsOnSelectedRow 에서는 알림은 선택 이름 뒤에 한 줄로 표시하며 입력을 받지 않는다. 붙일 행이 없으면 키 안내 위 오른쪽에 표시한다.
func TestNoteChipSitsOnSelectedRow(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	m.choose("develop")
	m.toast(ToastTip, "Already in sync", "with "+fg(cKey).bold().r("origin"))
	out := drive(t, m)
	if l := lineWith(out, "› Already"); !strings.Contains(l, "develop  › Already in sync · with origin") {
		t.Fatalf("chip not after the selected name: %q", l)
	}
	drive(t, m, key("down"))
	if m.sel == "develop" || m.t == nil {
		t.Fatalf("the down key should move the selection and leave the note: sel %s", m.sel)
	}
	m.focus = FocusGraph
	m.gTo(hx("o4"))
	if l := lineWith(drive(t, m), "› Already"); !strings.Contains(l, "리포트 차트") {
		t.Fatalf("chip not on the commit cursor row: %q", l)
	}
	m.focus = FocusDiff
	lines := strings.Split(drive(t, m), "\n")
	if l := lines[len(lines)-2]; !strings.Contains(l, "› Already in sync · with origin") {
		t.Fatalf("no fallback chip above the key line: %q", l)
	}
}

func BenchmarkView(b *testing.B) {
	for _, tc := range []struct {
		name string
		w, h int
	}{{"wide", 160, 50}, {"narrow", 70, 35}} {
		b.Run(tc.name, func(b *testing.B) {
			m := fakeWith(fakeData(), tc.w, tc.h)
			b.Cleanup(m.cancel)
			pump(m, tea.WindowSizeMsg{Width: tc.w, Height: tc.h})
			_ = m.View()
			b.ReportAllocs()
			for b.Loop() {
				_ = m.View()
			}
		})
	}
}
