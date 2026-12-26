package gitrepo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/amasok/yugao/internal/env"
)

// The one rule of the environment yugao's gits (and ghq) run with
// (openspec/changes/archive/2026-12-14-test-env design-process.md 3.4): what is taken out of the Env's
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
	// GhqGet is ghq get, run on the user's terminal for the user (internal/ghq's Get,
	// openspec/changes/archive/2026-12-14-ghq-anywhere design-github.md 4 章): git may ask the user for their
	// credentials, and the user's ssh command and askpass are kept (netKeeps), as Net.
	GhqGet
)

// dropped are the variables taken out of the Env's for every Policy: they would point git
// at another repository, work tree, index or object store, add settings, run another
// program, write a file (a trace may hold a token), or change the protocols allowed.
var dropped = []string{
	// Another repository, work tree, index or object store.
	"GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_NAMESPACE", "GIT_OBJECT_DIRECTORY",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_INDEX_FILE", "GIT_IMPLICIT_WORK_TREE",
	// Another history: commits' parents cut or replaced (git's own local_repo_env).
	// GIT_GRAFT_FILE is not here: every Policy sets it (sameHistory), which takes the Env's
	// out.
	"GIT_SHALLOW_FILE",
	// The diff's form (its context lines over diff.go's --unified=3).
	"GIT_DIFF_OPTS",
	// Settings (and GIT_CONFIG_KEY_n / GIT_CONFIG_VALUE_n, droppedPrefixes).
	"GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT",
	// Another program. GIT_PROXY_COMMAND is for git:// alone, which yugao never uses (the
	// proxies of https and ssh are http_proxy and the like, and ssh's own settings, kept).
	"GIT_EXEC_PATH", "GIT_EXTERNAL_DIFF", "GIT_PAGER", "GIT_EDITOR", "GIT_SEQUENCE_EDITOR",
	"GIT_PROXY_COMMAND",
	// The protocols allowed.
	"GIT_PROTOCOL_FROM_USER",
	// A program run to reach a remote: kept by Net only (netKeeps).
	"GIT_SSH", "GIT_SSH_COMMAND", "GIT_ASKPASS",
}

// droppedPrefixes are the beginnings of the names taken out for every Policy.
// GIT_ATTR_ (GIT_ATTR_SOURCE, GIT_ATTR_NOSYSTEM) would choose the attributes that decide
// how a file is shown (a text file as binary). GIT_TEST_ are the switches of git's own
// tests (GIT_TEST_FSMONITOR names a program to run). GIT_REDIRECT_STD (…IN, …OUT, …ERR) are
// the files git for Windows uses instead of its standard input and outputs: what yugao
// reads from git would go to a file, or come from one.
var droppedPrefixes = []string{"GIT_CONFIG_KEY_", "GIT_CONFIG_VALUE_", "GIT_TRACE", "GIT_ATTR_", "GIT_TEST_", "GIT_REDIRECT_STD"}

// netKeeps are the names of dropped that Net keeps: the user's ssh key and https
// credentials are used through them (as push always did).
var netKeeps = []string{"GIT_SSH", "GIT_SSH_COMMAND", "GIT_ASKPASS"}

// noGraftFile is where every Policy's GIT_GRAFT_FILE points: a path that cannot exist (a
// name under the null device), so git reads no grafts. Pointing it at the null device itself
// would make git print the grafts' deprecation advice on every command.
var noGraftFile = filepath.Join(os.DevNull, "yugao-no-grafts")

// sameHistory are what every Policy adds so that the history git reads is the one git
// sends (ADR 0100, the sandbox's consequences): no replace refs (refs/replace/*, which git's
// pack-objects ignores, so a read would show one commit while a push sends another) and no
// grafts (<common dir>/info/grafts, which cut a commit's parents). The sandbox can write
// both into .git.
var sameHistory = []string{"GIT_NO_REPLACE_OBJECTS=1", "GIT_GRAFT_FILE=" + noGraftFile}

// noReplaceArgs come before every git gitCmd makes (the command line's settings are
// stronger than the repository's, and reach the gits git runs through
// GIT_CONFIG_PARAMETERS): before git 2.42 the repository's core.useReplaceRefs=true would
// turn the replace refs back on over GIT_NO_REPLACE_OBJECTS; and the commit-graph
// (objects/info/commit-graph, which the sandbox can write) is not read, since git takes a
// commit's tree and parents from it without checking them against the commit, so a forged
// one would show another tree than the one a push sends. Nor are the pack bitmaps
// (objects/pack/*.bitmap, the multi-pack index's too): pack-objects, which a push runs,
// would take what each commit reaches from them instead of from the objects the reads
// check (push.useBitmaps is git 2.38 and later; an older git ignores it).
var noReplaceArgs = []string{"-c", "core.useReplaceRefs=false", "-c", "core.commitGraph=false",
	"-c", "pack.useBitmaps=false", "-c", "push.useBitmaps=false"}

// noAttributes are the extra variables (for runWith) of the git that shows a diff (Diff):
// no system gitattributes, and attributes read from the empty tree (emptyTree) instead of
// a working tree, an index or attr.tree (git 2.40 and later; an older git ignores it, and
// the repository Diff runs git in has none of those). With Diff's
// core.attributesFile=/dev/null and a repository without info/attributes, no attribute
// decides how a file is shown: a file is binary when git finds it so by its bytes.
func noAttributes(sha256 bool) []string {
	return []string{"GIT_ATTR_NOSYSTEM=1", "GIT_ATTR_SOURCE=" + emptyTree(sha256)}
}

// noSystemAttributes are the extra variables of a git on a bare repository of yugao's own
// that is to read no attributes: it has none, and core.attributesFile is given too.
var noSystemAttributes = []string{"GIT_ATTR_NOSYSTEM=1"}

// onlyItsConfig are the extra variables of a git on a git directory yugao made from the
// settings it checked (shadow.go): the objects are in the folder objects, and no other file
// of settings is read, the user's being in that directory's config already (empty is an
// empty file). git before 2.32 does not know GIT_CONFIG_GLOBAL and reads the user's file
// once more.
func onlyItsConfig(objects, empty string) []string {
	return []string{"GIT_OBJECT_DIRECTORY=" + objects, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + empty}
}

// onlyUsersConfig are the extra variables of a git on the temporary repository of a fetch:
// besides that repository's own config, the one file of settings read is user, which yugao
// wrote.
func onlyUsersConfig(user string) []string {
	return []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + user}
}

// indexAt is the extra variable of a git that uses the index at path.
func indexAt(path string) string { return "GIT_INDEX_FILE=" + path }

// committerVars are the extra variables of a git that writes refs: who their reflogs name,
// but for a variable e has already.
func committerVars(e env.Env, name, email string) []string {
	var vars []string
	for _, x := range [][2]string{{"GIT_COMMITTER_NAME", name}, {"GIT_COMMITTER_EMAIL", email}} {
		if _, ok := e.Lookup(x[0]); !ok {
			vars = append(vars, x[0]+"="+x[1])
		}
	}
	return vars
}

// emptyTree is the id of the empty tree, which git knows without reading it.
func emptyTree(sha256 bool) string {
	if sha256 {
		return "6ef19b41225c5369f1c104d45d8d85efa9b057b53b14b4b9b939dd74decc5321"
	}
	return "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
}

// adds are what each Policy puts after the Env's variables, in this order.
var adds = map[Policy][]string{
	// GIT_NO_LAZY_FETCH (git 2.44 and later) and GIT_ALLOW_PROTOCOL=none keep a read in a
	// partial clone from fetching what the clone left out (#49): the fetch would run what
	// the repository's settings name. A read that needs it fails with ErrNotFetched.
	Read: append([]string{"GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_ALLOW_PROTOCOL=none"}, sameHistory...),
	// Nobody can answer a prompt under the TUI; LC_ALL=C keeps git's words in English
	// (unreachable tells them apart).
	Net: append([]string{"GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https:ssh", "LC_ALL=C", "SSH_ASKPASS_REQUIRE=never"}, sameHistory...),
	Ghq: append([]string{"GIT_TERMINAL_PROMPT=0"}, sameHistory...),
	// The user is at the terminal: git may ask for their credentials.
	GhqGet: append([]string{}, sameHistory...),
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
			if p == Net || p == GhqGet {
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
// the one place a git of this package is made. noReplaceArgs come first.
func gitCmd(ctx context.Context, e env.Env, p Policy, extra []string, args ...string) (*exec.Cmd, error) {
	c, err := env.Command(ctx, e, "git", append(append([]string{}, noReplaceArgs...), args...)...)
	if err != nil {
		return nil, err
	}
	c.Env = Environ(e, p, extra...)
	return c, nil
}
