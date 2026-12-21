package git

import (
	"context"
	"strings"
)

// Deleted 는 실행한 삭제 계획에 지운 로컬 브랜치를 되살릴 끝 커밋과 branch.<이름>.* 설정을 더한 것이다.
type Deleted struct {
	DeletePlan
	Tip    string
	Config [][2]string // 설정 키와 값으로 gh-merge-base, 설명, upstream 등이다.
}

// readDeleted 는 branch -d가 브랜치와 설정을 지우기 전에 되살릴 정보를 읽는다.
func readDeleted(ctx context.Context, r Runner, p DeletePlan) (Deleted, error) {
	d := Deleted{DeletePlan: p}
	var err error
	if d.Tip, err = r.Out(ctx, "rev-parse", "--verify", "refs/heads/"+p.Branch); err != nil {
		return d, err
	}
	kv, err := configEntries(ctx, r, `^branch\.`)
	if err != nil {
		return d, err
	}
	d.Config = branchConfig(kv, p.Branch)
	return d, nil
}

// branchConfig 는 설정 항목에서 name 브랜치의 것만 고른다.
// 브랜치 이름에 점이 들어갈 수 있으므로 이름 뒤에 점 없는 변수 이름 하나만 남는 키를 고른다.
func branchConfig(kv [][2]string, name string) [][2]string {
	var out [][2]string
	for _, e := range kv {
		if rest, ok := strings.CutPrefix(e[0], "branch."+name+"."); ok && rest != "" && !strings.Contains(rest, ".") {
			out = append(out, e)
		}
	}
	return out
}

// Restore 는 지운 브랜치를 끝 커밋과 설정으로 되살리고, 그 뒤로 기준이 바뀌지 않은 자식 브랜치를 다시 그 아래로 옮긴다.
// 같은 이름의 브랜치가 있으면 아무것도 바꾸지 않고 실패하며, 그 밖에는 첫 실패에서 중단한다.
func Restore(ctx context.Context, s *Snapshot, d Deleted) error {
	r := Runner{Dir: s.Top}
	if _, err := r.Out(ctx, "branch", d.Branch, d.Tip); err != nil {
		return err
	}
	for _, e := range d.Config {
		if _, err := r.Out(ctx, "config", "--add", e[0], e[1]); err != nil {
			return err
		}
	}
	for _, c := range d.Children {
		if b := s.Get(c); b == nil || b.Base != d.NewBase {
			continue
		}
		if err := SetBase(ctx, r, c, d.Branch); err != nil {
			return err
		}
	}
	return nil
}
