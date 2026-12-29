package ui

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/yebali/busygit/internal/graph"
)

// 줄기 칸에 Kitty 자리 문자(U+10EEEE)를 쓰고 이미지는 따로 보낸다. 일반 문자처럼 그릴 수 있고 같은 ID로 다시 보내면 제자리에서 교체된다.
const (
	stemID    = 77 // 이미지 ID를 자리 문자의 전경색으로 지정한다.
	stemProbe = 31 // 터미널 이미지 지원 여부를 묻는 ID
	// 1×1 이미지 수신과 칸의 픽셀 크기를 질의한다.
	stemAsk = "\x1b_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\" + askCell
	askCell = "\x1b[16t"
	// stemCache 는 터미널에 보관할 줄기 이미지 수다. 최근 스크롤 위치로 돌아갈 때 다시 보내지 않는다.
	stemCache = 16
)

// stemImg 는 터미널이 id로 보관하는 줄기 이미지다.
type stemImg struct {
	key stemKey
	id  int
}

// stemDrop 은 터미널에 남을 수 있는 모든 줄기 이미지를 지운다.
func stemDrop() string {
	var b strings.Builder
	for id := stemID; id < stemID+stemCache; id++ {
		fmt.Fprintf(&b, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", id)
	}
	return b.String()
}

// stemOn 은 마지막으로 표시한 현재 줄기 이미지를 반환한다.
func (m *Model) stemOn() stemImg {
	if n := len(m.stems); n > 0 {
		return m.stems[n-1]
	}
	return stemImg{id: stemID}
}

// stemEnv 는 환경 변수로 자리 문자와 이미지 지원을 추정한다. 확실하면 질의를 생략하며 BUSYGIT_STEMS로 강제할 수 있다.
func stemEnv() (try, sure bool) {
	switch os.Getenv("BUSYGIT_STEMS") {
	case "image":
		return true, true
	case "box":
		return false, false
	}
	if os.Getenv("TMUX") != "" {
		return false, false
	}
	tp, term := os.Getenv("TERM_PROGRAM"), os.Getenv("TERM")
	return tp == "iTerm.app" || tp == "ghostty" || term == "xterm-kitty" || term == "xterm-ghostty" || os.Getenv("KITTY_WINDOW_ID") != "", false
}

// petLagEnv 는 그림이 칸보다 왼쪽에 표시되는 거리를 반환한다. iTerm2 3.7.9까지는 기본 5포인트인 창 옆 여백이 빠진다.
func petLagEnv(program, version string) float64 {
	var v [3]int
	if n, err := fmt.Sscanf(version, "%d.%d.%d", &v[0], &v[1], &v[2]); err != nil && n == 0 {
		return 0
	}
	if program != "iTerm.app" || v[0] == 0 || slices.Compare(v[:], []int{3, 7, 9}) > 0 {
		return 0
	}
	return 5 // 기본 여백을 가정한다. 설정이 다르면 com.googlecode.iterm2의 TerminalMargin을 확인한다.
}

// stemKey 는 전송한 이미지를 식별한다. 한 항목이라도 바뀌면 다시 그려 전송한다.
type stemKey struct {
	lay                     *graph.Layout
	top, rows, cols, cw, ch int
	dim                     bool // 대화상자 뒤에서 흐리게 칠한 이미지
}

// stemsOn 은 줄기를 이미지로 표시할지 반환한다.
func (m *Model) stemsOn() bool { return m.img && !m.p.TooSmall }

// stemW 는 화면에 보이는 행 중 가장 넓은 행에 맞춘 줄기 너비다.
func (m *Model) stemW() int {
	w := 1
	for i := m.gTop; i < min(m.gTop+m.graphH(), len(m.lay.RowW)); i++ {
		w = max(w, m.lay.RowW[i])
	}
	return min(w, max(m.p.Graph.W-4, 0)) // 양쪽 테두리, 커서 표시, 텍스트 앞 여백 한 칸
}

// stemRect 는 커밋이 있는 행에서 테두리와 커서 표시 다음의 줄기 영역이다.
func (m *Model) stemRect() Rect {
	g := m.p.Graph
	return Rect{g.X + 2, g.Y + 1, m.stemW(), min(m.graphH(), len(m.d.Log)-m.gTop)}
}

// stemCells 는 이미지의 row행을 가리키는 cols칸 너비의 자리 문자열이다.
func stemCells(id, row, cols int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\x1b[38;5;%dm", id)
	for c := 0; c < cols; c++ {
		b.WriteString(string([]rune{kitty.Placeholder, kitty.Diacritic(row), kitty.Diacritic(c)}))
	}
	b.WriteString(reset)
	return b.String()
}

// stemDone 은 백그라운드에서 그려 인코딩한 줄기 이미지다. 실패하면 raw가 비어 있다.
type stemDone struct {
	img stemImg
	raw string
}

// syncStems 는 스크롤, 크기, 이력 변경 시 터미널에 있는 이미지를 재사용하거나 새로 그린다.
// 그리기와 PNG 인코딩은 수십 ms 걸리므로 백그라운드에서 한 장씩 하고, 그동안 이전 이미지를 행을 맞춰 표시한다.
func (m *Model) syncStems() tea.Cmd {
	if !m.stemsOn() || m.stemDrawing {
		return nil
	}
	m.prepGraph()
	k := stemKey{m.lay, m.gTop, m.graphH(), m.stemW(), m.cellW, m.cellH, m.mod != nil}
	if k == m.stemOn().key || k.rows <= 0 || k.cols <= 0 {
		return nil
	}
	if i := slices.IndexFunc(m.stems, func(s stemImg) bool { return s.key == k }); i >= 0 {
		s := m.stems[i]
		m.stems = append(slices.Delete(m.stems, i, i+1), s) // 마지막 항목이 현재 표시 중인 이미지다.
		return nil
	}
	id := m.freeStemID()
	m.stemDrawing = true
	sc := 2 // 칸 크기를 포인트로 알리는 iTerm2 등에서도 선이 선명하도록 크게 그린 뒤 터미널이 축소한다.
	if k.cw >= 14 {
		sc = 1 // 이미 픽셀 단위로 받은 값
	}
	return func() tea.Msg {
		im := k.lay.Draw(k.top, k.rows, k.cols, float64(sc*k.cw), float64(sc*k.ch))
		if k.dim { // 대화상자 뒤 글자처럼 한 색으로 칠하고 투명도는 남겨 곡선의 경계를 유지한다.
			r, g, b := rgb(cDim)
			for i := 0; i < len(im.Pix); i += 4 {
				im.Pix[i], im.Pix[i+1], im.Pix[i+2] = r, g, b
			}
		}
		var b bytes.Buffer
		if err := kitty.EncodeGraphics(&b, im, &kitty.Options{Action: kitty.TransmitAndPut, Transmission: kitty.Direct, Format: kitty.PNG, ID: id, VirtualPlacement: true, Columns: k.cols, Rows: k.rows, Quiet: 2, Chunk: true}); err != nil {
			return stemDone{}
		}
		return stemDone{stemImg{k, id}, b.String()}
	}
}

// freeStemID 는 새 이미지에 쓸 ID다. 모두 쓰고 있으면 표시한 지 가장 오래된 이미지를 뺀다.
func (m *Model) freeStemID() int {
	if len(m.stems) == stemCache {
		id := m.stems[0].id
		m.stems = slices.Delete(m.stems, 0, 1)
		return id
	}
	id := stemID
	for slices.ContainsFunc(m.stems, func(s stemImg) bool { return s.id == id }) {
		id++
	}
	return id
}

// applyStem 은 그린 이미지를 보내고 표시한다. 그리는 사이 이력이 바뀌었으면 보내지 않고, 새 이력의 첫 이미지가 이전 이력의 이미지를 대신한다.
func (m *Model) applyStem(msg stemDone) tea.Cmd {
	m.stemDrawing = false
	if msg.raw == "" || msg.img.key.lay != m.lay {
		return nil
	}
	if len(m.stems) > 0 && m.stems[0].key.lay != msg.img.key.lay {
		m.stems = nil
	}
	m.stems = append(m.stems, msg.img)
	return tea.Raw(msg.raw)
}
