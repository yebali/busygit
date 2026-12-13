package ui

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
)

// modal is a dialog shown in the center of the screen. While it is open, all keys go to it.
type modal interface {
	key(m *Model, k string) tea.Cmd
	// view is the dialog's rows. hit is recorded in coordinates relative to the dialog's top-left (the renderer translates them).
	view(m *Model) []string
}

// paster is a dialog that accepts pasted text, including paths dropped onto the terminal.
type paster interface {
	paste(m *Model, s string) tea.Cmd
}

func (m *Model) open(md modal) tea.Cmd {
	m.mod = md
	return nil
}

func (m *Model) closeModal() { m.mod = nil }

// renderModal overlays the dialog in the center and translates the hits it recorded into screen coordinates.
func (m *Model) renderModal(screen []string) []string {
	if m.mod == nil {
		return screen
	}
	n := len(m.hits)
	lines := m.mod.view(m)
	w := 0
	for _, l := range lines {
		w = max(w, ansi.StringWidth(l))
	}
	x, y := max((m.w-w)/2, 0), max((m.h-len(lines))/3, 1)
	if pl, ok := m.mod.(interface{ left(*Model, int) int }); ok {
		x = pl.left(m, w)
	}
	for i := n; i < len(m.hits); i++ {
		m.hits[i].r.X += x
		m.hits[i].r.Y += y
	}
	// cover so that clicking outside the dialog does nothing
	m.hits = append(m.hits[:n:n], append([]hitArea{{r: Rect{0, 0, m.w, m.h}, act: func(*Model) tea.Cmd { return nil }}}, m.hits[n:]...)...)
	return overlay(screen, lines, x, y)
}

// Cmd is a command in the command palette.
type Cmd struct {
	Key     string
	Label   func(*Model, *git.Branch) string
	En      string // git term used only for search (checkout, set base, etc.)
	Aliases []string
	Any     bool // even without a selected branch
	Why     func(*Model, *git.Branch) string
	Run     func(*Model, *git.Branch) tea.Cmd
}

func label(s string) func(*Model, *git.Branch) string {
	return func(*Model, *git.Branch) string { return s }
}

func whyKey(k string) func(*Model, *git.Branch) string {
	return func(m *Model, b *git.Branch) string { return m.Why(k, b) }
}

func noWhy(*Model, *git.Branch) string { return "" }

// pressKey runs a command as its key. A branch action goes straight to runAction, since the focused pane may give its letter another meaning (space and d in Files).
func pressKey(k string) func(*Model, *git.Branch) tea.Cmd {
	return func(m *Model, _ *git.Branch) tea.Cmd {
		if runs[k] != nil {
			cmd, _ := m.runAction(k)
			return cmd
		}
		return m.press(k)
	}
}

func hereName(m *Model) string {
	if h := m.here(); h != nil {
		return h.Name
	}
	return ""
}

// commands is final.html's CMDS with a, c, o and 'clean up merged branches' removed (the ones the document dropped).
// It is filled in init because a command can reopen the palette via press (breaks the initialization cycle).
var commands []Cmd

func init() { commands = commandList() }

func commandList() []Cmd {
	return []Cmd{
		{Key: "space", Label: func(m *Model, b *git.Branch) string {
			if b == nil {
				return "Check out"
			}
			return m.coLabel(b) + " " + b.Name
		}, En: "checkout", Aliases: []string{"co", "switch", "sw", "체크아웃"}, Why: whyKey("space"), Run: pressKey("space")},
		{Key: "r", Label: func(m *Model, b *git.Branch) string {
			switch {
			case b == nil:
				return "Rebase"
			case m.isHere(b) || hereName(m) == "":
				return m.rbLabel(b)
			}
			return fmt.Sprintf("Rebase ✓ %s onto %s", hereName(m), b.Name)
		}, En: "rebase onto", Aliases: []string{"rb", "리베이스", "onto", "ff", "최신"}, Why: whyKey("r"), Run: pressKey("r")},
		{Key: "m", Label: func(m *Model, b *git.Branch) string {
			switch {
			case b == nil:
				return "Merge"
			case m.isHere(b) && b.Root:
				return "Merge"
			case m.isHere(b):
				return "Merge the latest " + b.Base + " into ✓"
			case hereName(m) == "":
				return m.mgLabel(b)
			}
			return fmt.Sprintf("Merge %s into ✓ %s", b.Name, hereName(m))
		}, En: "merge", Aliases: []string{"mg", "머지", "합치기", "squash", "스쿼시"}, Why: whyKey("m"), Run: pressKey("m")},
		{Key: "p", Label: func(m *Model, b *git.Branch) string {
			switch {
			case b == nil:
				return "Pull"
			case m.d.Ori[b.Name].Ahead > 0 && m.whyPull(b) == "": // p asks how (openPull), reset included
				return "Pull " + b.Name + " · rebase, merge or reset to origin"
			}
			return "Pull " + b.Name
		}, En: "pull", Aliases: []string{"받기", "풀", "reset", "리셋", "되돌리기"}, Why: whyKey("p"), Run: pressKey("p")},
		{Key: "P", Label: func(m *Model, b *git.Branch) string {
			if b == nil {
				return "Push"
			}
			return "Push " + b.Name
		}, En: "push", Aliases: []string{"푸시", "올리기"}, Why: whyKey("P"), Run: pressKey("P")},
		{Key: "f", Any: true, Label: label("Fetch from origin"), En: "fetch", Aliases: []string{"ft", "패치"}, Why: func(m *Model, _ *git.Branch) string {
			if m.fetching || m.bgFetch {
				return "Already fetching"
			}
			return ""
		}, Run: pressKey("f")},
		{Key: "b", Label: label("New branch"), En: "branch", Aliases: []string{"nb", "브랜치", "새 브랜치"}, Why: noWhy, Run: pressKey("b")},
		{Key: "B", Label: label("Change base"), En: "set base", Aliases: []string{"베이스", "base"}, Why: whyKey("B"), Run: pressKey("B")},
		{Key: "w", Label: label("New worktree (new branch / this branch)"), En: "worktree", Aliases: []string{"wt", "워크트리", "worktree add"}, Why: noWhy, Run: pressKey("w")},
		{Key: "y", Label: label("Copy path"), En: "copy path", Aliases: []string{"cp", "복사"}, Why: whyKey("y"), Run: pressKey("y")},
		{Key: "d", Label: label("Delete"), En: "delete", Aliases: []string{"del", "삭제", "브랜치 지우기"}, Why: whyKey("d"), Run: pressKey("d")},
		{Key: "t", Any: true, Label: label("Open another project in a new tab"), En: "new tab · open project", Aliases: []string{"탭", "새 탭", "프로젝트", "열기", "폴더", "cd", "tabnew"}, Why: noWhy, Run: pressKey("t")},
		{Key: "}", Any: true, Label: label("Next tab"), En: "tab next", Aliases: []string{"탭", "옮기기"}, Why: noWhy, Run: pressKey("}")},
		{Key: "{", Any: true, Label: label("Previous tab"), En: "tab previous", Aliases: []string{"탭", "옮기기"}, Why: noWhy, Run: pressKey("{")},
		{Key: "]", Any: true, Label: func(m *Model, _ *git.Branch) string {
			if m.tagView {
				return "Show branches"
			}
			return "Show tags"
		}, En: "tags branches switch view", Aliases: []string{"태그", "브랜치", "tag"}, Why: noWhy, Run: pressKey("]")},
		{Key: "x", Any: true, Label: label("Close tab"), En: "tab close", Aliases: []string{"탭", "닫기", "tabclose"}, Why: noWhy, Run: pressKey("x")},
		{Key: "/", Any: true, Label: func(m *Model, _ *git.Branch) string {
			if m.searchTarget() != FocusTree {
				return "Search files"
			}
			return "Search branches"
		}, En: "search", Aliases: []string{"찾기", "거르기", "filter"}, Why: noWhy, Run: pressKey("/")},
		{Key: "=", Any: true, Label: label("Reset pane sizes"), En: "reset layout", Aliases: []string{"칸", "크기", "기본", "layout"}, Why: noWhy, Run: pressKey("=")},
		{Any: true, Label: func(m *Model, _ *git.Branch) string {
			if p := m.pet.prefs; p.Enabled {
				return "My pet · " + petDisplayName(p, m.pet.art.packs[m.pet.art.packs.index(p.Kind)])
			}
			return "My pet"
		}, En: "pet", Aliases: []string{"companion", "펫", "팻", "고양이", "강아지"}, Why: noWhy, Run: func(m *Model, _ *git.Branch) tea.Cmd { return m.openPetSettings() }},
		{Key: "?", Any: true, Label: label("Show all keys"), En: "help keys", Aliases: []string{"도움말", "단축키"}, Why: noWhy, Run: pressKey("?")},
		{Key: "q", Any: true, Label: label("Quit"), En: "quit", Aliases: []string{"종료", "q"}, Why: noWhy, Run: pressKey("q")},
		{Any: true, Label: func(m *Model, _ *git.Branch) string {
			if m.vimOn() {
				return "Vim keys: turn off"
			}
			return "Vim keys: turn on"
		}, En: "vim keys mode", Aliases: []string{"vi", "빔"}, Why: noWhy, Run: func(m *Model, _ *git.Branch) tea.Cmd { return m.toggleVim() }},
	}
}

// fuzzy matches character by character: 100 if equal, 80 if it matches at the start, 60 in the middle, below 30 for scattered matches (rb → rebase). 0 if no match.
func fuzzy(q, s string) (int, []int) {
	a, Q := []rune(strings.ToLower(s)), []rune(strings.ToLower(q))
	if len(Q) == 0 {
		return 0, nil
	}
	t, qq := string(a), string(Q)
	if i := strings.Index(t, qq); i >= 0 {
		st := len([]rune(t[:i]))
		idx := make([]int, len(Q))
		for j := range idx {
			idx[j] = st + j
		}
		switch {
		case t == qq:
			return 100, idx
		case st == 0:
			return 80, idx
		}
		return 60, idx
	}
	var idx []int
	for p, j := 0, 0; p < len(a) && j < len(Q); p++ {
		if a[p] == Q[j] {
			idx = append(idx, p)
			j++
		}
	}
	if len(idx) != len(Q) {
		return 0, nil
	}
	return max(30-(idx[len(idx)-1]-idx[0])/10, 1), idx
}

// markAt paints the matched characters underlined in the key color.
func markAt(s string, idx []int, base sty) string {
	if len(idx) == 0 {
		return base.r(s)
	}
	on := map[int]bool{}
	for _, i := range idx {
		on[i] = true
	}
	var b strings.Builder
	for i, r := range []rune(s) {
		if on[i] {
			b.WriteString(fg(cKey).bold().under().r(string(r)))
		} else {
			b.WriteString(base.r(string(r)))
		}
	}
	return b.String()
}

type palItem struct {
	c          *Cmd
	order      int
	label, why string
	score      int
	field      int // 0 name, 1 En, 2+ aliases
	idx        []int
}

type palette struct {
	q     string
	i     int
	items []palItem
}

func (p *palette) refresh(m *Model) {
	b := m.selected()
	q := strings.TrimSpace(p.q)
	p.items = p.items[:0]
	for o := range commands {
		c := &commands[o]
		it := palItem{c: c, order: o, label: c.Label(m, b)}
		if c.Key == "d" && m.originSel() != nil && !m.tagView {
			it.why = m.whyDelete(m.originSel())
		} else if b == nil && !c.Any {
			it.why = "Pick a branch first"
		} else {
			it.why = c.Why(m, b)
		}
		if q != "" {
			fields := append([]string{it.label, c.En}, c.Aliases...)
			if c.Key == "/" && m.searchTarget() != FocusTree {
				fields = append(fields, "파일 검색")
			}
			best := -1
			for f, s := range fields {
				sc, idx := fuzzy(q, s)
				if sc == 0 {
					continue
				}
				if f == 0 {
					sc += 25
				}
				if sc > best {
					best, it.score, it.field, it.idx = sc, sc, f, idx
				}
			}
			if best < 0 {
				continue
			}
		}
		p.items = append(p.items, it)
	}
	// If any command matched on contiguous characters, drop the scattered matches (below 60): so typing rebase does not put Previous tab first and make enter cycle tabs
	if slices.ContainsFunc(p.items, func(it palItem) bool { return it.score >= 60 }) {
		p.items = slices.DeleteFunc(p.items, func(it palItem) bool { return it.score < 60 })
	}
	sort.SliceStable(p.items, func(i, j int) bool {
		x, y := p.items[i], p.items[j]
		if (x.why != "") != (y.why != "") {
			return x.why == ""
		}
		if x.score != y.score {
			return x.score > y.score
		}
		return x.order < y.order
	})
	if p.i >= len(p.items) {
		p.i = 0
	}
}

func (m *Model) openPalette() tea.Cmd {
	p := &palette{}
	p.refresh(m)
	return m.open(p)
}

func (p *palette) run(m *Model, i int) tea.Cmd {
	if i < 0 || i >= len(p.items) {
		return nil
	}
	it := p.items[i]
	if it.why != "" {
		p.i = i
		return m.toast(ToastTip, "Not available now. "+it.why)
	}
	b := m.selected()
	m.closeModal()
	cmd := it.c.Run(m, b)
	if k := it.c.Key; k != "" && !m.hinted[k] {
		m.hinted[k] = true
		return tea.Batch(cmd, m.toast(ToastTip, "Next time just press "+fg(cKey).bold().r(k)))
	}
	return cmd
}

func (p *palette) key(m *Model, k string) tea.Cmd {
	switch k {
	case "esc":
		m.closeModal()
	case "enter":
		return p.run(m, p.i)
	case "up":
		p.i = max(p.i-1, 0)
	case "down":
		p.i = min(p.i+1, max(len(p.items)-1, 0))
	default:
		if q, ok := editText(p.q, k); ok {
			p.q, p.i = q, 0
			p.refresh(m)
		}
	}
	return nil
}

func (p *palette) paste(m *Model, s string) tea.Cmd {
	p.q += s
	p.i = 0
	p.refresh(m)
	return nil
}

func (p *palette) view(m *Model) []string {
	w := min(76, m.w-4)
	in := w - 2
	target := "none"
	if b := m.selected(); b != nil {
		target = b.Name
	}
	var body []string
	body = append(body, " "+fg(cKey).bold().r(":")+" "+p.q+fg(cKey).r("▏"))
	sep := fg(cLine).r(strings.Repeat("─", in))
	body = append(body, sep)
	rows := min(12, max(m.h-12, 3))
	if len(p.items) == 0 {
		body = append(body, " "+fg(cMut).r(fmt.Sprintf("No command matches '%s'", strings.TrimSpace(p.q))))
	}
	top := max(min(p.i-rows/2, len(p.items)-rows), 0)
	for j := top; j < len(p.items) && j < top+rows; j++ {
		it := p.items[j]
		off := it.why != ""
		ls, ks := fg(cFg), fg(cKey).bold()
		if off {
			ls, ks = fg(cDim), fg(cDim)
		}
		mk := func(f int, s string, base sty) string {
			if f == it.field && strings.TrimSpace(p.q) != "" {
				return markAt(s, it.idx, base)
			}
			return base.r(s)
		}
		k := it.c.Key
		if k != "" {
			k = "[" + k + "] "
		}
		line := " " + ks.r(k) + mk(0, it.label, ls)
		if off {
			line += "  " + fg(cMut).r(it.why)
		}
		line = fit(line, in)
		if j == p.i {
			line = paint(fg(cKey).r("▌")+ansi.Cut(line, 1, in), cSel)
		}
		body = append(body, line)
		jj := j
		m.hit(Rect{1, 1 + len(body) - 1, in, 1}, func(m *Model) tea.Cmd { return p.run(m, jj) })
	}
	body = append(body, sep, " "+fg(cKey).bold().r("enter")+fg(cMut).r(" run  ")+fg(cKey).bold().r("↑↓")+fg(cMut).r(" choose  dimmed commands aren't available now"))
	hint := fg(cMut).r("on "+target+"  ") + fg(cKey).bold().r("esc") + fg(cMut).r(" close")
	return boxc(Rect{0, 0, w, len(body) + 2}, cFocus, fg(cFg).bold().r("Commands"), hint, "", body)
}
