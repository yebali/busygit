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

// account is a gh login and its token, used for one command at a time. gh's active account is left as it is.
type account struct{ login, token string }

// tokenHelper replaces every configured credential helper (-c credential.helper= empties the list first) for a command run as a gh account.
// The token comes in through the environment, so it never shows on the command line, and nothing is stored (store and erase are ignored).
const tokenHelper = `!f() { test "$1" = get || return 0; echo "username=$BUSYGIT_GH_USER"; echo "password=$BUSYGIT_GH_TOKEN"; }; f`

// ghAccounts is the gh logins for host, the active one first; none when gh is missing or logged out. Tests replace it.
var ghAccounts = func(ctx context.Context, host string) []string {
	out, err := exec.CommandContext(ctx, "gh", "auth", "status", "--hostname", host, "--json", "hosts").Output()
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

// ghToken is login's token for host. Tests replace it.
var ghToken = func(ctx context.Context, host, login string) (string, error) {
	out, err := exec.CommandContext(ctx, "gh", "auth", "token", "--hostname", host, "--user", login).Output()
	return strings.TrimSpace(string(out)), err
}

// authErr is the git error of a remote refusing access, nil for any other outcome. GitHub answers "Repository not found" for a private repository the account can't see.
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

// httpsOrigin is origin's host and its URL without any user part, or "" when origin isn't https (an ssh key is not a gh account).
func httpsOrigin(ctx context.Context, r Runner) (host, origin string) {
	s, err := r.Out(ctx, "remote", "get-url", "origin")
	u, perr := url.Parse(s)
	if err != nil || perr != nil || u.Scheme != "https" {
		return "", ""
	}
	u.User = nil // https://user:token@host/... : the user part never leaves here
	return u.Hostname(), u.String()
}

// WithAccount runs run, a command that reaches origin, as known[origin] (the gh account that worked last time) and then with the configured credentials.
// When origin is https and refuses both, run goes again as each other gh account logged in to that host (gh is only asked then). A failure that is not about access ends it.
// used is the gh account that worked ("" for the configured credentials); origin is what to remember it by ("" when origin isn't https).
func WithAccount(ctx context.Context, dir string, known map[string]string, run func(Runner) error) (used, origin string, err error) {
	r := Runner{Dir: dir}
	host, origin := httpsOrigin(ctx, r)
	if host == "" {
		return "", "", run(r)
	}
	order := []string{""} // "" = the configured credentials, in order only once
	if p := known[origin]; p != "" {
		order = []string{p, ""}
	}
	var first *Error
	var tried []string
	for i := 0; i < len(order); i++ {
		l, ra := order[i], r
		if l != "" {
			tok, err := ghToken(ctx, host, l) // fails for an account no longer logged in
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
		if l == "" { // the configured credentials were refused too: now every gh account for the host
			for _, a := range ghAccounts(ctx, host) {
				if !slices.Contains(order, a) {
					order = append(order, a)
				}
			}
		}
	}
	e := *first // the configured credentials always run, so first is set
	if len(tried) > 0 {
		e.Stderr += "\nTried gh accounts: " + strings.Join(tried, ", ")
	}
	return "", origin, &e
}
