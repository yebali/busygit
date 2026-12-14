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

// TestAccountCredentialsReplaceHelpers 에서는 호스트에 인증 도우미가 설정돼 있어도 지정한 계정의 토큰만 전달한다.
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

//nolint:paralleltest // ghAccounts와 ghToken을 테스트 동안 교체한다.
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
	checkAccountFallback(t, used, origin, err, tried)
	// 접근 거부 이외의 오류에서는 재시도하지 않는다.
	if _, _, err = WithAccount(ctx, r.Dir, prefer, try("none", &Error{Stderr: "! [rejected]"})); err == nil || !slices.Equal(tried, []string{"b"}) {
		t.Fatalf("err %v tried %q", err, tried)
	}
	// 모두 거부되면 Git 메시지 뒤에 시도한 계정을 표시한다.
	if _, _, err = WithAccount(ctx, r.Dir, prefer, try("none", nil)); err == nil || !strings.HasSuffix(err.Error(), "denied to x.\nTried gh accounts: b, active, c") {
		t.Fatalf("err %v", err)
	}
	// 로그아웃한 계정은 건너뛰며 기본 인증이 성공하면 추가 조회하지 않는다.
	asked := false
	ghAccounts = func(context.Context, string) []string { asked = true; return nil }
	if _, _, _ = WithAccount(ctx, r.Dir, map[string]string{"https://example.com/o/r.git": "gone"}, try("", nil)); !slices.Equal(tried, []string{""}) || asked {
		t.Fatalf("tried %q, asked gh %v", tried, asked)
	}
	// SSH와 로컬 원격은 기본 설정으로 한 번만 실행한다.
	r.Git("remote", "set-url", "origin", r.Origin)
	if used, origin, err = WithAccount(ctx, r.Dir, prefer, try("c", nil)); used != "" || origin != "" || !errors.Is(err, denied) || !slices.Equal(tried, []string{""}) {
		t.Fatalf("local: used %q origin %q err %v tried %q", used, origin, err, tried)
	}
}

func checkAccountFallback(t *testing.T, used, origin string, err error, tried []string) {
	t.Helper()
	if err != nil || used != "c" || origin != "https://example.com/o/r.git" || !slices.Equal(tried, []string{"b", "", "active", "c"}) {
		t.Fatalf("used %q origin %q err %v tried %q", used, origin, err, tried)
	}
}
