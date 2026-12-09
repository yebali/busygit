package ui

import (
	"context"
	"os"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/yebali/busygit/internal/git"
)

func init() {
	runs["b"] = func(m *Model, b *git.Branch) tea.Cmd { return m.input('b', b) }
	runs["w"] = func(m *Model, b *git.Branch) tea.Cmd { return m.input('w', b) }
	runs["B"] = (*Model).openBase
	runs["y"] = (*Model).copyPath
}

// copyText puts text on the clipboard (tests swap it out).
var copyText = copyToClipboard

// newBox is the create dialog for b (branch only) and w (worktree). ↑↓ moves through the fields in fields order.
type newBox struct {
	kind    byte // 'b' 'w'
	src     *git.Branch
	pick    byte // 'n' as a new branch, 'k' keep this branch as is
	opts    []string
	oi      int
	name    string
	err     string // name field error (CheckName, plus the folder check for w)
	keepErr string // folder check for the 'keep this branch' path
	fields  []string
	f, btn  int
}

// input opens a create dialog that has input fields. The base candidates are the selected branch and the root.
func (m *Model) input(kind byte, b *git.Branch) tea.Cmd {
	nb := &newBox{kind: kind, src: b, pick: 'n', btn: 1, opts: []string{b.Name}}
	for _, n := range []string{"develop", "release", "main"} {
		if n != b.Name && m.d.Snap.Get(n) != nil {
			nb.opts = append(nb.opts, n)
		}
	}
	nb.fields = []string{"base", "name", "btns"}
	if kind == 'w' {
		nb.fields = []string{"new", "base", "name", "btns"}
		if b.WT == nil {
			nb.fields = slices.Insert(nb.fields, 3, "keep")
			if !b.Root {
				nb.pick = 'k'
			}
		}
	}
	first := "name"
	if nb.pick == 'k' {
		first = "keep"
	}
	nb.f = slices.Index(nb.fields, first)
	nb.check(m)
	return m.open(nb)
}

func folderErr(p string) string {
	if _, err := os.Lstat(p); err == nil {
		return "The folder already exists: " + home(p)
	}
	return ""
}

func (nb *newBox) path(m *Model) string {
	if nb.pick == 'k' {
		return git.WorktreePath(m.d.Snap.Top, nb.src.Name)
	}
	return git.WorktreePath(m.d.Snap.Top, nb.name)
}

func (nb *newBox) check(m *Model) {
	nb.err = git.CheckName(m.ctx, git.Runner{Dir: m.dir}, m.d.Snap, nb.name)
	if nb.kind != 'w' {
		return
	}
	if nb.err == "" {
		nb.err = folderErr(git.WorktreePath(m.d.Snap.Top, nb.name))
	}
	if nb.src.WT == nil {
		nb.keepErr = folderErr(git.WorktreePath(m.d.Snap.Top, nb.src.Name))
	}
}

func (nb *newBox) ok() bool {
	if nb.pick == 'k' {
		return nb.keepErr == ""
	}
	return nb.err == ""
}

// move moves between fields. Landing on a choice row selects that choice; landing on the base or name field selects 'as a new branch'.
func (nb *newBox) move(d int) {
	nb.f = (nb.f + d + len(nb.fields)) % len(nb.fields)
	switch nb.fields[nb.f] {
	case "keep":
		nb.pick = 'k'
	case "new", "base", "name":
		nb.pick = 'n'
	}
}

func (nb *newBox) typed(m *Model, s string) {
	nb.name, nb.pick, nb.f = s, 'n', slices.Index(nb.fields, "name")
	nb.check(m)
}

func (nb *newBox) key(m *Model, k string) tea.Cmd {
	f := nb.fields[nb.f]
	switch k {
	case "esc":
		m.closeModal()
	case "up":
		nb.move(-1)
	case "down":
		nb.move(1)
	case "left", "right":
		d := 1
		if k == "left" {
			d = -1
		}
		if f == "base" {
			nb.oi = (nb.oi + d + len(nb.opts)) % len(nb.opts)
		} else if f == "btns" {
			nb.btn = (d + 1) / 2
		}
	case "enter":
		if f == "btns" && nb.btn == 0 {
			m.closeModal()
			return nil
		}
		return nb.create(m)
	default:
		if s, ok := editText(nb.name, k); ok {
			nb.typed(m, s)
		}
	}
	return nil
}

func (nb *newBox) paste(m *Model, s string) tea.Cmd {
	line, _, _ := strings.Cut(s, "\n")
	nb.typed(m, nb.name+strings.TrimRight(line, "\r"))
	return nil
}

// create does nothing while blocked.
func (nb *newBox) create(m *Model) tea.Cmd {
	if !nb.ok() {
		return nil
	}
	m.closeModal()
	r, base, name, path := git.Runner{Dir: m.d.Snap.Top}, nb.opts[nb.oi], nb.name, nb.path(m)
	switch {
	case nb.kind == 'b':
		return m.runBranch(name, "Creating "+name, "Created "+name, func(ctx context.Context) error { return git.CreateBranch(ctx, r, name, base) },
			created(name, "Created the "+name+" branch"))
	case nb.pick == 'k':
		src := nb.src.Name
		return m.runBranch(src, "Creating worktree for "+src, "Created worktree for "+src, func(ctx context.Context) error { return git.AddWorktree(ctx, r, path, "", src) },
			created(src, "Created a worktree at "+home(path)))
	}
	return m.runBranch(name, "Creating worktree for "+name, "Created worktree for "+name, func(ctx context.Context) error { return git.AddWorktree(ctx, r, path, name, base) },
		created(name, "Created a worktree at "+home(path)))
}

// created selects the new branch after a re-read (once selected, its tip row lights up).
func created(name, msg string) func(*Model) tea.Cmd {
	return func(m *Model) tea.Cmd {
		m.focus = FocusTree
		m.choose(name)
		return m.toast(ToastOK, msg)
	}
}

func (nb *newBox) view(m *Model) []string {
	var body []string
	add := func(field, s string, onClick func()) {
		if field != "" && nb.fields[nb.f] == field {
			s = paint(s, cSel)
		}
		body = append(body, s)
		if onClick != nil {
			m.hit(Rect{1, len(body), 200, 1}, func(*Model) tea.Cmd { onClick(); return nil })
		}
	}
	focus := func(field string) func() {
		return func() { nb.f = slices.Index(nb.fields, field); nb.move(0) }
	}
	radio := func(v byte, label string) string {
		if nb.pick == v {
			return " " + fg(cKey).r("(•)") + " " + fg(cFg).r(label)
		}
		return " ( ) " + fg(cFg).r(label)
	}
	ind, lab := " ", func(s string) string { return fg(cMut).r(s) }
	newOn := nb.pick == 'n'
	val := func(c, s string) string {
		if !newOn {
			c = cDim
		}
		return fg(c).r(s)
	}
	body = append(body, "")
	if nb.kind == 'w' {
		ind = "     "
		add("new", radio('n', "On a new branch"), focus("new"))
	}
	base := nb.opts[nb.oi]
	add("base", ind+lab("base  ")+val(cFg, "‹ ")+val(m.color(base), base)+val(cFg, " ›")+"  "+fg(cMut).r("←→ change"), func() {
		nb.f = slices.Index(nb.fields, "base")
		nb.move(0)
		nb.oi = (nb.oi + 1) % len(nb.opts)
	})
	name := val(cFg, nb.name)
	if nb.fields[nb.f] == "name" {
		name += fg(cKey).r("▏")
	}
	if nb.name == "" {
		name += fg(cDim).r("feature/what-it-does")
	}
	add("name", ind+lab("name  ")+name, focus("name"))
	note := fg(cMut).r("The base is saved to gh-merge-base")
	switch {
	case nb.name == "":
		note = fg(cMut).r(nb.err + " · the base is saved to gh-merge-base")
	case nb.err != "":
		note = fg(cErr).r("✗ " + nb.err)
	}
	add("", ind+"      "+note, nil)
	if nb.kind == 'w' {
		p := "feature/…"
		c := cMut
		if nb.name != "" {
			p, c = nb.name, cWt
		}
		add("", ind+lab("path  ")+val(c, home(git.WorktreePath(m.d.Snap.Top, p))), nil)
		kp := home(git.WorktreePath(m.d.Snap.Top, nb.src.Name))
		if nb.src.WT == nil {
			add("keep", radio('k', "Keep this branch ")+fg(cMut).r("("+nb.src.Name+")"), focus("keep"))
			c := cWt
			if newOn {
				c = cDim
			}
			add("", ind+lab("path  ")+fg(c).r(kp), nil)
			if nb.keepErr != "" {
				add("", ind+"      "+fg(cErr).r("✗ "+nb.keepErr), nil)
			}
		} else {
			add("", " "+fg(cDim).r(nb.src.Name+" already has a worktree"), nil)
			add("", ind+fg(cDim).r("path  "+home(nb.src.WT.Path)), nil)
		}
	}
	body = append(body, "")
	title := "New branch"
	if nb.kind == 'w' {
		title = "New worktree"
	}
	w := dlgWidth(m, append(body, title+"   ↑↓ move    "), 50)
	for i := range body {
		body[i] = fit(body[i], w-2)
	}
	btn := -1
	if nb.fields[nb.f] == "btns" {
		btn = nb.btn
	}
	body = append(body, buttons(m, "Create", btn, len(body)+1, func(m *Model, i int) tea.Cmd {
		if i == 0 {
			m.closeModal()
			return nil
		}
		return nb.create(m)
	}))
	hint := fg(cKey).bold().r("↑↓") + fg(cMut).r(" move")
	return boxc(Rect{0, 0, w, len(body) + 2}, cFocus, fg(cFg).bold().r(title), hint, "", body)
}

// left places the dialog to the right of the Branches pane (so the new-branch slot behind it stays visible). If there is no room, it is centered.
func (nb *newBox) left(m *Model, w int) int {
	if l := m.p.Tree.X + m.p.Tree.W + 1; !m.p.Narrow && l+w <= m.w {
		return l
	}
	return max((m.w-w)/2, 0)
}

// ghostRow is the new-branch slot row to repaint after the area behind the dialog has been dimmed.
type ghostRow struct {
	x, y int
	s    string
}

// ghostOf is the base the new branch will be created on, when the create dialog is open and 'as a new branch' is chosen.
func (m *Model) ghostOf() (*newBox, string) {
	if nb, ok := m.mod.(*newBox); ok && nb.pick == 'n' {
		return nb, nb.opts[nb.oi]
	}
	return nil, ""
}

// ghostLine is the new-branch slot row of the branch list.
func (m *Model) ghostLine(w int) string {
	nb, _ := m.ghostOf()
	if nb == nil {
		return ""
	}
	name := nb.name
	if name == "" {
		name = "new-branch"
	}
	wt := ""
	if nb.kind == 'w' {
		wt = wtMark + " "
	}
	return fit(" "+fg(cConn).r("└┄ ")+"  "+fg(cFg).r(name)+" "+wt+fg(cKey).r("will go here"), w)
}

// openBase handles B: choosing base again. The selected branch and the branches below it are excluded from the candidates.
func (m *Model) openBase(b *git.Branch) tea.Cmd {
	cands := m.baseCands(b)
	if len(cands) == 0 {
		return m.toast(ToastTip, "No branch to use as the base")
	}
	items := make([]ListItem, len(cands))
	sel := 0
	for i, x := range cands {
		desc := ""
		switch {
		case x.Name == b.Base:
			sel, desc = i, "current base · guessed"
			if b.Recorded {
				desc = "current base · saved"
			}
		case x.Root:
			desc = "root"
		case x.WT != nil:
			desc = "in use by a worktree"
		}
		items[i] = ListItem{Label: x.Name, Desc: desc}
	}
	name, cur, rec := b.Name, b.Base, b.Recorded
	top := []string{fg(cMut).r("Saves the chosen branch to gh-merge-base and moves this branch under it in the tree")}
	m.list(name+" · change base", top, items, sel, nil, "Change", func(m *Model, i int) tea.Cmd {
		x := cands[i].Name
		if x == cur && rec {
			return m.toast(ToastTip, "That's already the base")
		}
		r := git.Runner{Dir: m.d.Snap.Top}
		return m.runBranch(name, "Changing base of "+name+" to "+x, "Changed base of "+name+" to "+x, func(ctx context.Context) error { return git.SetBase(ctx, r, name, x) }, func(m *Model) tea.Cmd {
			m.choose(name)
			return m.toast(ToastOK, "Changed the base to "+x+" · saved to gh-merge-base")
		})
	})
	return nil
}

// copyPath handles y: puts the worktree path on the clipboard.
func (m *Model) copyPath(b *git.Branch) tea.Cmd {
	if m.busyOp != "" {
		return m.toast(ToastTip, "Already working on it")
	}
	path := b.WT.Path
	spin := m.beginBranch(b.Name, "Copying worktree path for "+b.Name, "Copied worktree path for "+b.Name)
	return tea.Batch(spin, func() tea.Msg {
		return opDone{err: copyText(path), noReload: true, done: func(m *Model) tea.Cmd {
			return m.toast(ToastOK, "Copied the path · "+home(path))
		}}
	})
}
