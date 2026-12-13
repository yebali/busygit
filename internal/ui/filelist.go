package ui

import (
	"maps"
	"slices"
	"strings"

	"github.com/yebali/busygit/internal/git"
)

// fileList is a list of changed files drawn as a folder tree, with its cursor, folds and marks: the Files pane's (3),
// or the Diff pane's own (5) for changes the Files pane doesn't list.
type fileList struct {
	search     *fileSearch
	lastSearch string

	files   []git.FileChange // folder-tree order
	rows    []fileRow        // folder and file rows
	key     string           // the source files were read from
	gen     int
	want    string // the source being read
	wantGen int
	edits   int             // fEdits when files were read: behind fEdits, the list shows stages git hasn't done yet
	fi, top int             // the file under the cursor, the first row drawn
	dir     string          // the folder row under the cursor (its path, ending in /), or "" when the cursor is on file fi
	fold    map[string]bool // folded folders by path: they stay folded from one commit's files to the next
	marks   map[string]bool // marked files (space, a), by path
	follow  bool            // on the next draw the rows follow the cursor
}

// fileRow is one row of a file list. F is -1 for a folder row.
type fileRow struct {
	Depth  int
	Dir    string // a folder row's name, joined folders included
	Path   string // a folder row's path from the top, ending in /
	F      int    // index into files
	Lo, Hi int    // a folder row's files, subfolders included: files[Lo:Hi] (folder-tree order keeps them together)
}

type fnode struct {
	dirs  map[string]*fnode
	files []git.FileChange
}

// fileTree reorders files into folder-tree order (folders first, then by name) and builds the rows. A folder whose only child is a folder is joined into a single row.
func fileTree(fs []git.FileChange) ([]git.FileChange, []fileRow) {
	root := &fnode{dirs: map[string]*fnode{}}
	for _, f := range fs {
		n := root
		segs := strings.Split(f.Path, "/")
		for _, s := range segs[:len(segs)-1] {
			if n.dirs[s] == nil {
				n.dirs[s] = &fnode{dirs: map[string]*fnode{}}
			}
			n = n.dirs[s]
		}
		n.files = append(n.files, f)
	}
	var order []git.FileChange
	var rows []fileRow
	var walk func(n *fnode, depth int, dir string)
	walk = func(n *fnode, depth int, dir string) {
		for _, name := range slices.Sorted(maps.Keys(n.dirs)) {
			c := n.dirs[name]
			for len(c.dirs) == 1 && len(c.files) == 0 {
				for k, v := range c.dirs {
					name, c = name+"/"+k, v
				}
			}
			at := len(rows)
			rows = append(rows, fileRow{Depth: depth, Dir: name + "/", Path: dir + name + "/", F: -1, Lo: len(order)})
			walk(c, depth+1, dir+name+"/")
			rows[at].Hi = len(order)
		}
		// by name, not git's order (tracked before untracked), so staging or unstaging a file leaves it where it is
		slices.SortFunc(n.files, func(a, b git.FileChange) int { return strings.Compare(a.Path, b.Path) })
		for _, f := range n.files {
			rows = append(rows, fileRow{Depth: depth, F: len(order)})
			order = append(order, f)
		}
	}
	walk(root, 0, "")
	return order, rows
}

// load puts files read from source key in the list. A new source starts at the top with no marks; marks stay only on files still listed.
func (l *fileList) load(key string, gen int, files []git.FileChange) {
	var keepPath string
	if l.search != nil {
		if len(files) == 0 || key != l.search.key {
			l.cancelSearch()
		} else if len(l.search.hits) > 0 {
			keepPath = l.files[l.fi].Path
		}
	}
	if key != l.key {
		l.fi, l.dir, l.top, l.marks = 0, "", 0, nil
	}
	l.files, l.rows = fileTree(files)
	if s := l.search; s != nil && l.key != key {
		// 커밋 파일이 도착하기 전에 입력한 검색어는 새 목록에서 적용한다.
		l.fix()
		l.startSearch(key, s.from)
		l.search.q = s.q
	}
	if len(l.marks) > 0 {
		keep := map[string]bool{}
		for _, f := range l.marked(l.files) {
			keep[f.Path] = true
		}
		l.marks = keep
	}
	l.key, l.gen = key, gen
	if l.search != nil {
		l.updateSearch(l.search.q, keepPath)
		return
	}
	l.fix()
}

// shown is the files to draw for src: nil while they belong to a different source.
func (l *fileList) shown(src chgSource) []git.FileChange {
	if src.Key != "" && src.Key == l.key {
		return l.files
	}
	return nil
}

// cur is the file under the cursor among src's files; false on a folder row, which has no diff.
func (l *fileList) cur(src chgSource) (git.FileChange, bool) {
	fs := l.shown(src)
	if len(fs) == 0 || l.dir != "" {
		return git.FileChange{}, false
	}
	return fs[l.fi], true
}

// folder is the files of the folder row under the cursor.
func (l *fileList) folder() []git.FileChange {
	if i := slices.IndexFunc(l.rows, func(r fileRow) bool { return r.F < 0 && r.Path == l.dir }); i >= 0 {
		return l.files[l.rows[i].Lo:l.rows[i].Hi]
	}
	return nil
}

// shownRows is the rows left once the folded folders hide what is in them: the rows themselves while nothing is folded.
func (l *fileList) shownRows() []fileRow {
	if len(l.fold) == 0 {
		return l.rows
	}
	out := make([]fileRow, 0, len(l.rows))
	hide := -1 // rows deeper than this are inside a folded folder
	for _, r := range l.rows {
		if hide >= 0 && r.Depth > hide {
			continue
		}
		hide = -1
		out = append(out, r)
		if r.F < 0 && l.fold[r.Path] {
			hide = r.Depth
		}
	}
	return out
}

// curRow is where the cursor is in rows: on folder dir, or else on file fi. -1 if rows don't show it.
func (l *fileList) curRow(rows []fileRow) int {
	return slices.IndexFunc(rows, func(r fileRow) bool {
		if l.dir != "" {
			return r.F < 0 && r.Path == l.dir
		}
		return r.F == l.fi
	})
}

// setCursor puts the cursor on row r.
func (l *fileList) setCursor(r fileRow) {
	if r.F < 0 {
		l.dir = r.Path
		return
	}
	l.dir, l.fi = "", r.F
}

// fix keeps the cursor on a row that is shown: a folder that is gone leaves it on file fi, and a folded folder takes it from the rows it hides.
func (l *fileList) fix() {
	if len(l.files) == 0 {
		l.dir = ""
		return
	}
	l.fi = max(min(l.fi, len(l.files)-1), 0)
	if !slices.ContainsFunc(l.rows, func(r fileRow) bool { return r.F < 0 && r.Path == l.dir }) {
		l.dir = ""
	}
	rows := l.shownRows()
	if l.curRow(rows) >= 0 {
		return
	}
	at := l.dir
	if at == "" {
		at = l.files[l.fi].Path
	}
	for _, r := range rows {
		if r.F < 0 && l.fold[r.Path] && strings.HasPrefix(at, r.Path) {
			l.dir = r.Path
			return
		}
	}
}

// toggle folds the folder under the cursor, or opens it.
func (l *fileList) toggle() {
	if l.fold[l.dir] {
		delete(l.fold, l.dir)
	} else {
		if l.fold == nil {
			l.fold = map[string]bool{}
		}
		l.fold[l.dir] = true
	}
	l.follow = true
}

// move moves the cursor d rows, over the shown rows.
func (l *fileList) move(d int) {
	rows := l.shownRows()
	if len(rows) == 0 {
		return
	}
	l.setCursor(rows[max(min(l.curRow(rows)+d, len(rows)-1), 0)])
	l.follow = true
}

// under is the file under the cursor, or on a folder row every file in that folder: a copy, which stageNow may filter.
func (l *fileList) under(src chgSource) []git.FileChange {
	if l.dir != "" && len(l.shown(src)) > 0 {
		return slices.Clone(l.folder())
	}
	if f, ok := l.cur(src); ok {
		return []git.FileChange{f}
	}
	return nil
}

// marked is the marked files among fs, in list order.
func (l *fileList) marked(fs []git.FileChange) []git.FileChange {
	var out []git.FileChange
	for _, f := range fs {
		if l.marks[f.Path] {
			out = append(out, f)
		}
	}
	return out
}
