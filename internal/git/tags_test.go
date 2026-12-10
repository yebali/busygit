package git

import "testing"

func TestLoadTags(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	old := r.Git("rev-parse", "main")
	r.Git("tag", "v1.0", "main") // lightweight: dated by its commit
	tip := r.Commit("after v1.0")
	r.GitAt(r.Dir, "tag", "-a", "-m", "release 1.1", "v1.1") // annotated: its own date, peeled to the commit
	s := mustLoad(t, r.Dir)
	if len(s.Tags) != 2 {
		t.Fatalf("tags %+v", s.Tags)
	}
	if n, o := s.Tags[0], s.Tags[1]; n.Name != "v1.1" || n.Hash != tip || o.Name != "v1.0" || o.Hash != old || !n.Date.After(o.Date) {
		t.Fatalf("newest first, peeled: %+v %+v", *n, *o)
	}
}
