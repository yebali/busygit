package ui

import (
	"slices"
	"testing"
)

func actionKeys(as []Action) []string {
	var out []string
	for _, a := range as {
		out = append(out, a.Key)
	}
	return out
}

func TestActionsOrder(t *testing.T) {
	t.Parallel()
	d := fakeData()
	m := fakeWith(d, 160, 50)
	got := actionKeys(m.Actions(d.Snap.Get("feature/cart")))
	if want := []string{"space", "p", "r", "m", "b", "w", "d", "P", "B", "y"}; !slices.Equal(got, want) { // p는 먼저 가져온 뒤 판단하므로 원격이 있으면 표시한다.
		t.Fatalf("cart %v", got)
	}
	got = actionKeys(m.Actions(d.Snap.Get("bugfix/stock-count")))
	if want := []string{"space", "p", "r", "m", "b", "w", "d", "P", "B"}; !slices.Equal(got, want) {
		t.Fatalf("stock %v", got)
	}
}

func TestWhyRebaseAndDelete(t *testing.T) {
	t.Parallel()
	d := fakeData()
	d.Snap.Here = "feature/cart"
	m := fakeWith(d, 160, 50)
	cart := d.Snap.Get("feature/cart")
	if got := m.Why("r", cart); got != "3 uncommitted files · commit first" {
		t.Fatalf("r dirty: %q", got)
	}
	cart.WT.Dirty = 0
	// 자기 커밋이 없는 브랜치 위로 옮기는 것도 막지 않고 확인 창에 맡긴다.
	if got := m.Why("r", d.Snap.Get("feature/signup")); got != "" {
		t.Fatalf("r onto a branch without own commits: %q", got)
	}
	if got := m.Why("r", d.Snap.Get("feature/old-report")); got != "" {
		t.Fatalf("r ok: %q", got)
	}
	if got := m.Why("d", d.Snap.Get("develop")); got != "Root branch" {
		t.Fatalf("d root: %q", got)
	}
	if got := m.Why("P", d.Snap.Get("bugfix/stock-count")); got != "origin is ahead. Pull with p" {
		t.Fatalf("P: %q", got)
	}
	if got := m.Why("m", d.Snap.Get("feature/signup")); got != "Already in ✓" {
		t.Fatalf("m signup into cart: %q", got)
	}
	if got := m.Why("m", d.Snap.Get("feature/old-report")); got != "" {
		t.Fatalf("m old-report into cart: %q", got)
	}
}
