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

// Data 는 저장소를 한 번 읽어 얻은 상태를 담는다.
type Data struct {
	Snap    *git.Snapshot
	Rels    map[string]git.Rel
	Ori     map[string]git.OriRel
	Log     []git.Commit // WithWIP 적용 결과
	LogDone bool
	Colors  map[string]string // 브랜치별 색상
}

// Focus 는 키 입력을 받을 화면 영역을 나타낸다.
type Focus int

// FocusTree 는 브랜치 목록에 초점이 있는 상태다.
const (
	FocusTree Focus = iota
	FocusGraph
	FocusFiles
	FocusDiff
	FocusWD    // 폴더 창
	FocusDTree // 변경 내용 창 왼쪽의 파일 트리
)

// ToastKind 는 알림의 종류를 나타낸다.
type ToastKind int

// ToastOK 는 작업 성공을 알리는 데 쓴다.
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
	branchRefresh bool // 화면 갱신 후 진행 중인 브랜치 작업을 완료한다.
	d             *Data
	logr          *git.LogReader
	err           error
	then          func(*Model) tea.Cmd // 갱신 후 실행할 작업
	dir           string               // 읽은 폴더
	vanished      bool                 // 현재 작업 트리가 사라져 기본 폴더를 읽음
	light         bool                 // 이력은 유지하고 상태만 갱신
	sig           git.Sig              // 읽기 직전의 상태 서명
	seq           int                  // 오래된 응답을 버리기 위한 읽기 순번
	tab           *tabState            // 읽기를 시작한 탭
}

type hitArea struct {
	r   Rect
	act func(*Model) tea.Cmd
}

// tabState 는 탭마다 저장소와 선택, 커서, 스크롤, 변경 내용을 보관한다. Model에 내장해 탭 전환 시 통째로 교체한다.
type tabState struct {
	diffView
	activity         branchActivity
	dir              string
	d                *Data
	logr             *git.LogReader
	focus            Focus
	sel              string                // 선택한 브랜치명 또는 tagPrefix를 붙인 태그명
	tagView          bool                  // 브랜치 창에 태그 표시
	otherSel         string                // 대괄호로 보기를 전환한 뒤 복원할 선택
	srcBranch        bool                  // 선택한 브랜치의 미커밋 변경을 표시하며 그 외에는 커서의 커밋을 표시한다.
	diffFrom3        bool                  // 파일 창에서 진입해 목록을 공유하는 상태
	tTop             int                   // 트리 맨 위 행
	tFollow          bool                  // 다음에 그릴 때 선택 행을 따라간다.
	originFold       bool                  // 원격 전용 그룹을 제목 행으로 접은 상태
	idx              map[string]int        // 해시별 Log 인덱스
	tagIdx           map[string][]*git.Tag // 해시별 태그 목록
	reach            map[string]map[string]bool
	lay              *graph.Layout
	marks            map[string]byte // 해시별 푸시 및 가져오기 표시
	gTop             int             // 그래프 맨 위 행
	gCursor          string          // 커서의 커밋 해시
	centerTip        bool            // 다음에 그릴 때 선택한 끝 커밋을 중앙에 놓는다.
	gen              int             // 상태 갱신 횟수로 작업 트리 변경을 다시 읽는 기준이다.
	wt               fileList        // 현재 폴더의 미커밋 파일 목록
	pick             fileList        // 파일 창에 없는 변경을 위한 별도 목록
	diffWant         string
	diffWantGen      int
	fEdits           int           // Git 처리 전에 화면에 반영한 스테이징과 해제 횟수
	loading          bool          // 갱신 중
	loadSeq, applied int           // 마지막으로 시작한 읽기와 적용한 읽기의 순번
	sig              git.Sig       // 마지막으로 읽은 상태의 서명
	bgFetch          bool          // 백그라운드에서 가져오는 중
	bgFetchAt        time.Time     // 실패한 시도도 간격을 두기 위한 마지막 시작 시각
	fetchFailed      bool          // 마지막 자동 가져오기 실패 여부
	deleted          []git.Deleted // 이 탭에서 지운 로컬 브랜치로 최근 것이 앞이다.
}

// Model 은 탭별 저장소 상태와 화면 상태를 관리한다.
type Model struct {
	*tabState               // 현재 탭
	tabs                    []*tabState
	opening                 string            // 새 탭에서 여는 폴더명
	pending                 []string          // 다시 여는 이전 세션의 폴더
	order                   []string          // 복원할 탭을 끼워 넣을 이전 폴더 순서
	recent                  []string          // 새 탭에서 고를 최근 폴더
	accounts                map[string]string // 기본 인증 외에 마지막으로 성공한 원격 URL별 gh 계정
	statePath               string
	w, h                    int
	p                       Panes
	pet                     petState
	sizes                   state.Sizes
	t                       *toastBox
	tid                     int
	hits                    []hitArea
	clickAt                 spot      // 클릭 처리 중 포인터 위치
	selChanged              bool      // 선택 변경 시 그래프를 해당 끝 커밋으로 이동한다.
	img, imgAsk             bool      // 이미지 줄기 사용 여부와 터미널 지원 확인 여부
	petLag                  float64   // 터미널이 펫을 왼쪽으로 치우쳐 그리는 거리로 16t 기준의 칸 단위를 쓴다.
	cellW, cellH            int       // 터미널 한 칸의 픽셀 크기
	stems                   []stemImg // 표시한 지 오래된 순서로 보관하는 줄기 이미지
	stemDrawing             bool      // 백그라운드에서 줄기 이미지를 그리는 중
	anchor                  *spot     // 현재 화면의 알림 위치로 초점 창의 선택한 이름 바로 뒤다.
	flashAt                 time.Time // 선택한 끝 커밋의 강조를 시작한 시각
	ghost                   *ghostRow
	readFiles               func(ctx context.Context, src chgSource) ([]git.FileChange, error)
	readDiff                func(ctx context.Context, src chgSource, f git.FileChange) (git.FileDiff, error)
	copyText                func(string) error
	rzHover, rzDrag, rzShow rzOn   // 경계에 포인터 올리기, 드래그, 제한 사유 표시
	rzWhy                   string // 경계에 표시할 제한 사유
	rzSeq                   int
	rzStart                 [3]int    // 드래그 시작 좌표와 값
	tabDrag                 *tabState // 탭 표시줄에서 끌고 있는 탭
	tabSpans                []Rect    // 탭별 표시 위치로 숨기면 0이며 이동 후 다시 그리기 전까지 nil이다.
	saveWarned              bool
	mod                     modal        // 열린 대화상자
	search                  *searchState // 열린 검색창
	vim                     vimState     // 입력 중인 Vim 키 조합
	lastSearch              string       // Enter로 확정한 마지막 검색어로 Vim의 n과 N에 사용
	hinted                  map[string]bool
	fetching                bool
	busyOp                  string     // 실행 중인 작업명
	stageQ                  []stageJob // Git 처리 순서대로 대기 중인 스테이징과 해제
	spin                    int
	command                 func(func(context.Context) tea.Msg) tea.Cmd
	checkName               func(git.Runner, *git.Snapshot, string) string
	stopped                 func() bool
	cancel                  context.CancelFunc
	startDir                string // 종료할 때 폴더 이동 여부를 판단할 시작 폴더
	hereFlash               bool
	focused                 bool // 자동 가져오기에 사용할 터미널 초점 상태
	checking, recheck       bool // 로컬 상태 검사 진행 여부와 대기 중인 알림
	watch                   func(*git.Snapshot)
	quitting                bool                                 // 작업 완료 후 종료
	after                   func(time.Duration, tea.Msg) tea.Cmd // 테스트에서 타이머를 끄는 데 사용
	now                     func() time.Time
}

func defaultAfter(d time.Duration, msg tea.Msg) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return msg })
}

// loadSnap 은 이력을 제외한 상태를 읽고 분류한다.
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

// loadData 는 상태와 첫 이력 묶음을 읽는다. 남은 이력은 반환한 LogReader로 읽는다.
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

// New 는 초기 상태를 즉시 읽고 저장소가 아니면 git.ErrNotRepo를 반환한다.
func New(dir, statePath string) (*Model, error) {
	sig, _ := git.ReadSig(context.Background(), dir) // 읽기 직전에 기록해 이후 변경을 다음 검사에서 감지한다.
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
	m.copyText = copyToClipboard
	m.pet.art.packs = builtInPets
	m.pet.offset = .42
	if d.Snap != nil {
		m.dir, m.startDir = d.Snap.Dir, d.Snap.Dir
	}
	// 종료 시 진행 중인 Git 명령과 이름 검사를 함께 취소한다.
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.stopped = func() bool { return ctx.Err() != nil }
	m.command = func(run func(context.Context) tea.Msg) tea.Cmd {
		return func() tea.Msg { return run(ctx) }
	}
	m.checkName = func(r git.Runner, snap *git.Snapshot, name string) string {
		return git.CheckName(ctx, r, snap, name)
	}
	m.initTab()
	m.relayout()
	m.centerTip = true
	return m
}

// initTab 은 새 탭의 현재 브랜치를 선택하고 끝 커밋에 커서를 놓는다.
func (m *Model) initTab() {
	m.srcBranch, m.centerTip = true, true
	m.sel = m.defaultSel()
	if b := m.selected(); b != nil {
		m.gCursor = b.Tip
	}
}

// relayout 은 브랜치 수와 표시할 파일 유무에 따라 Update가 끝날 때 창 배치를 다시 계산한다.
func (m *Model) relayout() {
	switch m.focus {
	case FocusTree, FocusWD:
		m.srcBranch, m.diffFrom3 = true, false
	case FocusGraph:
		m.diffFrom3 = false
	case FocusFiles:
		m.diffFrom3 = true
	}
	m.focusAvailablePane()
	if m.focus == FocusFiles || m.focus == FocusDTree {
		m.search = nil
	}
	if m.focus != FocusFiles {
		m.wt.cancelSearch()
	}
	if m.focus != FocusDTree {
		m.pick.cancelSearch()
	}
	m.resizePanes()
}

func (m *Model) resizePanes() {
	has, _ := m.hasFiles()
	gh := m.graphH()
	prev := m.p
	m.p = Compute(m.w, m.h, m.sizes, Hint{TreeRows: len(m.branchRows()), TreeFit: m.treeFit(), HasFiles: has})
	m.wt.resize(prev.Files.H, m.p.Files.H)
	m.pick.resize(prev.DiffB.H, m.p.DiffB.H)
	if m.focus == FocusWD && m.p.WD.H == 0 { // 창이 낮아져 폴더 창이 사라졌다.
		m.focus = FocusTree
	}
	if m.graphH() != gh { // 그래프 높이가 바뀌어도 보던 행을 유지한다.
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

// commit 은 읽은 이력에서 해시로 커밋을 찾는다.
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

// logChanged 는 이력이나 상태가 바뀌면 계산한 값을 비운다.
func (m *Model) logChanged() { m.idx, m.tagIdx, m.reach, m.lay, m.marks = nil, nil, nil, nil, nil }

// Init 은 변경 감시와 남은 이력 읽기, 탭 복원에 필요한 초기 명령을 반환한다.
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

// CdTarget 은 종료 시 시작 폴더와 달라졌을 때만 셸이 따라갈 현재 폴더 경로를 반환한다.
func (m *Model) CdTarget() string {
	if !sameDir(m.dir, m.startDir) {
		return m.dir
	}
	return ""
}

// Update 는 메시지를 처리하고 갱신한 모델과 후속 명령을 반환한다.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if raw, ok := msg.(tea.RawMsg); ok {
		if _, pet := raw.Msg.(petGraphicsPacket); pet {
			// 전송을 기다리는 동안 들어온 숨김이나 크기 변경을 포함해 최신 자세를 반영한다.
			m.pet.art.writing = false
			if m.stopped() {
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
	before := m.d.Snap
	cmd := m.update(msg)
	if m.watch != nil && before.Dir != m.d.Snap.Dir {
		m.watch(m.d.Snap)
	}
	if m.selChanged {
		m.selChanged = false
		m.centerTip = m.focus == FocusTree
		m.flashAt = m.now()
		cmd = tea.Batch(cmd, m.after(fadeFrame, fadeTick{m.flashAt}))
	}
	m.relayout()
	return m, tea.Batch(cmd, m.checkLocal(), m.syncChanges(), m.syncStems(), m.syncPet())
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		if m.img { // 글꼴 크기가 바뀌어도 창 크기가 달라진다.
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
	case stemDone:
		return m.applyStem(msg)
	case tea.KeyPressMsg, tea.MouseClickMsg, tea.MouseMotionMsg, tea.MouseReleaseMsg, rzHide, tea.MouseWheelMsg, tea.PasteMsg:
		return m.handleInput(msg)
	case dataMsg, logMsg, changesMsg, diffMsg, tabMsg:
		return m.handleRead(msg)
	case toastExpire, fadeTick, hereFlashOff, opDone, petImported, bgFetchDone, stageDone:
		return m.handleStatus(msg)
	case tea.FocusMsg, tea.BlurMsg, pollTick, repoChanged, pollMsg, spinTick:
		return m.handleFocusAndPoll(msg)
	}
	return nil
}

func (m *Model) handleInput(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return m.keyPress(msg)
	case tea.MouseWheelMsg:
		return m.scrollWheel(msg)
	case tea.PasteMsg:
		return m.pasteInput(msg)
	default:
		return m.mouseInput(msg)
	}
}

func (m *Model) handleRead(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case dataMsg:
		if !m.alive(msg.tab) { // 닫힌 탭의 읽기 결과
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
	}
	return nil
}

func (m *Model) handleStatus(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case toastExpire:
		if m.t != nil && m.t.id == msg.id {
			m.t = nil
		}
	case fadeTick:
		if msg.at.Equal(m.flashAt) && m.now().Sub(msg.at) < tipFade { // 새 선택은 자체 타이머로 갱신한다.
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
	}
	return nil
}

func (m *Model) handleFocusAndPoll(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.FocusMsg:
		m.focused = true
		imeIn()
		return m.reload()
	case tea.BlurMsg:
		m.focused = false
		imeOut()
	case pollTick:
		return m.poll()
	case repoChanged:
		m.recheck = true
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

// press 는 키 입력 하나를 처리한다. 키 안내와 팔레트도 이 경로를 쓴다.
func (m *Model) press(k string) tea.Cmd {
	// Ctrl+C는 창이 복사 키로 쓰지 않으면 paneKey에서 종료한다. 대화상자, 입력, 종료 대기 중에는 창에 넘기지 않고 바로 종료한다.
	if k == "ctrl+c" && (m.mod != nil || m.typing() || m.quitting) {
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
	return m.shortcut(k)
}

func (m *Model) shortcut(k string) tea.Cmd {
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
		return m.escape()
	case "=":
		return m.resetSizes()
	case "t":
		return m.openPicker()
	case "[", "]": // 보기가 두 개라서 두 키 모두 같은 방식으로 전환한다.
		m.focus = FocusTree
		m.switchView()
		return nil
	case "{", "}":
		return m.stepTab(k)
	case "x":
		return m.closeTab()
	case "1", "2", "3", "4", "5":
		return m.goPane(k)
	case "tab": // 오른쪽 키와 같으며 마지막 창에서는 브랜치로 돌아간다.
		if k = "right"; m.focus == FocusDiff {
			m.focus = FocusTree
			return nil
		}
	}
	return m.paneKey(k)
}

func (m *Model) paneKey(k string) tea.Cmd {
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
	if k == "ctrl+c" {
		return m.quit(true)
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
	if k == ToastErr { // 기존 창 위에 열고 닫을 때 복원한다.
		m.t, m.mod = nil, &errBox{lines: lines, prev: m.mod}
		return nil
	}
	m.tid++
	m.t = &toastBox{kind: k, lines: lines, id: m.tid}
	return m.after(4*time.Second, toastExpire{id: m.tid})
}

// hit 은 화면을 그릴 때 클릭 영역을 기록한다. 나중에 등록한 영역부터 찾는다.
func (m *Model) hit(r Rect, act func(*Model) tea.Cmd) { m.hits = append(m.hits, hitArea{r, act}) }

// reload 는 저장소를 다시 읽어 dataMsg로 전달한다.
func (m *Model) reload() tea.Cmd { return m.load(dataMsg{}) }

// load 는 상태를 다시 읽는다. light이면 이력을 유지한다.
func (m *Model) load(msg dataMsg) tea.Cmd {
	dir, top, prev, tab := m.dir, m.d.Snap.Top, m.d.Colors, m.tabState
	m.loading = true
	m.loadSeq++
	msg.seq, msg.tab = m.loadSeq, tab
	return m.command(func(ctx context.Context) tea.Msg {
		msg.dir = dir
		if _, err := os.Stat(dir); err != nil && top != "" {
			dir, msg.dir, msg.vanished, msg.light = top, top, true, false
		}
		if msg.vanished || msg.sig == (git.Sig{}) {
			msg.sig, _ = git.ReadSig(ctx, dir)
		}
		if msg.light {
			msg.d, msg.err = loadSnap(ctx, dir, prev)
		} else {
			msg.d, msg.logr, msg.err = loadData(ctx, dir, prev)
		}
		return msg
	})
}

// apply 는 선택한 브랜치를 이름으로 유지하며 갱신 상태를 적용한다. 실패하면 기존 상태를 유지한다.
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
	if msg.seq < m.applied { // 오래된 응답은 최신 상태를 덮지 않고 후속 작업만 실행한다.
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

// View 는 현재 화면과 터미널 표시 설정을 반환한다.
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
	screen := make([]string, m.h)
	screen[0] = m.renderTabs(m.w)
	// 기본 창은 겹치지 않고 각 줄의 너비가 정해져 있어 왼쪽부터 이어 붙일 수 있다.
	place := func(r Rect, lines []string) {
		for i, line := range lines {
			y := r.Y + i
			if r.X == 0 {
				screen[y] = line
			} else {
				screen[y] += reset + line
			}
		}
	}
	if p.WD.H > 0 {
		place(p.WD, m.renderWD(p.WD))
	}
	place(p.Tree, m.renderTree(p.Tree))
	place(p.Files, m.renderFiles(p.Files))
	place(p.Graph, m.renderGraph(p.Graph))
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
		if g := m.ghost; g != nil { // 생성 예정 위치는 어둡게 하지 않는다.
			screen = overlay(screen, []string{g.s}, g.x, g.y)
		}
	}
	screen = m.renderModal(screen)
	return m.renderToast(screen)
}

// quit 은 저장소 변경 중이면 작업이 끝날 때까지 기다린다. Ctrl+C를 다시 누르면 즉시 종료한다.
func (m *Model) quit(force bool) tea.Cmd {
	if m.busyOp != "" && (!force || !m.quitting) {
		m.quitting = true
		return m.toast(ToastTip, "Quitting when the current task finishes · ctrl+c to quit now")
	}
	m.cancel()
	m.saveTabs() // 탭 안에서 옮긴 작업 트리도 저장한다.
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

func (m *Model) keyPress(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	if m.vimOn() {
		return m.vimKey(msg, k)
	}
	if m.mod == nil && !m.typing() { // 텍스트 입력창 밖에서는 한글 입력도 대응하는 영문 키로 읽는다.
		k = latinKey(msg, k)
	}
	return m.press(k)
}

func (m *Model) mouseInput(msg tea.Msg) tea.Cmd {
	if _, ok := msg.(tea.MouseClickMsg); ok {
		m.vim.pend, m.vim.count = "", 0 // 클릭하면 입력 중인 Vim 키 조합을 취소한다.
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

	return nil
}

func (m *Model) scrollWheel(msg tea.MouseWheelMsg) tea.Cmd {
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

	return nil
}

func (m *Model) pasteInput(msg tea.PasteMsg) tea.Cmd {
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

	return nil
}

func (m *Model) escape() tea.Cmd {
	if m.pet.held != nil {
		m.pet.held = nil
		return nil
	}
	m.t = nil
	if m.focus == FocusWD {
		m.focus = FocusTree
	}
	return nil
}

func (m *Model) focusAvailablePane() {
	for range 2 { // 커밋이나 버리기로 파일이 사라지면 이전 창으로 돌아간다. 그 창에서도 파일이 사라졌을 수 있다.
		if m.focus != FocusFiles && m.focus != FocusDTree && m.focus != FocusDiff {
			break
		}
		v := m.listOf(m.focus)
		if has, known := v.has(); !known || has {
			break
		}
		m.focus = v.back
	}
	if m.focus == FocusDTree && m.diffOnly() { // 파일 창이 트리를 대신한다.
		m.focus = FocusFiles
	}
}
