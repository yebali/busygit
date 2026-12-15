package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// helpKeys 는 모든 키와 커밋 및 미커밋 창의 기호 범례를 제공한다.
var helpKeys = [][2]string{
	{"↑↓", "Move"}, {"←→  tab", "Switch pane · → steps from Branches into Commits, then into the Diff pane's file tree and the diff; ← steps back out"},
	{"1–5", "Jump to a pane · 1 Folder  2 Branches  3 Files (this folder's uncommitted changes)  4 Commits  5 Diff (the number in each pane title)"},
	{"enter", "Show the selected branch's uncommitted changes (the ✓ branch's in Files, another worktree's in Diff) · the selected commit's files in Diff · on 'origin only', fold or open the group · on a file: the diff · on a folder: fold or open it (▸ folded)"}, {"/", "Search paths in Files or Diff, including after selecting a commit in Commits · elsewhere search branches or tags (↑↓ prev·next)"}, {"[  ]", "Branches pane: switch between branches and tags (◆ newest first)"}, {":  ctrl+p", "Commands"},
	{"f", "Fetch · only refreshes where origin is · also by itself every 5 min while focused"}, {"p", "Pull · fetches, then fast-forwards; if diverged, asks how: rebase, merge or reset to origin"},
	{"P", "Push · -u the first time, asks for --force-with-lease if diverged"},
	{"b", "New branch · creates just the branch"}, {"B", "Change base"},
	{"r", "Rebase · moves the current branch (✓) onto the selected one. On the current branch, onto the latest base. Updates the saved base if it changes"},
	{"m", "Merge · merges the selected branch into the current one (✓). Pick merge commit, fast-forward, squash or cherry-pick"},
	{"d", "Delete · choose how far, or delete the selected origin-only branch · on uncommitted files: discard the marked ones, or the file or folder under the cursor (new files are deleted)"},
	{"space", "Check out · a branch with its own worktree takes you to that worktree · a branch only on origin (○): here or in a new worktree · on uncommitted files: mark a file, or on a folder its files"},
	{"a", "On uncommitted files: mark them all, or clear the marks"},
	{"s", "On uncommitted files: stage the marked ones, or the file or folder under the cursor"}, {"u", "On uncommitted files: unstage the marked ones, or the file or folder under the cursor"},
	{"w", "New worktree · on a new branch, or for this branch"}, {"y", "Copy the worktree path"},
	{"c", "Copy the full commit ID in Commits (4) · also ⌘C, Ctrl+C or Ctrl+Shift+C"},
	{"t", "New tab · open another project from recent, same folder or worktrees, or type a path starting with ~/"}, {"{  }", "Previous · next tab · drag a tab to move it"}, {"x", "Close tab"},
	{"Folder", "↑ at the top of Branches · enter opens a project in a new tab"},
	{"=", "Reset pane sizes · drag the borders between panes to resize"}, {"?", "All keys"}, {"esc", "Cancel · back"}, {"q", "Quit"},
	{"Legend", "✓ current branch  [W] in another worktree  ● commit  ◉ merge  ◌ uncommitted changes  ±3 uncommitted files  ○ only on origin  ◆ tag"},
	{"", "origin after a name: origin has the same commit  origin/name where origin is  ↑ to push  ↓ to pull (before the hash)  ∅ no remote  ✗ remote gone"},
	{"", "dim chip merged  gray deleted branch  M modified  A added  D deleted  R renamed"},
	{"", "uncommitted files, colored as in git status: green staged (added for the next commit)  red not staged (changed or new)  violet marked"},
}

type help struct {
	q string
	i int
}

func (h *help) rows(m *Model) [][2]string {
	all := m.helpRows()
	q := strings.ToLower(strings.TrimSpace(h.q))
	if q == "" {
		return all
	}
	var out [][2]string
	for _, r := range all {
		if strings.Contains(strings.ToLower(r[0]), q) || strings.Contains(strings.ToLower(r[1]), q) {
			out = append(out, r)
		}
	}
	return out
}

func (h *help) run(m *Model, i int) tea.Cmd {
	rs := h.rows(m)
	if i < 0 || i >= len(rs) {
		return nil
	}
	k := rs[i][0]
	m.closeModal()
	return m.helpKey(k)
}

func (h *help) key(m *Model, k string) tea.Cmd {
	n := len(h.rows(m))
	switch k {
	case "esc":
		m.closeModal()
	case "enter":
		return h.run(m, h.i)
	case "up":
		h.i = max(h.i-1, 0)
	case "down":
		h.i = min(h.i+1, max(n-1, 0))
	default:
		if q, ok := editText(h.q, k); ok {
			h.q, h.i = q, 0
		}
	}
	return nil
}

func (h *help) paste(_ *Model, s string) tea.Cmd { h.q += s; h.i = 0; return nil }

func (h *help) view(m *Model) []string {
	w := min(96, m.w-4)
	in := w - 2
	var body []string
	if h.q != "" {
		body = append(body, " "+fg(cKey).bold().r("/")+" "+h.q+fg(cKey).r("▏"), "")
	}
	rs := h.rows(m)
	col := 10
	if m.vimOn() {
		col = 16 // ctrl+d와 ctrl+u가 들어갈 공간
	}
	rows := max(m.h-10, 3)
	top := max(min(h.i-rows/2, len(rs)-rows), 0)
	for j := top; j < len(rs) && j < top+rows; j++ {
		line := fit(" "+fg(cKey).bold().r(fit(rs[j][0], col))+" "+fg(cFg).r(rs[j][1]), in)
		if j == h.i {
			line = paint(fg(cKey).r("▌")+ansi.Cut(line, 1, in), cSel)
		}
		body = append(body, line)
		jj := j
		m.hit(Rect{1, len(body), in, 1}, func(m *Model) tea.Cmd { return h.run(m, jj) })
	}
	if len(rs) == 0 {
		body = append(body, " "+fg(cMut).r("No key matches '"+strings.TrimSpace(h.q)+"'"))
	}
	body = append(body, "", " "+fg(cMut).r("Keys work with a Korean input source too. Can't remember a key? Press : to find it by name"))
	title := fg(cFg).bold().r("All keys") + "  " + fg(cKey).bold().r("enter") + fg(cMut).r(" run")
	return boxc(Rect{0, 0, w, len(body) + 2}, cFocus, title, fg(cKey).bold().r("esc")+fg(cMut).r(" close"), "", body)
}

func (m *Model) helpKey(k string) tea.Cmd {
	switch {
	case strings.HasPrefix(k, ":"):
		return m.openPalette()
	case k == "↑↓" || k == "←→  tab" || k == "1–5" || k == "esc" || k == "Legend" || k == "" || vimOnly(k):
		return nil
	case k == "dd" || k == "yy":
		k = k[:1]
	case k == "[  ]":
		k = "]"
	case k == "{  }":
		k = "}"
	case k == "Folder":
		k = "t"
	}
	return m.press(k)
}
