package ui

import (
	"bytes"
	"runtime"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
)

// TerminalOutput 은 Windows에서 펫이 있는 행을 지우지 않고 덮어쓴다.
// Bubble Tea가 콘솔 모드와 크기를 설정할 수 있도록 파일 인터페이스를 유지한다.
func TerminalOutput(out term.File) term.File {
	if runtime.GOOS == "windows" {
		return petOutput{out}
	}
	return out
}

type petOutput struct{ term.File }

func (o petOutput) Write(frame []byte) (int, error) {
	if bytes.Contains(frame, []byte(ansi.EraseLineRight)) && bytes.ContainsAny(frame, "▀▄") {
		if cols, _, err := term.GetSize(o.Fd()); err == nil {
			frame = overprintPetRows(frame, cols)
		}
	}
	return o.File.Write(frame)
}

// overprintPetRows 는 한글 등 넓은 문자가 있는 행을 Ultraviolet이 첫 열부터
// 다시 그릴 때 펫까지 잠시 사라지는 현상을 막는다. 행 전체를 덮는 경우에만
// 지우기(EL)를 같은 길이의 첫 열 이동(CHA)으로 바꿔 Write의 바이트 수를 보존한다.
func overprintPetRows(frame []byte, cols int) []byte {
	var out []byte
	for i := 0; i < len(frame); {
		seq, _, n, _ := ansi.DecodeSequence(frame[i:], 0, nil)
		if n == 0 {
			break
		}
		if string(seq) == ansi.EraseLineRight && fullPetRow(frame[i+n:], cols) {
			if out == nil {
				out = bytes.Clone(frame)
			}
			copy(out[i:], "\x1b[G")
		}
		i += n
	}
	if out == nil {
		return frame
	}
	return out
}

// fullPetRow 는 색상과 글자만으로 한 줄을 빠짐없이 덮는지 확인한다.
func fullPetRow(line []byte, cols int) bool {
	pet := false
	for len(line) > 0 {
		seq, w, n, _ := ansi.DecodeSequence(line, 0, nil)
		if n == 0 || w == 0 && (!ansi.HasCsiPrefix(seq) || seq[n-1] != 'm') {
			break
		}
		if string(seq) == "▀" || string(seq) == "▄" {
			pet = true
		}
		cols -= w
		line = line[n:]
	}
	return pet && cols == 0
}
