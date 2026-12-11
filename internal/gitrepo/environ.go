package gitrepo

import (
	"context"
	"os/exec"
	"strings"

	"github.com/amasok/yugao/internal/env"
)

// The one rule of the environment yugao's gits (and ghq) run with
// (openspec/changes/test-env design-process.md 3.4): what is taken out of the Env's
// variables, and what each kind of git adds.

// Policy is the kind of git a command is, which decides what its environment adds.
type Policy int

const (
	// Read is a git that only reads (run, runC): never prompting, never fetching.
	Read Policy = iota
	// Net is a git that talks to a remote (push, ls-remote, the remote's settings, a
	// fast-forward's fetch): https and ssh only, never prompting, messages in English. It
	// keeps the user's ssh command and askpass (netKeeps).
	Net
	// Ghq is ghq root --all and git config --global ghq.root (internal/ghq): never
	// prompting.
	Ghq
)

// dropped are the variables taken out of the Env's for every Policy: they would point git
// at another repository, work tree, index or object store, add settings, run another
// program, write a file (a trace may hold a token), or change the protocols allowed.
var dropped = []string{
	// Another repository, work tree, index or object store.
	"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_NAMESPACE", "GIT_OBJECT_DIRECTORY",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_INDEX_FILE", "GIT_IMPLICIT_WORK_TREE",
	// Another history: commits' parents cut or replaced (git's own local_repo_env).
	"GIT_GRAFT_FILE", "GIT_SHALLOW_FILE",
	// The diff's form (its context lines over diff.go's --unified=3).
	"GIT_DIFF_OPTS",
	// Settings (and GIT_CONFIG_KEY_n / GIT_CONFIG_VALUE_n, droppedPrefixes).
	"GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT",
	// Another program.
	"GIT_EXEC_PATH", "GIT_EXTERNAL_DIFF", "GIT_PAGER", "GIT_EDITOR",
	// The protocols allowed.
	"GIT_PROTOCOL_FROM_USER",
	// A program run to reach a remote: kept by Net only (netKeeps).
	"GIT_SSH", "GIT_SSH_COMMAND", "GIT_ASKPASS",
}

// droppedPrefixes are the beginnings of the names taken out for every Policy.
var droppedPrefixes = []string{"GIT_CONFIG_KEY_", "GIT_CONFIG_VALUE_", "GIT_TRACE"}

// netKeeps are the names of dropped that Net keeps: the user's ssh key and https
// credentials are used through them (as push always did).
var netKeeps = []string{"GIT_SSH", "GIT_SSH_COMMAND", "GIT_ASKPASS"}

// adds are what each Policy puts after the Env's variables, in this order.
var adds = map[Policy][]string{
	// GIT_NO_LAZY_FETCH (git 2.44 and later) and GIT_ALLOW_PROTOCOL=none keep a read in a
	// partial clone from fetching what the clone left out (#49): the fetch would run what
	// the repository's settings name. A read that needs it fails with ErrNotFetched.
	Read: {"GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=none"},
	// Nobody can answer a prompt under the TUI; LC_ALL=C keeps git's words in English
	// (unreachable tells them apart).
	Net: {"GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https:ssh", "LC_ALL=C", "SSH_ASKPASS_REQUIRE=never"},
	Ghq: {"GIT_TERMINAL_PROMPT=0"},
}

// alsoDropped are names a Policy takes out of the Env's besides dropped and the names it
// adds: LANGUAGE is stronger than LC_ALL=C.
var alsoDropped = map[Policy][]string{Net: {"LANGUAGE"}}

// Environ is the environment of a git (or ghq) of kind p: e's variables without dropped
// (Net keeping netKeeps), the names p adds, the names in extra and alsoDropped; then
// what p adds, then extra (a caller's own values). Where a name comes twice, the last one
// is the one used. It reads nothing but e, p and extra.
func Environ(e env.Env, p Policy, extra ...string) []string {
	add := adds[p]
	out := make([]string, 0, len(add)+len(extra))
	for _, kv := range e.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if drops(p, k) || named(add, k) || named(extra, k) {
			continue
		}
		out = append(out, kv)
	}
	out = append(out, add...)
	return append(out, extra...)
}

// drops says whether p takes the Env's variable k out.
func drops(p Policy, k string) bool {
	for _, pre := range droppedPrefixes {
		if strings.HasPrefix(k, pre) {
			return true
		}
	}
	for _, d := range alsoDropped[p] {
		if k == d {
			return true
		}
	}
	for _, d := range dropped {
		if k == d {
			if p == Net {
				for _, n := range netKeeps {
					if k == n {
						return false
					}
				}
			}
			return true
		}
	}
	return false
}

// named says whether one of vars (NAME=value) is named k.
func named(vars []string, k string) bool {
	for _, kv := range vars {
		if n, _, _ := strings.Cut(kv, "="); n == k {
			return true
		}
	}
	return false
}

// gitCmd is git (the one in e's PATH, env.Command) with args, in Environ(e, p, extra...):
// the one place a git of this package is made.
func gitCmd(ctx context.Context, e env.Env, p Policy, extra []string, args ...string) (*exec.Cmd, error) {
	c, err := env.Command(ctx, e, "git", args...)
	if err != nil {
		return nil, err
	}
	c.Env = Environ(e, p, extra...)
	return c, nil
}
