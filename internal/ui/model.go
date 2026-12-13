package ui

import (
	"context"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/yebali/busygit/internal/git"
	"github.com/yebali/busygit/internal/graph"
	"github.com/yebali/busygit/internal/state"
)

// Data is the repo state read once.
type Data struct {
	Snap    *git.Snapshot
	Rels    map[string]git.Rel
	Ori     map[string]git.OriRel
	Log     []git.Commit // WithWIP applied
	LogDone bool
	Colors  map[string]string // branch → color
}

type Focus int

const (
	FocusTree Focus = iota
	FocusGraph
	FocusFiles
	FocusDiff
	FocusWD    // Folder pane
	FocusDTree // the file tree on the left of the Diff pane
)

type ToastKind int

const (
	ToastOK ToastKind = iota
	ToastTip
	ToastErr
)

type toastBox struct {
	kind  ToastKind
	lines []string
	id    int
}

type toastExpire struct{ id int }

type dataMsg struct {
	branchRefresh bool // completes the active branch operation after its view is refreshed
	d             *Data
	logr          *git.LogReader
	err           error
	then          func(*Model) tea.Cmd // what to do after the reload
	dir           string               // folder that was read
	vanished      bool                 // the current worktree vanished, so the main folder was read
	light         bool                 // status only (history left as is)
	sig           git.Sig              // signature just before the read
	seq           int                  // read sequence number (stale older reads are dropped)
	tab           *tabState            // tab that started the read
}

type hitArea struct {
	r   Rect
	act func(*Model) tea.Cmd
}

// tabState is the view state one tab keeps for itself: repo, selected branch, cursor, scroll, loaded changes.
// It is embedded in Model so the current tab's fields are used directly as m.d, m.sel; switching tabs swaps the whole thing.
type tabState struct {
	diffView
	activity         branchActivity
	dir              string
	d                *Data
	logr             *git.LogReader
	focus            Focus
	sel              string                // selected branch name, or tagPrefix + tag name
	tagView          bool                  // the Branches pane lists tags
	otherSel         string                // the selection the other view ([ ]) comes back to
	srcBranch        bool                  // the Diff pane shows the selected branch's uncommitted changes (otherwise the cursor commit's changes)
	diffFrom3        bool                  // the Diff pane shows the Files pane's list: the way in was the Files pane
	tTop             int                   // top line of the tree
	tFollow          bool                  // on the next draw the tree follows the selected line
	originFold       bool                  // the "origin only" group is folded into its title row
	idx              map[string]int        // hash → Log index
	tagIdx           map[string][]*git.Tag // hash → tags (tagsAt)
	reach            map[string]map[string]bool
	lay              *graph.Layout
	marks            map[string]byte // hash → commits to push/pull (oriMarks)
	gTop             int             // top line of the commit graph
	gCursor          string          // cursor commit hash
	centerTip        bool            // on the next draw, center the selected branch's tip
	gen              int             // number of times state was reloaded (basis for reloading worktree changes)
	wt               fileList        // the Files pane's list: this folder's uncommitted changes
	pick             fileList        // the Diff pane's own list, for changes the Files pane doesn't list
	diffWant         string
	diffWantGen      int
	fEdits           int       // stages and unstages shown before git did them (stageNow)
	loading          bool      // reloading
	loadSeq, applied int       // last started / last applied load sequence number
	sig              git.Sig   // signature of the last loaded state
	bgFetch          bool      // a background fetch is running (autoFetch)
	bgFetchAt        time.Time // when the last background fetch started: paces them, failed ones too
	fetchFailed      bool      // the last background fetch failed (shown next to "last fetch")
}

type Model struct {
	*tabState               // current tab
	tabs                    []*tabState
	opening                 string            // name of the folder being opened in a new tab
	pending                 []string          // folders of last session's tabs being reopened
	order                   []string          // folder order of the tabs left open last time (where reopened tabs get slotted in)
	recent                  []string          // recently opened folders (new-tab picker)
	accounts                map[string]string // origin URL → the gh account that last reached it, when not the configured one
	statePath               string
	w, h                    int
	p                       Panes
	pet                     petState
	sizes                   state.Sizes
	t                       *toastBox
	tid                     int
	hits                    []hitArea
	clickAt                 spot      // pointer position for the active hit callback
	selChanged              bool      // the selected branch changed (the commit graph scrolls to its end line)
	img, imgAsk             bool      // stem drawn as an image; asking whether the terminal accepts images
	petLag                  float64   // how far left of its cells, in cell-size units (16t), the terminal draws the pet's picture
	cellW, cellH            int       // size of one terminal cell (pixels)
	stems                   []stemImg // stem images the terminal holds, least recently shown first
	anchor                  *spot     // where a note attaches in this frame: just past the name on the focused pane's selected row
	flashAt                 time.Time // when the selected tip row lit up; it fades back over tipFade
	ghost                   *ghostRow
	readFiles               func(ctx context.Context, src chgSource) ([]git.FileChange, error)
	readDiff                func(ctx context.Context, src chgSource, f git.FileChange) (git.FileDiff, error)
	rzHover, rzDrag, rzShow rzOn   // border hover, drag, blocked-reason display
	rzWhy                   string // blocked reason to show on the border
	rzSeq                   int
	rzStart                 [3]int    // drag start x, y, value
	tabDrag                 *tabState // the tab being dragged along the tab line
	tabSpans                []Rect    // where each tab was drawn on the tab line (zero if hidden); nil until a moved tab is drawn again
	saveWarned              bool
	mod                     modal        // open dialog
	search                  *searchState // open search line
	vim                     vimState     // Vim keys sequence in progress
	lastSearch              string       // the last search closed with enter (vim n and N)
	hinted                  map[string]bool
	fetching                bool
	busyOp                  string     // name of the running operation
	stageQ                  []stageJob // stages and unstages waiting for git, in order
	spin                    int
	ctx                     context.Context // operation context, canceled on exit
	cancel                  context.CancelFunc
	startDir                string // folder it started in (compared on exit to decide whether to follow)
	hereFlash               bool
	focused                 bool                                 // terminal focus (without it, outside changes are not checked)
	quitting                bool                                 // quit when the operation finishes
	after                   func(time.Duration, tea.Msg) tea.Cmd // disables timers in tests
	now                     func() time.Time
}

func defaultAfter(d time.Duration, msg tea.Msg) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return msg })
}

// loadSnap reads and classifies the state (does not read history).
func loadSnap(ctx context.Context, dir string, prev map[string]string) (*Data, error) {
	s, err := git.Load(ctx, dir)
	if err != nil {
		return nil, err
	}
	rels, ori, err := git.Classify(ctx, s)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, b := range s.All() {
		names = append(names, b.Name)
	}
	return &Data{Snap: s, Rels: rels, Ori: ori, Colors: AssignColors(names, prev)}, nil
}

// loadData reads the state, then the first batch of history. The rest of the history is read on through the returned LogReader.
func loadData(ctx context.Context, dir string, prev map[string]string) (*Data, *git.LogReader, error) {
	d, err := loadSnap(ctx, dir, prev)
	if err != nil {
		return nil, nil, err
	}
	lr, err := git.StartLog(ctx, git.Runner{Dir: d.Snap.Dir})
	if err != nil {
		return nil, nil, err
	}
	cs, done, err := lr.Next(git.FirstBatch)
	if err != nil {
		lr.Close()
		return nil, nil, err
	}
	if done {
		lr = nil
	}
	d.Log, d.LogDone = git.WithWIP(cs, d.Snap), done
	return d, lr, nil
}

// New reads the first state right away. It returns git.ErrNotRepo if dir is not a repo.
func New(dir, statePath string) (*Model, error) {
	sig, _ := git.ReadSig(context.Background(), dir) // before reading: anything that changes afterwards is caught by the next check
	d, lr, err := loadData(context.Background(), dir, nil)
	if err != nil {
		return nil, err
	}
	m := newWith(d, 0, 0)
	m.dir, m.startDir, m.statePath, m.logr, m.sig = dir, dir, statePath, lr, sig
	if statePath != "" {
		m.sizes = state.Load(statePath)
		m.pet.prefs = state.LoadPet(statePath)
		if m.pet.prefs.Enabled {
			m.refreshPetPacks()
		}
		m.recent = state.LoadDirs(recentPath(statePath))
		m.accounts = state.LoadMap(accountsPath(statePath))
		m.remember(d.Snap.Dir)
		m.restoreTabs()
		m.relayout()
	}
	m.imgAsk, m.img = stemEnv()
	m.petLag = petLagEnv(os.Getenv("TERM_PROGRAM"), os.Getenv("TERM_PROGRAM_VERSION"))
	return m, nil
}

func newWith(d *Data, w, h int) *Model {
	m := &Model{tabState: &tabState{d: d}, w: w, h: h, after: defaultAfter, now: time.Now, focused: true, cellW: 8, cellH: 17, hinted: map[string]bool{}, readFiles: defaultReadFiles, readDiff: defaultReadDiff}
	m.tabs = []*tabState{m.tabState}
	m.pet.art.packs = builtInPets
	m.pet.offset = .42
	if d.Snap != nil {
		m.dir, m.startDir = d.Snap.Dir, d.Snap.Dir
	}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	m.initTab()
	m.relayout()
	m.centerTip = true
	return m
}

// initTab is the initial state of a just-loaded tab: it selects the current branch and puts the cursor at its tip.
func (m *Model) initTab() {
	m.srcBranch, m.centerTip = true, true
	m.sel = m.defaultSel()
	if b := m.selected(); b != nil {
		m.gCursor = b.Tip
	}
}

// relayout recomputes the pane layout. It depends on the number of branches and whether there is a file to view, so it is called at the end of every Update.
func (m *Model) relayout() {
	switch m.focus {
	case FocusTree, FocusWD:
		m.srcBranch, m.diffFrom3 = true, false
	case FocusGraph:
		m.diffFrom3 = false
	case FocusFiles:
		m.diffFrom3 = true
	}
	for range 2 { // the files being viewed are gone (committed, discarded): back where they came from, which may have lost them too
		if m.focus != FocusFiles && m.focus != FocusDTree && m.focus != FocusDiff {
			break
		}
		v := m.listOf(m.focus)
		if has, known := v.has(); !known || has {
			break
		}
		m.focus = v.back
	}
	if m.focus == FocusDTree && m.diffOnly() { // the Diff pane leaves out its tree: the Files pane stands in for it
		m.focus = FocusFiles
	}
	if m.focus == FocusFiles || m.focus == FocusDTree {
		m.search = nil
	}
	if m.focus != FocusFiles {
		m.wt.cancelSearch()
	}
	if m.focus != FocusDTree {
		m.pick.cancelSearch()
	}
	has, _ := m.hasFiles()
	gh := m.graphH()
	prev := m.p
	m.p = Compute(m.w, m.h, m.sizes, Hint{TreeRows: len(m.branchRows()), TreeFit: m.treeFit(), HasFiles: has})
	m.wt.resize(prev.Files.H, m.p.Files.H)
	m.pick.resize(prev.DiffB.H, m.p.DiffB.H)
	if m.focus == FocusWD && m.p.WD.H == 0 { // the window got short and the Folder pane was dropped
		m.focus = FocusTree
	}
	if m.graphH() != gh { // keep the line being viewed visible even when the commit graph height changes
		if m.srcBranch {
			m.centerTip = true
		} else {
			m.follow()
		}
	}
}

func (m *Model) defaultSel() string {
	if m.tagView {
		if len(m.d.Snap.Tags) == 0 {
			return ""
		}
		return tagID(m.d.Snap.Tags[0].Name)
	}
	if m.d.Snap.Here != "" && m.d.Snap.Get(m.d.Snap.Here) != nil {
		return m.d.Snap.Here
	}
	for _, n := range git.RootNames {
		if m.d.Snap.Get(n) != nil {
			return n
		}
	}
	if len(m.d.Snap.Branches) > 0 {
		return m.d.Snap.Branches[0].Name
	}
	return ""
}

func (m *Model) selected() *git.Branch { return m.d.Snap.Get(m.sel) }

// commit is the commit for hash in the loaded history.
func (m *Model) commit(h string) *git.Commit {
	if m.idx == nil {
		m.idx = make(map[string]int, len(m.d.Log))
		for i, c := range m.d.Log {
			m.idx[c.Hash] = i
		}
	}
	if i, ok := m.idx[h]; ok {
		return &m.d.Log[i]
	}
	return nil
}

// logChanged clears computed values when history or state changes.
func (m *Model) logChanged() { m.idx, m.tagIdx, m.reach, m.lay, m.marks = nil, nil, nil, nil, nil }

func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.after(pollEvery, pollTick{})}
	if m.logr != nil {
		cmds = append(cmds, readMore(m.logr))
	}
	if m.img || m.imgAsk {
		cmds = append(cmds, tea.Raw(stemAsk))
	}
	for _, dir := range m.pending {
		cmds = append(cmds, m.loadTab(dir, true))
	}
	if len(m.pending) > 0 {
		cmds = append(cmds, m.after(80*time.Millisecond, spinTick{}))
	}
	return tea.Batch(cmds...)
}

// CdTarget is the folder the shell should follow on exit: the current folder's path if it differs from the start folder.
func (m *Model) CdTarget() string {
	if !sameDir(m.dir, m.startDir) {
		return m.dir
	}
	return ""
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if raw, ok := msg.(tea.RawMsg); ok {
		if _, pet := raw.Msg.(petGraphicsPacket); pet {
			// Bubble Tea has queued these bytes. Reconcile with the latest pose,
			// including a hide or resize that arrived while the packet was pending.
			m.pet.art.writing = false
			if m.ctx.Err() != nil {
				return m, m.exitTerminal()
			}
			return m, m.syncPet()
		}
	}
	if _, ok := msg.(petTick); ok {
		m.stepPet()
		return m, m.syncPet()
	}
	m.pet.background = nil
	cmd := m.update(msg)
	if m.selChanged {
		m.selChanged = false
		m.centerTip = m.focus == FocusTree
		m.flashAt = m.now()
		cmd = tea.Batch(cmd, m.after(fadeFrame, fadeTick{m.flashAt}))
	}
	m.relayout()
	return m, tea.Batch(cmd, m.syncChanges(), m.syncStems(), m.syncPet())
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		if m.img { // changing the font size also changes the window size
			return tea.Raw(askCell)
		}
	case uv.KittyGraphicsEvent:
		if m.imgAsk && msg.Options.ID == stemProbe && string(msg.Payload) == "OK" {
			m.img = true
		}
	case uv.CellSizeEvent:
		if msg.Width > 0 && msg.Height > 0 {
			m.cellW, m.cellH = msg.Width, msg.Height
		}
	case tea.KeyPressMsg:
		k := msg.String()
		if m.vimOn() {
			return m.vimKey(msg, k)
		}
		if m.mod == nil && !m.typing() { // outside text-input dialogs, keys pressed in Korean input mode are also read as Latin keys
			k = latinKey(msg, k)
		}
		return m.press(k)
	case tea.MouseClickMsg, tea.MouseMotionMsg, tea.MouseReleaseMsg, rzHide:
		if _, ok := msg.(tea.MouseClickMsg); ok {
			m.vim.pend, m.vim.count = "", 0 // a click drops a vim sequence in progress
		}
		if m.dragPet(msg) {
			return nil
		}
		if c, ok := msg.(tea.MouseClickMsg); ok && m.mod != nil {
			return m.click(c)
		}
		if cmd, ok := m.mouseTab(msg); ok {
			return cmd
		}
		if cmd, ok := m.mouseRz(msg); ok {
			return cmd
		}
		if c, ok := msg.(tea.MouseClickMsg); ok {
			return m.click(c)
		}
	case tea.MouseWheelMsg:
		mm := msg.Mouse()
		d := 3
		if mm.Button == tea.MouseWheelUp {
			d = -3
		}
		switch {
		case in(m.p.Tree, mm.X, mm.Y):
			m.tTop = max(m.tTop+d, 0)
		case in(m.p.Graph, mm.X, mm.Y):
			m.gTop += d
			m.clampG()
		case in(m.p.Files, mm.X, mm.Y):
			m.wt.top, m.wt.follow = max(m.wt.top+d, 0), false
		case in(m.p.DiffB, mm.X, mm.Y):
			if tree, _ := m.diffRects(m.p.DiffB); in(tree, mm.X, mm.Y) {
				l := m.listOf(FocusDTree).l
				l.top, l.follow = max(l.top+d, 0), false
			} else {
				m.dTop = max(m.dTop+d, 0)
			}
		}
	case toastExpire:
		if m.t != nil && m.t.id == msg.id {
			m.t = nil
		}
	case tea.PasteMsg:
		if p, ok := m.mod.(paster); ok {
			return p.paste(m, msg.Content)
		} else if l := m.searchingFiles(); l != nil {
			l.pasteSearch(msg.Content)
		} else if m.search != nil {
			m.search.q += msg.Content
			if hs := m.searchHits(); len(hs) > 0 {
				m.choose(hs[0])
			}
		}
	case dataMsg:
		if !m.alive(msg.tab) { // read of a closed tab
			if msg.logr != nil {
				msg.logr.Close()
			}
			return nil
		}
		return m.within(msg.tab, func() tea.Cmd { return m.apply(msg) })
	case logMsg:
		for _, t := range m.tabs {
			if t.logr == msg.lr {
				return m.within(t, func() tea.Cmd { return m.applyLog(msg) })
			}
		}
	case changesMsg:
		return m.within(msg.tab, func() tea.Cmd { return m.applyChanges(msg) })
	case diffMsg:
		return m.within(msg.tab, func() tea.Cmd { return m.applyDiff(msg) })
	case tabMsg:
		return m.applyTab(msg)
	case fadeTick:
		if msg.at.Equal(m.flashAt) && m.now().Sub(msg.at) < tipFade { // a newer selection runs its own ticks
			return m.after(fadeFrame, msg)
		}
	case hereFlashOff:
		m.hereFlash = false
	case opDone:
		return m.applyOp(msg)
	case petImported:
		return m.applyPetImport(msg)
	case bgFetchDone:
		return m.within(msg.tab, func() tea.Cmd { m.applyBgFetch(msg); return nil })
	case stageDone:
		return m.applyStage(msg)
	case tea.FocusMsg:
		m.focused = true
		imeIn()
		return m.reload()
	case tea.BlurMsg:
		m.focused = false
		imeOut()
	case pollTick:
		return m.poll()
	case pollMsg:
		return m.applyPoll(msg)
	case spinTick:
		if m.spinning() {
			m.spin++
			return m.after(80*time.Millisecond, spinTick{})
		}
	}
	return nil
}

// press handles one key. The key hint line and the palette also come through here.
func (m *Model) press(k string) tea.Cmd {
	if k == "ctrl+c" {
		return m.quit(true)
	}
	if m.mod != nil {
		return m.mod.key(m, k)
	}
	if l := m.searchingFiles(); l != nil && m.fileSearchKey(l, k) {
		return nil
	}
	if m.search != nil {
		if cmd, ok := m.searchKey(k); ok {
			return cmd
		}
	}
	switch k {
	case "q":
		return m.quit(false)
	case "f":
		return m.fetch()
	case ":", "ctrl+p":
		return m.openPalette()
	case "?":
		return m.open(&help{})
	case "/":
		return m.startSearch()
	case "esc":
		if m.pet.held != nil {
			m.pet.held = nil
			return nil
		}
		m.t = nil
		if m.focus == FocusWD {
			m.focus = FocusTree
		}
		return nil
	case "=":
		return m.resetSizes()
	case "t":
		return m.openPicker()
	case "[", "]": // only two views, so both keys flip between them
		m.focus = FocusTree
		m.switchView()
		return nil
	case "{", "}":
		return m.stepTab(k)
	case "x":
		return m.closeTab()
	case "1", "2", "3", "4", "5":
		return m.goPane(k)
	case "tab": // same as →; on the last pane (diff) it goes back to branches
		if k = "right"; m.focus == FocusDiff {
			m.focus = FocusTree
			return nil
		}
	}
	switch m.focus {
	case FocusWD:
		if cmd, ok := m.wdKey(k); ok {
			return cmd
		}
	case FocusTree:
		if cmd, ok := m.treeKey(k); ok {
			return cmd
		}
	case FocusGraph:
		if cmd, ok := m.graphKey(k); ok {
			return cmd
		}
	case FocusFiles, FocusDTree:
		if cmd, ok := m.listKey(k); ok {
			return cmd
		}
	case FocusDiff:
		if cmd, ok := m.diffKey2(k); ok {
			return cmd
		}
	}
	if cmd, ok := m.runAction(k); ok {
		return cmd
	}
	return nil
}

func (m *Model) click(msg tea.MouseClickMsg) tea.Cmd {
	mm := msg.Mouse()
	if mm.Button != tea.MouseLeft {
		return nil
	}
	m.clickAt = spot{mm.X, mm.Y}
	for i := len(m.hits) - 1; i >= 0; i-- {
		if h := m.hits[i]; in(h.r, mm.X, mm.Y) {
			return h.act(m)
		}
	}
	return nil
}

func in(r Rect, x, y int) bool { return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H }

func (m *Model) toast(k ToastKind, lines ...string) tea.Cmd {
	if k == ToastErr { // a dialog over whatever is open, which comes back when it is closed
		m.t, m.mod = nil, &errBox{lines: lines, prev: m.mod}
		return nil
	}
	m.tid++
	m.t = &toastBox{kind: k, lines: lines, id: m.tid}
	return m.after(4*time.Second, toastExpire{id: m.tid})
}

// hit records click targets as View draws. Mouse presses are looked up starting from the last recorded.
func (m *Model) hit(r Rect, act func(*Model) tea.Cmd) { m.hits = append(m.hits, hitArea{r, act}) }

// reload rereads the repo and returns it as a dataMsg.
func (m *Model) reload() tea.Cmd { return m.load(dataMsg{}) }

// load reloads. If light, it reads only the state and keeps the current history.
func (m *Model) load(msg dataMsg) tea.Cmd {
	dir, top, prev, ctx, tab := m.dir, m.d.Snap.Top, m.d.Colors, m.ctx, m.tabState
	m.loading = true
	m.loadSeq++
	msg.seq, msg.tab = m.loadSeq, tab
	return func() tea.Msg {
		msg.dir = dir
		if _, err := os.Stat(dir); err != nil && top != "" {
			dir, msg.dir, msg.vanished, msg.light = top, top, true, false
		}
		msg.sig, _ = git.ReadSig(ctx, dir)
		if msg.light {
			msg.d, msg.err = loadSnap(ctx, dir, prev)
		} else {
			msg.d, msg.logr, msg.err = loadData(ctx, dir, prev)
		}
		return msg
	}
}

// apply switches to the reloaded state. The selected branch is kept by name; on failure the previous state is kept as is.
func (m *Model) apply(msg dataMsg) tea.Cmd {
	if msg.branchRefresh {
		m.busyOp, m.fetching = "", false
		m.activity.finish(msg.err)
		if m.quitting {
			return m.quit(true)
		}
	}
	if msg.seq == m.loadSeq {
		m.loading = false
	}
	if msg.seq < m.applied { // a stale older read: does not overwrite the new state, only runs the follow-up
		if msg.logr != nil {
			msg.logr.Close()
		}
		if msg.then != nil {
			return msg.then(m)
		}
		return nil
	}
	m.applied = msg.seq
	if msg.err != nil {
		return m.toast(ToastErr, errLines(msg.err)...)
	}
	if msg.light {
		msg.d.Log, msg.d.LogDone = git.WithWIP(m.d.Log, msg.d.Snap), m.d.LogDone
	} else {
		if m.logr != nil {
			m.logr.Close()
		}
		m.logr = msg.logr
	}
	m.d, m.sig = msg.d, msg.sig
	m.gen++
	var gone tea.Cmd
	if msg.vanished {
		m.dir = msg.dir
		gone = m.toast(ToastTip, "The worktree is gone, so you're back in the main folder")
	}
	m.logChanged()
	if m.treeIndex(m.treeRows()) < 0 {
		m.sel = m.defaultSel()
	}
	if msg.then != nil {
		return tea.Batch(gone, msg.then(m), readMoreIf(m.logr))
	}
	return tea.Batch(gone, readMoreIf(m.logr))
}

func readMoreIf(lr *git.LogReader) tea.Cmd {
	if lr == nil {
		return nil
	}
	return readMore(lr)
}

func (m *Model) View() tea.View {
	m.hits = m.hits[:0]
	var screen []string
	if m.p.TooSmall {
		screen = blank(m.w, m.h)
		msg := "Make the window a bit bigger (min 40×12)"
		screen = overlay(screen, []string{fg(cKey).r(msg)}, max((m.w-ansi.StringWidth(msg))/2, 0), m.h/2)
	} else {
		screen = m.renderScreen()
	}
	v := tea.NewView(strings.Join(screen, "\n"))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion
	v.ReportFocus = true
	v.WindowTitle = m.d.Snap.Dir
	v.BackgroundColor = toColor(cBg)
	v.ForegroundColor = toColor(cFg)
	return v
}

func (m *Model) renderPanes() []string {
	p := m.p
	m.anchor = nil
	screen := blank(m.w, m.h)
	screen[0] = m.renderTabs(m.w)
	place := func(r Rect, lines []string) { screen = overlay(screen, lines, r.X, r.Y) }
	if p.WD.H > 0 {
		place(p.WD, m.renderWD(p.WD))
	}
	place(p.Tree, m.renderTree(p.Tree))
	place(p.Graph, m.renderGraph(p.Graph))
	place(p.Files, m.renderFiles(p.Files))
	if p.DiffB.W > 0 {
		place(p.DiffB, m.renderDiff(p.DiffB))
	}
	screen[m.h-1] = m.renderKeys(m.h-1, m.w)
	return screen
}

func (m *Model) renderScreen() []string {
	var screen []string
	if bg := m.pet.background; bg != nil {
		screen = append([]string(nil), bg.rows...)
		m.hits = append(m.hits, bg.hits...)
	} else {
		screen = m.renderPanes()
		if m.pet.pending {
			m.pet.background = &petBackground{
				rows: append([]string(nil), screen...),
				hits: append([]hitArea(nil), m.hits...),
			}
		}
	}
	screen = m.renderPet(screen)
	screen = m.renderRz(screen)
	if m.mod != nil {
		screen = dim(screen)
		if g := m.ghost; g != nil { // the 'place to be created' is not dimmed
			screen = overlay(screen, []string{g.s}, g.x, g.y)
		}
	}
	screen = m.renderModal(screen)
	return m.renderToast(screen)
}

// quit exits. During a repo-changing operation it waits until it finishes instead of killing git and leaving things half-done; pressing ctrl+c once more exits immediately.
func (m *Model) quit(force bool) tea.Cmd {
	if m.busyOp != "" && !(force && m.quitting) {
		m.quitting = true
		return m.toast(ToastTip, "Quitting when the current task finishes · ctrl+c to quit now")
	}
	m.cancel()
	m.saveTabs() // so worktrees switched within a tab are saved too
	if m.pet.art.writing {
		return nil
	}
	return m.exitTerminal()
}

func (m *Model) exitTerminal() tea.Cmd {
	if m.img {
		return tea.Sequence(tea.Raw(stemDrop()+m.pet.art.drop()), tea.Quit)
	}
	return tea.Quit
}
