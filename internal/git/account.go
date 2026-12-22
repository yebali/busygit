package git

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os/exec"
	"slices"
	"strings"
)

// account 는 한 명령에서만 쓸 gh 계정과 토큰이다. 활성 계정은 바꾸지 않는다.
type account struct{ login, token string }

// tokenHelper 는 기존 인증 도우미를 비우고 환경 변수에서만 토큰을 읽는다. 명령줄에 토큰을 노출하지 않으며 저장과 삭제 요청은 무시한다.
const tokenHelper = `!f() { test "$1" = get || return 0; echo "username=$BUSYGIT_GH_USER"; echo "password=$BUSYGIT_GH_TOKEN"; }; f` //nolint:gosec // G101 인증 정보는 실행 시 환경 변수에서만 읽는다.

// ghAccounts 는 호스트의 로그인 목록을 활성 계정부터 반환한다. gh가 없거나 로그아웃했다면 빈 목록을 반환한다.
var ghAccounts = func(ctx context.Context, host string) []string {
	out, err := exec.CommandContext(ctx, "gh", "auth", "status", "--hostname", host, "--json", "hosts").Output() //nolint:gosec // G204 gh의 고정 옵션에 호스트를 별도 인자로 전달한다.
	var st struct {
		Hosts map[string][]struct {
			Login, State string
			Active       bool
		}
	}
	if err != nil || json.Unmarshal(out, &st) != nil {
		return nil
	}
	var logins []string
	for _, a := range st.Hosts[host] {
		switch {
		case a.State != "success":
		case a.Active:
			logins = append([]string{a.Login}, logins...)
		default:
			logins = append(logins, a.Login)
		}
	}
	return logins
}

// ghToken 은 해당 호스트와 계정의 토큰을 반환한다.
var ghToken = func(ctx context.Context, host, login string) (string, error) {
	out, err := exec.CommandContext(ctx, "gh", "auth", "token", "--hostname", host, "--user", login).Output() //nolint:gosec // G204 gh의 고정 옵션에 호스트와 계정을 별도 인자로 전달한다.
	return strings.TrimSpace(string(out)), err
}

// authErr 는 원격 접근이 거부됐을 때만 Git 오류를 반환한다. GitHub는 접근할 수 없는 비공개 저장소에 "Repository not found"로 응답한다.
func authErr(err error) *Error {
	var ge *Error
	if !errors.As(err, &ge) {
		return nil
	}
	for _, s := range []string{"denied to", "error: 403", "error: 401", "Repository not found", "Authentication failed", "could not read Username"} {
		if strings.Contains(ge.Stderr, s) {
			return ge
		}
	}
	return nil
}

// httpsOrigin 은 HTTPS 원격의 호스트와 사용자 정보를 지운 URL을 반환한다. 다른 프로토콜이면 둘 다 빈 문자열이다.
func httpsOrigin(ctx context.Context, r Runner) (host, origin string) {
	s, err := r.Out(ctx, "remote", "get-url", "origin")
	u, perr := url.Parse(s)
	if err != nil || perr != nil || u.Scheme != "https" {
		return "", ""
	}
	u.User = nil // 사용자 이름과 토큰을 제거한다.
	return u.Hostname(), u.String()
}

// WithAccount 는 마지막으로 성공한 gh 계정과 기본 인증 정보 순으로 작업을 시도한다.
// HTTPS 원격이 둘 다 거부하면 같은 호스트의 다른 계정도 시도한다. 인증 이외의 오류에서는 중단한다.
// used는 성공한 계정이며 기본 인증이면 빈 문자열이다. origin은 계정 저장 키이며 HTTPS가 아니면 비어 있다.
func WithAccount(ctx context.Context, dir string, known map[string]string, run func(Runner) error) (used, origin string, err error) {
	r := Runner{Dir: dir}
	host, origin := httpsOrigin(ctx, r)
	if host == "" {
		r.ssh = true
		return "", "", run(r)
	}
	order := []string{""} // 빈 문자열은 기본 인증이며 한 번만 시도한다.
	if p := known[origin]; p != "" {
		order = []string{p, ""}
	}
	var first *Error
	var tried []string
	for i := 0; i < len(order); i++ {
		l, ra := order[i], r
		if l != "" {
			tok, err := ghToken(ctx, host, l) // 로그아웃한 계정은 건너뛴다.
			if err != nil || tok == "" {
				continue
			}
			ra.as, tried = &account{l, tok}, append(tried, l)
		}
		err := run(ra)
		refused := authErr(err)
		if refused == nil {
			return l, origin, err
		}
		if first == nil {
			first = refused
		}
		if l == "" { // 기본 인증도 거부된 뒤에만 호스트의 모든 계정을 조회한다.
			for _, a := range ghAccounts(ctx, host) {
				if !slices.Contains(order, a) {
					order = append(order, a)
				}
			}
		}
	}
	e := *first // 기본 인증은 반드시 시도하므로 first가 설정돼 있다.
	if len(tried) > 0 {
		e.Stderr += "\nTried gh accounts: " + strings.Join(tried, ", ")
	}
	return "", origin, &e
}
