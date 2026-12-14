package ui

import (
	"maps"
	"slices"
	"strings"

	"github.com/yebali/busygit/internal/git"
)

// fileList 는 3번 파일 창이나 5번 변경 내용 창이 사용하는 폴더 트리와 커서, 접힘, 선택 표시를 담는다.
type fileList struct {
	search     *fileSearch
	lastSearch string

	files   []git.FileChange // 폴더 트리 순서
	rows    []fileRow        // 폴더와 파일 행
	key     string           // 파일을 읽은 출처
	gen     int
	want    string // 현재 읽는 출처
	wantGen int
	edits   int             // 파일을 읽을 때의 fEdits가 현재보다 작으면 Git 처리 전 상태를 표시 중이다.
	fi, top int             // 커서가 가리키는 파일과 첫 표시 행
	dir     string          // 선택 폴더 경로는 /로 끝나며 파일 선택 시 빈 문자열
	fold    map[string]bool // 커밋을 이동해도 유지할 경로별 접힘 상태
	marks   map[string]bool // 공백이나 a로 표시한 파일 경로
	follow  bool            // 다음에 그릴 때 커서를 따라 스크롤한다.
}

// fileRow 는 파일 목록의 한 행이다. 폴더면 F가 -1이다.
type fileRow struct {
	Depth  int
	Dir    string // 합친 폴더를 포함한 행 이름
	Path   string // 최상위부터 시작해 /로 끝나는 폴더 경로
	F      int    // files의 인덱스
	Lo, Hi int    // 하위 폴더까지 포함한 연속 파일 범위 files[Lo:Hi]
}

type fnode struct {
	dirs  map[string]*fnode
	files []git.FileChange
}

// fileTree 는 폴더 우선, 이름순으로 파일을 정렬해 행을 만든다. 유일한 자식이 폴더라면 한 행으로 합친다.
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
		// 스테이징 여부가 달라져도 위치를 유지하도록 추적 여부와 무관하게 이름순으로 정렬한다.
		slices.SortFunc(n.files, func(a, b git.FileChange) int { return strings.Compare(a.Path, b.Path) })
		for _, f := range n.files {
			rows = append(rows, fileRow{Depth: depth, F: len(order)})
			order = append(order, f)
		}
	}
	walk(root, 0, "")
	return order, rows
}

// load 는 읽은 파일을 목록에 넣는다. 출처가 달라지면 처음부터 시작하며 같은 출처에서는 남아 있는 파일의 표시만 유지한다.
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

// shown 은 src에서 표시할 파일을 반환한다. 다른 출처의 파일이면 nil이다.
func (l *fileList) shown(src chgSource) []git.FileChange {
	if src.Key != "" && src.Key == l.key {
		return l.files
	}
	return nil
}

// cur 는 src의 커서 위치 파일을 반환한다. 폴더에는 변경 내용이 없으므로 false다.
func (l *fileList) cur(src chgSource) (git.FileChange, bool) {
	fs := l.shown(src)
	if len(fs) == 0 || l.dir != "" {
		return git.FileChange{}, false
	}
	return fs[l.fi], true
}

// folder 는 선택한 폴더 행의 파일들을 반환한다.
func (l *fileList) folder() []git.FileChange {
	if i := slices.IndexFunc(l.rows, func(r fileRow) bool { return r.F < 0 && r.Path == l.dir }); i >= 0 {
		return l.files[l.rows[i].Lo:l.rows[i].Hi]
	}
	return nil
}

// shownRows 는 접힌 폴더 안의 행을 뺀다. 접힌 폴더가 없으면 원래 행을 반환한다.
func (l *fileList) shownRows() []fileRow {
	if len(l.fold) == 0 {
		return l.rows
	}
	out := make([]fileRow, 0, len(l.rows))
	hide := -1 // 이 깊이를 넘으면 접힌 폴더 안이다.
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

// curRow 는 선택한 폴더나 파일의 행 위치를 반환한다. 표시되지 않으면 -1이다.
func (l *fileList) curRow(rows []fileRow) int {
	return slices.IndexFunc(rows, func(r fileRow) bool {
		if l.dir != "" {
			return r.F < 0 && r.Path == l.dir
		}
		return r.F == l.fi
	})
}

// setCursor 는 커서를 r행에 놓는다.
func (l *fileList) setCursor(r fileRow) {
	if r.F < 0 {
		l.dir = r.Path
		return
	}
	l.dir, l.fi = "", r.F
}

// fix 는 커서를 보이는 행에 둔다. 폴더가 사라지면 파일로, 접힘으로 가려지면 해당 폴더로 이동한다.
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

// toggle 은 선택한 폴더를 접거나 펼친다.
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

// move 는 보이는 행 기준으로 d행 이동한다.
func (l *fileList) move(d int) {
	rows := l.shownRows()
	if len(rows) == 0 {
		return
	}
	l.setCursor(rows[max(min(l.curRow(rows)+d, len(rows)-1), 0)])
	l.follow = true
}

// under 는 선택한 파일이나 폴더 안의 모든 파일을 복사해 반환한다. stageNow에서 걸러낼 수 있다.
func (l *fileList) under(src chgSource) []git.FileChange {
	if l.dir != "" && len(l.shown(src)) > 0 {
		return slices.Clone(l.folder())
	}
	if f, ok := l.cur(src); ok {
		return []git.FileChange{f}
	}
	return nil
}

// marked 는 fs 중 표시한 파일을 목록 순서대로 반환한다.
func (l *fileList) marked(fs []git.FileChange) []git.FileChange {
	var out []git.FileChange
	for _, f := range fs {
		if l.marks[f.Path] {
			out = append(out, f)
		}
	}
	return out
}
