package ghq

import (
	"context"
	"errors"
	"os/exec"
	"strings"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/gitrepo"
)

// `ghq get` (openspec/changes/archive/2026-12-14-ghq-anywhere design-github.md 4 章): yugao builds the URL
// itself from a checked owner/name, gives ghq that URL and --no-recursive (and --bare when
// the settings ask) only, runs it in an empty temporary folder (so neither ghq nor git
// reads a repository's .git/config), without the variables that point git at another
// repository or settings, and adds no token. The caller runs the command on the user's
// terminal.

// GetOptions are the settings' [ghq] (settings.GhqConfig).
type GetOptions struct {
	// SSH: ssh://git@github.com/<owner>/<name> in place of https://github.com/<owner>/<name>.
	SSH bool
	// Bare: ghq get --bare.
	Bare bool
}

// ErrNoGhq is a PATH without ghq: nothing is fetched (the caller tells the user how to
// clone it themselves).
var ErrNoGhq = errors.New("ghq: not found in PATH")

// errBadRepo is an owner/name not of GitHub's form.
var errBadRepo = errors.New("ghq: not an owner/name of GitHub")

// URL is the URL `ghq get` is given for the GitHub repository gh (owner/name): ok is false
// when gh is not of GitHub's form (an owner of letters, digits and -, not beginning with
// -; a name of letters, digits, ., _ and -, not . or .., not ending in .git).
func URL(gh string, ssh bool) (string, bool) {
	owner, name, ok := strings.Cut(gh, "/")
	if !ok || !validOwner(owner) || !validName(name) {
		return "", false
	}
	if ssh {
		return "ssh://git@github.com/" + owner + "/" + name, true
	}
	return "https://github.com/" + owner + "/" + name, true
}

// Args are the arguments `ghq get` is given for gh.
func Args(gh string, o GetOptions) ([]string, bool) {
	u, ok := URL(gh, o.SSH)
	if !ok {
		return nil, false
	}
	args := []string{"get", "--no-recursive"}
	if o.Bare {
		args = append(args, "--bare")
	}
	return append(args, u), true
}

// Get is `ghq get --no-recursive [--bare] <url>` for gh, ghq found in e's PATH, to run in
// a new empty temporary folder (done removes it, once the command has ended), its
// environment gitrepo.GhqGet's. Its standard streams are the caller's to set (the user's
// terminal). No PATH with ghq is ErrNoGhq.
func Get(ctx context.Context, e env.Env, gh string, o GetOptions) (*exec.Cmd, func(), error) {
	args, ok := Args(gh, o)
	if !ok {
		return nil, nil, errBadRepo
	}
	c, done, err := runIn(ctx, e, gitrepo.GhqGet, "ghq", args...)
	if errors.Is(err, exec.ErrNotFound) {
		return nil, nil, ErrNoGhq
	}
	if err != nil {
		return nil, nil, err
	}
	return c, done, nil
}

// Available reports whether e's PATH has ghq (nothing is run).
func Available(e env.Env) bool {
	_, err := env.LookPath(e, "ghq")
	return err == nil
}

func validOwner(s string) bool {
	if s == "" || len(s) > 39 || s[0] == '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '-') {
			return false
		}
	}
	return true
}

func validName(s string) bool {
	if s == "" || len(s) > 100 || s == "." || s == ".." || s[0] == '-' || strings.HasSuffix(strings.ToLower(s), ".git") {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}
