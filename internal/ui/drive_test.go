package ui

import (
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
)

// key is a key press for tests: "r", "P", "enter", "esc", "space", "up", "ctrl+p", "[".
func key(s string) tea.KeyPressMsg {
	codes := map[string]rune{"enter": tea.KeyEnter, "esc": tea.KeyEscape, "up": tea.KeyUp, "down": tea.KeyDown,
		"left": tea.KeyLeft, "right": tea.KeyRight, "backspace": tea.KeyBackspace, "tab": tea.KeyTab}
	if c, ok := codes[s]; ok {
		return tea.KeyPressMsg{Code: c}
	}
	if s == "space" {
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	}
	if k, ok := strings.CutPrefix(s, "ctrl+"); ok {
		return tea.KeyPressMsg{Code: rune(k[0]), Mod: tea.ModCtrl}
	}
	r, _ := utf8.DecodeRuneInString(s)
	return tea.KeyPressMsg{Code: r, Text: s}
}

// keys makes a key per character.
func keys(s string) []tea.Msg {
	var out []tea.Msg
	for _, r := range s {
		out = append(out, key(string(r)))
	}
	return out
}

// drive sends messages in order, runs the resulting commands to completion, and returns the screen text. Timers are discarded.
func drive(t *testing.T, m *Model, msgs ...tea.Msg) string {
	t.Helper()
	m.after = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	if len(msgs) == 0 { // like the real program, Update runs once before drawing (pane layout is decided here)
		msgs = []tea.Msg{tea.WindowSizeMsg{Width: m.w, Height: m.h}}
	}
	for _, msg := range msgs {
		pump(m, msg)
	}
	return ansi.Strip(m.View().Content)
}

func pump(m *Model, first tea.Msg) {
	queue := []tea.Msg{first}
	for n := 0; len(queue) > 0 && n < 50; n++ {
		msg := queue[0]
		queue = queue[1:]
		switch msg := msg.(type) {
		case nil:
			continue
		case tea.BatchMsg:
			for _, c := range msg {
				if c != nil {
					queue = append(queue, c())
				}
			}
			continue
		}
		if _, cmd := m.Update(msg); cmd != nil {
			queue = append(queue, cmd())
		}
	}
}

func hx(name string) string { return name + strings.Repeat("0", 40-len(name)) }

// fakeData is a reduced repository of the final.html example. The current worktree is develop.
func fakeData() *Data {
	type c struct{ h, p1, p2, msg string }
	chrono := []c{
		{"m1", "", "", "Initial commit"},
		{"r1", "m1", "", "release 준비"},
		{"d1", "m1", "", "develop 시작"},
		{"d2", "d1", "", "주문 API 뼈대"},
		{"d3", "d2", "", "주문 검증 추가"},
		{"o1", "d2", "", "월간 리포트 쿼리"},
		{"o2", "o1", "", "리포트 엑셀 내보내기"},
		{"o3", "o2", "", "리포트 필터"},
		{"o4", "o3", "", "리포트 차트"},
		{"d4", "d3", "", "결제 모듈 분리"},
		{"d5", "d4", "", "로그 정리"},
		{"d6", "d5", "", "의존성 올림"},
		{"s1", "d5", "", "회원가입 폼"},
		{"s2", "s1", "", "회원가입 검증"},
		{"d7", "d6", "s2", "Merge pull request #12 from feature/signup"},
		{"r2", "r1", "", "버전 1.4.0"},
		{"r3", "r2", "", "릴리스 노트"},
		{"b1", "r3", "", "재고 수량 계산 고침"},
		{"b2", "b1", "", "재고 테스트 추가"},
		{"c1", "d7", "", "장바구니 모델"},
		{"c2", "c1", "", "장바구니 API"},
		{"c3", "c2", "", "장바구니 합계"},
		{"d8", "d7", "", "주문 상태 enum"},
		{"d9", "d8", "", "주문 목록 정렬"},
		{"m2", "m1", "", "보안 패치"},
	}
	now := time.Now()
	// commit times count back from noon today, so they stay on today's date (and read "today") whenever the tests run, even just after midnight
	y, mo, d := now.Date()
	noon := time.Date(y, mo, d, 12, 0, 0, 0, now.Location())
	var log []git.Commit
	for i := len(chrono) - 1; i >= 0; i-- {
		x := chrono[i]
		var ps []string
		for _, p := range []string{x.p1, x.p2} {
			if p != "" {
				ps = append(ps, hx(p))
			}
		}
		log = append(log, git.Commit{Hash: hx(x.h), Parents: ps, Author: "kim", When: noon.Add(time.Duration(i-len(chrono)) * time.Minute), Subject: x.msg})
	}
	top := "/Users/me/code/shop-api"
	devWT := &git.Worktree{Path: top, Branch: "develop", Main: true}
	cartWT := &git.Worktree{Path: top + "-cart", Branch: "feature/cart", Dirty: 3}
	br := func(name, tip, origin, base string, rec bool) *git.Branch {
		return &git.Branch{Name: name, Tip: hx(tip), Origin: origin, Root: git.IsRoot(name), Base: base, Recorded: rec, Date: now}
	}
	main, release, develop := br("main", "m2", hx("m2"), "", false), br("release", "r3", hx("r3"), "", false), br("develop", "d9", hx("d9"), "", false)
	develop.WT = devWT
	cart := br("feature/cart", "c3", hx("c3"), "develop", true)
	cart.WT = cartWT
	old := br("feature/old-report", "o4", hx("o4"), "develop", false)
	signup := br("feature/signup", "s2", "", "develop", true)
	signup.Gone = true
	stock := br("bugfix/stock-count", "b1", hx("b2"), "release", true)
	snap := &git.Snapshot{Top: top, Dir: top, Here: "develop", Name: "shop-api",
		Branches:  []*git.Branch{stock, cart, old, signup, develop, main, release},
		Worktrees: []*git.Worktree{devWT, cartWT}, FetchedAt: now.Add(-12 * time.Minute)}
	rels := map[string]git.Rel{
		"main": {Kind: git.KindRoot}, "release": {Kind: git.KindRoot}, "develop": {Kind: git.KindRoot},
		"feature/cart":       {Kind: git.KindAhead, Against: "origin/develop", Ahead: 3, Behind: 2},
		"feature/old-report": {Kind: git.KindAhead, Against: "origin/develop", Ahead: 4, Behind: 39},
		"feature/signup":     {Kind: git.KindMerged, Against: "origin/develop", PR: "#12", MergeHash: hx("d7")},
		"bugfix/stock-count": {Kind: git.KindAhead, Against: "origin/release", Ahead: 1},
	}
	ori := map[string]git.OriRel{
		"main": {Kind: git.OriSame}, "release": {Kind: git.OriSame}, "develop": {Kind: git.OriSame},
		"feature/cart": {Kind: git.OriSame}, "feature/old-report": {Kind: git.OriSame},
		"feature/signup": {Kind: git.OriGone}, "bugfix/stock-count": {Kind: git.OriIn, Behind: 1},
	}
	var names []string
	for _, b := range snap.Branches {
		names = append(names, b.Name)
	}
	return &Data{Snap: snap, Rels: rels, Ori: ori, Log: git.WithWIP(log, snap), LogDone: true, Colors: AssignColors(names, nil)}
}

// fakeWith is a fake-data Model. Change reading is also faked, so git is not called.
func fakeWith(d *Data, w, h int) *Model {
	m := newWith(d, w, h)
	m.after = func(time.Duration, tea.Msg) tea.Cmd { return nil } // a test that runs a cmd would otherwise wait out real timers
	fakeChanges(m, false)
	return m
}

// TestMain keeps tests from changing the developer's input method.
func TestMain(m *testing.M) {
	imeIn, imeOut = func() {}, func() {}
	os.Exit(m.Run())
}
