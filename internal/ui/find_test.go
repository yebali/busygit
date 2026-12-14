package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestSearchHighlightsOriginalUnicodeText(t *testing.T) {
	t.Parallel()
	style := fg(cFg)
	for _, tc := range []struct{ name, query, before, match, after string }{
		{"feature/k", "K", "feature/", "k", ""},
		{"K/한글", "한", "K/", "한", "글"},
		{"feature/K", "K", "feature/", "K", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := &Model{search: &searchState{q: tc.query}}
			want := style.r(tc.before) + fg(cKey).bold().under().r(tc.match) + style.r(tc.after)
			if got := m.highlight(tc.name, style); got != want {
				t.Errorf("highlight(%q, %q) = %q, want %q", tc.name, tc.query, got, want)
			}
		})
	}
}

func TestSearchMovesCursor(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	out := drive(t, m, append([]tea.Msg{key("/")}, keys("old")...)...)
	if m.sel != "feature/old-report" || !strings.Contains(out, "/ old") || !strings.Contains(out, "1/1") {
		t.Fatalf("sel %s\n%s", m.sel, lineWith(out, "/ "))
	}
	out = drive(t, m, key("enter"))
	if m.search != nil || strings.Contains(out, "/ old") {
		t.Fatal("search line still open")
	}
}

func TestSearchNoMatch(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	out := drive(t, m, append([]tea.Msg{key("/")}, keys("zzq")...)...)
	if !strings.Contains(out, "No branch matches 'zzq'") || m.sel != "develop" {
		t.Fatalf("sel %s", m.sel)
	}
}

func TestFuzzyOrder(t *testing.T) {
	t.Parallel()
	if s, _ := fuzzy("rb", "rebase"); s <= 0 {
		t.Fatalf("rb rebase %d", s)
	}
	if s, idx := fuzzy("리베", "리베이스"); s != 80 || len(idx) != 2 || idx[1] != 1 {
		t.Fatalf("리베 %d %v", s, idx)
	}
	if s, _ := fuzzy("base", "base"); s != 100 {
		t.Fatalf("base %d", s)
	}
	if s, _ := fuzzy("ase", "base"); s != 60 {
		t.Fatalf("ase %d", s)
	}
	if s, _ := fuzzy("zz", "base"); s != 0 {
		t.Fatalf("zz %d", s)
	}
}

func TestPaletteRunsAndHints(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	out := drive(t, m, append([]tea.Msg{key("ctrl+p")}, keys("new branch")...)...)
	if !strings.Contains(out, "New branch") || !strings.Contains(out, "on develop") {
		t.Fatalf("palette:\n%s", out)
	}
	out = drive(t, m, key("enter"))
	if !strings.Contains(out, "Next time just press b") {
		t.Fatalf("hint missing:\n%s", out)
	}
	if _, ok := m.mod.(*newBox); !ok || !strings.Contains(out, "will go here") {
		t.Fatalf("create dialog not opened: %T\n%s", m.mod, out)
	}
}

func TestPaletteBlockedShowsWhy(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	out := drive(t, m, key(":"), key("r"), key("b"))
	if !strings.Contains(out, "✓ is a root branch · press space first") {
		t.Fatalf("why missing:\n%s", out)
	}
	out = drive(t, m, key("enter"))
	if !strings.Contains(out, "Not available now") {
		t.Fatal("blocked run should explain")
	}
}

func TestPaletteHasNoRemovedCommands(t *testing.T) {
	t.Parallel()
	for _, c := range commands {
		if c.Key == "a" || c.Key == "c" || c.Key == "o" || c.En == "cleanup merged" {
			t.Fatalf("removed command present: %+v", c.Key)
		}
	}
}

func TestHelpFilter(t *testing.T) {
	t.Parallel()
	m := fakeWith(fakeData(), 160, 50)
	out := drive(t, m, append([]tea.Msg{key("?")}, keys("push")...)...)
	if !strings.Contains(out, "Push · -u the first time") || strings.Contains(out, "Pull · fast-forward") || strings.Contains(out, "editor") {
		t.Fatalf("help:\n%s", out)
	}
	if out = drive(t, m, key("esc")); strings.Contains(out, "Push · -u the first") {
		t.Fatal("help not closed")
	}
}
