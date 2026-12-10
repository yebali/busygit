package git

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestAuthErr(t *testing.T) {
	t.Parallel()
	for msg, want := range map[string]bool{
		"remote: Permission to yebali/busygit.git denied to someone.\nfatal: unable to access 'https://github.com/yebali/busygit.git/': The requested URL returned error: 403": true,
		"remote: Repository not found.\nfatal: repository 'https://github.com/o/private.git/' not found":                                                                       true,
		"remote: Invalid username or token.\nfatal: Authentication failed for 'https://github.com/o/r.git/'":                                                                   true,
		"fatal: could not read Username for 'https://github.com': terminal prompts disabled":                                                                                   true,
		"! [rejected]        main -> main (non-fast-forward)":                                                                                                                  false,
		"fatal: unable to access 'https://github.com/o/r.git/': Could not resolve host: github.com":                                                                            false,
	} {
		if got := authErr(&Error{Stderr: msg}) != nil; got != want {
			t.Errorf("%v for %q", got, msg)
		}
	}
}

// A command run as a gh account sees only that account's token, even over a helper configured for the host.
func TestAccountCredentialsReplaceHelpers(t *testing.T) {
	t.Parallel()
	r := mainDevelop(t)
	r.Git("config", "credential.https://example.com.helper", "!f() { echo password=wrong; }; f")
	cmd := Runner{Dir: r.Dir, as: &account{"me", "tok"}}.cmd(context.Background(), "credential", "fill")
	cmd.Stdin = strings.NewReader("protocol=https\nhost=example.com\n\n")
	out, err := cmd.Output()
	if err != nil || !strings.Contains(string(out), "username=me\n") || !strings.Contains(string(out), "password=tok\n") {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(strings.Join(cmd.Args, " "), "tok") {
		t.Fatal("token on the command line")
	}
}

func TestWithAccountOrder(t *testing.T) {
	ctx := context.Background()
	r := mainDevelop(t)
	r.Git("remote", "set-url", "origin", "https://u:secret@example.com/o/r.git")
	oa, ot := ghAccounts, ghToken
	t.Cleanup(func() { ghAccounts, ghToken = oa, ot })
	ghAccounts = func(context.Context, string) []string { return []string{"active", "b", "c"} }
	ghToken = func(_ context.Context, _, l string) (string, error) {
		if l == "gone" {
			return "", errors.New("no account")
		}
		return "tok-" + l, nil
	}
	denied := &Error{Stderr: "remote: Permission to o/r.git denied to x."}

	var tried []string
	try := func(ok string, other error) func(Runner) error {
		tried = nil
		return func(ra Runner) error {
			l := ""
			if ra.as != nil {
				l = ra.as.login
			}
			tried = append(tried, l)
			switch {
			case l == ok:
				return nil
			case other != nil:
				return other
			}
			return denied
		}
	}
	prefer := map[string]string{"https://example.com/o/r.git": "b"}

	used, origin, err := WithAccount(ctx, r.Dir, prefer, try("c", nil))
	if err != nil || used != "c" || origin != "https://example.com/o/r.git" || !slices.Equal(tried, []string{"b", "", "active", "c"}) {
		t.Fatalf("used %q origin %q err %v tried %q", used, origin, err, tried)
	}
	// Not about access: no other account is tried.
	if _, _, err = WithAccount(ctx, r.Dir, prefer, try("none", &Error{Stderr: "! [rejected]"})); err == nil || !slices.Equal(tried, []string{"b"}) {
		t.Fatalf("err %v tried %q", err, tried)
	}
	// Every account refused: git's message, then who was tried.
	if _, _, err = WithAccount(ctx, r.Dir, prefer, try("none", nil)); err == nil || !strings.HasSuffix(err.Error(), "denied to x.\nTried gh accounts: b, active, c") {
		t.Fatalf("err %v", err)
	}
	// A remembered account that is no longer logged in is skipped, and gh isn't asked for the others while the configured credentials work.
	asked := false
	ghAccounts = func(context.Context, string) []string { asked = true; return nil }
	if _, _, _ = WithAccount(ctx, r.Dir, map[string]string{"https://example.com/o/r.git": "gone"}, try("", nil)); !slices.Equal(tried, []string{""}) || asked {
		t.Fatalf("tried %q, asked gh %v", tried, asked)
	}
	// An ssh (or local) origin is run once as configured.
	r.Git("remote", "set-url", "origin", r.Origin)
	if used, origin, err = WithAccount(ctx, r.Dir, prefer, try("c", nil)); used != "" || origin != "" || err != denied || !slices.Equal(tried, []string{""}) {
		t.Fatalf("local: used %q origin %q err %v tried %q", used, origin, err, tried)
	}
}
