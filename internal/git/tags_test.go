package git

import "testing"

func TestLoadTags(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	old := r.Git("rev-parse", "main")
	r.Git("tag", "v1.0", "main") // 경량 태그는 커밋 날짜를 사용한다.
	tip := r.Commit("after v1.0")
	r.GitAt(r.Dir, "tag", "-a", "-m", "release 1.1", "v1.1") // 주석 태그는 자체 날짜와 대상 커밋을 사용한다.
	s := mustLoad(t, r.Dir)
	if len(s.Tags) != 2 {
		t.Fatalf("tags %+v", s.Tags)
	}
	if n, o := s.Tags[0], s.Tags[1]; n.Name != "v1.1" || n.Hash != tip || o.Name != "v1.0" || o.Hash != old || !n.Date.After(o.Date) {
		t.Fatalf("newest first, peeled: %+v %+v", *n, *o)
	}
}
