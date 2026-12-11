package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/termsafe"
)

// Sending a branch to GitHub (design.md 7 章): the push URL of a remote and whether it is
// the repository's on github.com, what a remote branch points at, a push of an approved
// commit (never forced), and the upstream of the local branch.
//
// The repository's configuration is not trusted (an agent can write it): the URLs are
// checked against the rewriting rules (insteadOf, pushInsteadOf) each time git is to use
// them, git runs without the variables that point it elsewhere, detached from the
// terminal, and only https and ssh are allowed.

// The bounds of running git for these.
const (
	maxNetStdout  = 4 << 20  // what git prints (ls-remote of one ref, a porcelain push)
	maxNetStderr  = 64 << 10 // its error output, kept for the message
	maxMessage    = 200      // characters of git's error output in an error
	maxURL        = 2048
	netGitTimeout = 5 * time.Minute // when the caller's context has no deadline
)

var (
	// ErrInvalid is an argument refused before git is run: a remote, branch, oid or URL
	// not of its form (one starting with '-' would be read as an option).
	ErrInvalid = errors.New("gitrepo: not of its form")
	// ErrNotTheRepository is a push URL that is not the expected repository's on
	// github.com (a fork, another host, rewritten by insteadOf), or a URL git would
	// rewrite to another.
	ErrNotTheRepository = errors.New("gitrepo: the push URL is not the repository's on github.com")
)

// RemoteError is git failing (to talk to the remote, or locally). Message is git's error
// output, terminal-safe, on one line, at most 200 characters. NotReached: what git said
// is that the remote could not be reached (no network, the host not found, timed out),
// not that it refused (no access, no such repository).
type RemoteError struct {
	Message    string
	NotReached bool
	exit       int // git's exit status (0 when it did not exit)
}

func (e *RemoteError) Error() string { return "gitrepo: " + e.Message }

// PushError is a push that did not happen. Rejected: the remote answered and refused the
// update (not a fast-forward: it has commits the local branch has not; or a hook of the
// remote declined it). NotReached: the remote could not be reached. Neither: another
// failure (no access, no such repository, the commit is not here). Message is git's
// words, terminal-safe, on one line, at most 200 characters.
type PushError struct {
	Rejected   bool
	NotReached bool
	Message    string
}

func (e *PushError) Error() string {
	if e.Rejected {
		return "gitrepo: the push was rejected: " + e.Message
	}
	return "gitrepo: the push failed: " + e.Message
}

// PushURL is remote's push URL (`git remote get-url --push`, which applies insteadOf and
// pushInsteadOf), when it is repository owner/name's on github.com (https or ssh; names
// compared without case) and no rewriting rule would change it again. Another URL is
// ErrNotTheRepository, with the URL (without what may be a password) in the message.
func PushURL(ctx context.Context, e env.Env, dir, remote, owner, name string) (string, error) {
	if !validRef(remote) {
		return "", fmt.Errorf("%w: the remote %q", ErrInvalid, clipMsg(remote))
	}
	out, _, err := netGit(ctx, e, dir, "remote", "get-url", "--push", "--", remote)
	if err != nil {
		return "", err
	}
	u := strings.TrimSpace(out)
	o, n, ok := GitHubRepoOf(u)
	if !ok || !strings.EqualFold(o, owner) || !strings.EqualFold(n, name) {
		return "", fmt.Errorf("%w: %s is not github.com/%s/%s", ErrNotTheRepository, clipMsg(redactURL(u)), clipMsg(owner), clipMsg(name))
	}
	if err := checkRewrites(ctx, e, dir, u); err != nil {
		return "", err
	}
	return u, nil
}

// GitHubRepoOf reads owner/name of a GitHub repository's URL: https://github.com/o/n,
// ssh://git@github.com[:22]/o/n or git@github.com:o/n, each with an optional ".git" and
// "/". Any other URL (another host, a user or password in an https URL, a port, a query)
// is not one.
func GitHubRepoOf(u string) (owner, name string, ok bool) {
	var path string
	for _, prefix := range []string{"https://github.com/", "ssh://git@github.com/", "ssh://git@github.com:22/", "git@github.com:"} {
		if len(u) > len(prefix) && strings.EqualFold(u[:len(prefix)], prefix) {
			path = u[len(prefix):]
			break
		}
	}
	if path == "" {
		return "", "", false
	}
	path = strings.TrimSuffix(path, "/")
	path = strings.TrimSuffix(path, ".git")
	owner, name, _ = strings.Cut(path, "/")
	if !validOwner(owner) || !validName(name) {
		return "", "", false
	}
	return owner, name, true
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
	if s == "" || len(s) > 100 || s == "." || s == ".." {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}

// checkRewrites refuses url (ErrNotTheRepository) when one of the repository's (or the
// user's) url.<base>.insteadOf or pushInsteadOf rules would rewrite it: git applies them
// again to a URL it is given, so the URL checked would not be where git goes.
func checkRewrites(ctx context.Context, e env.Env, dir, url string) error {
	out, _, err := netGit(ctx, e, dir, "config", "-z", "--get-regexp", `^url\..*\.(push)?insteadof$`)
	if err != nil {
		var re *RemoteError
		if errors.As(err, &re) && re.exit == 1 && out == "" {
			return nil // exit status 1: no such rule
		}
		return err
	}
	for _, entry := range strings.Split(out, "\x00") {
		if entry == "" {
			continue
		}
		// A rule with an empty value (or none) matches every URL: git compares prefixes.
		_, value, _ := strings.Cut(entry, "\n")
		if len(value) <= len(url) && strings.EqualFold(url[:len(value)], value) {
			return fmt.Errorf("%w: a url.*.insteadOf rule of git's configuration rewrites %s", ErrNotTheRepository, clipMsg(redactURL(url)))
		}
	}
	return nil
}

// remoteURL checks a URL git is to talk to: of its form, the repository's on github.com
// (a test's redirect sends it to a folder, RedirectRepoForTests), and not rewritten by a
// rule.
func remoteURL(ctx context.Context, e env.Env, dir, url string) error {
	if !validURL(url) {
		return fmt.Errorf("%w: the URL", ErrInvalid)
	}
	if _, _, ok := GitHubRepoOf(url); !ok {
		return fmt.Errorf("%w: %s", ErrNotTheRepository, clipMsg(redactURL(url)))
	}
	if err := checkRewrites(ctx, e, dir, url); err != nil {
		return err
	}
	return checkRemoteAliases(ctx, e, dir)
}

// remoteAliasKeys matches the settings of a remote whose name has a ":" in it, as every URL
// yugao pushes to has (GitHubRepoOf): git takes the URL given to push as a remote's name as
// well, and applies remote.<URL>.* (pushurl among them) to the push. git itself does not
// make such remotes ("not a valid remote name"); one with a "/" (team/up) is ordinary. A
// setting's own name (after the last dot) has no ":", so a match is a remote's of such a
// name. localAliasKeys adds "/" for the tests, which push to local folders.
const (
	remoteAliasKeys = `^remote\..*:.*$`
	localAliasKeys  = `^remote\..*[/:].*$`
)

// checkRemoteAliases refuses a repository with a remote named like a URL (design.md 7.5:
// a sandboxed agent can write .git/config).
func checkRemoteAliases(ctx context.Context, e env.Env, dir string) error {
	if dir == "" {
		return nil
	}
	keys := remoteAliasKeys
	if redirecting() {
		keys = localAliasKeys
	}
	out, _, err := netGit(ctx, e, dir, "config", "-z", "--get-regexp", keys)
	if err != nil {
		var re *RemoteError
		if errors.As(err, &re) && re.exit == 1 && out == "" {
			return nil // exit status 1: no such remote
		}
		return err
	}
	key, _, _ := strings.Cut(strings.TrimRight(out, "\x00"), "\n")
	return fmt.Errorf("%w: git's configuration has a remote named like a URL (%s)", ErrNotTheRepository, clipMsg(redactURL(key)))
}

// LsRemote is the commit branch points at on the remote at url (`git ls-remote`), and
// whether the branch is there. Failing to talk to it is a *RemoteError.
func LsRemote(ctx context.Context, e env.Env, dir, url, branch string) (oid string, found bool, err error) {
	if !validURL(url) || !validRef(branch) {
		return "", false, fmt.Errorf("%w: the remote branch to read", ErrInvalid)
	}
	if err := remoteURL(ctx, e, dir, url); err != nil {
		return "", false, err
	}
	ref := "refs/heads/" + branch
	// Outside the repository (design.md 7.5): ls-remote needs only the URL, and so reads no
	// setting of the repository's (a sandboxed agent can write .git/config) — the
	// confirmation screen runs it before the user saw them.
	out, _, err := netGit(ctx, e, "", "ls-remote", "--refs", "--", testTarget(dir, url), ref)
	if err != nil {
		return "", false, err
	}
	for _, line := range strings.Split(out, "\n") {
		o, r, ok := strings.Cut(line, "\t")
		if !ok || r != ref {
			continue // ls-remote matches the end of a name: only this ref is the branch
		}
		if !validOID(o) {
			return "", false, &RemoteError{Message: "ls-remote printed a commit not of its form"}
		}
		return o, true, nil
	}
	return "", false, nil
}

// Push sends commit oid to branch on the remote at url (`git push <url>
// <oid>:refs/heads/<branch>`), never forced: a remote branch with commits that oid does
// not have refuses it. The remote already at oid is no error. The errors are *PushError,
// ErrInvalid and ErrNotTheRepository.
//
// pins ("key=value", see PushPins) are given to git as -c, over the repository's settings.
func Push(ctx context.Context, e env.Env, dir, url, oid, branch string, pins ...string) error {
	if !validURL(url) || !validOID(oid) || !validRef(branch) {
		return fmt.Errorf("%w: the push", ErrInvalid)
	}
	pinArgs, err := pinArgs(pins)
	if err != nil {
		return err
	}
	if err := remoteURL(ctx, e, dir, url); err != nil {
		return err
	}
	// The commit must be here: otherwise git's failure would read as the remote's refusal.
	if _, _, err := netGit(ctx, e, dir, "cat-file", "-e", oid+"^{commit}"); err != nil {
		return &PushError{Message: "the commit " + oid[:12] + " is not in the repository"}
	}
	ref := "refs/heads/" + branch
	out, errOut, err := netGit(ctx, e, dir, append(pinArgs, "push", "--porcelain", "--no-follow-tags", "--recurse-submodules=no", "--", testTarget(dir, url), oid+":"+ref)...)
	if err == nil {
		return nil
	}
	var re *RemoteError
	if !errors.As(err, &re) {
		return err
	}
	// --porcelain prints a line for each ref: "!\t<src>:<dst>\t[rejected] (non-fast-forward)".
	// Only the remote's refusal of the update is a rejection, not a failure to send it.
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(line, "\t", 3)
		if len(f) == 3 && f[0] == "!" && strings.HasSuffix(f[1], ":"+ref) &&
			(strings.HasPrefix(f[2], "[rejected]") || strings.HasPrefix(f[2], "[remote rejected]")) {
			msg := f[2]
			if hint := oneLine(errOut); hint != "" {
				msg += ": " + hint
			}
			return &PushError{Rejected: true, Message: clipMsg(msg)}
		}
	}
	return &PushError{NotReached: re.NotReached, Message: re.Message}
}

// SetUpstream makes branch track branch of remote (branch.<branch>.remote and .merge) and
// sets remote's tracking ref of it to oid, what a push to the remote by its name does (a
// push to its URL does not). The tracking ref is set first: a commit not here changes
// nothing.
func SetUpstream(ctx context.Context, e env.Env, dir, remote, branch, oid string, pins ...string) error {
	if !validRef(remote) || !validRef(branch) || !validOID(oid) {
		return fmt.Errorf("%w: the upstream", ErrInvalid)
	}
	pa, err := pinArgs(pins)
	if err != nil {
		return err
	}
	for _, args := range [][]string{
		{"update-ref", "-m", "yugao: push", "--", "refs/remotes/" + remote + "/" + branch, oid},
		{"config", "--", "branch." + branch + ".remote", remote},
		{"config", "--", "branch." + branch + ".merge", "refs/heads/" + branch},
	} {
		if _, _, err := netGit(ctx, e, dir, append(slices.Clone(pa), args...)...); err != nil {
			return err
		}
	}
	return nil
}

// validOID: a full commit id, 40 (SHA-1) or 64 (SHA-256) lowercase hex digits.
func validOID(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
			return false
		}
	}
	return true
}

// validRef: a branch's (or remote's) name of git's form that cannot be read as an option
// and that termsafe leaves as it is: 1-255 bytes, not starting with '-', no "..", "@{",
// "//", no part starting with '.' or ending with ".lock", none of space ~ ^ : ? * [ \ or
// a control character, not starting or ending with '/', not ending with '.', not "@".
func validRef(s string) bool {
	if s == "" || len(s) > 255 || s[0] == '-' || s == "@" || !utf8.ValidString(s) || !termsafe.Safe(s) ||
		strings.Contains(s, "..") || strings.Contains(s, "@{") || strings.Contains(s, "//") ||
		strings.HasPrefix(s, "/") || strings.HasSuffix(s, "/") || strings.HasSuffix(s, ".") {
		return false
	}
	for _, r := range s {
		if r <= ' ' || r == 0x7f || strings.ContainsRune("~^:?*[\\", r) {
			return false
		}
	}
	for _, part := range strings.Split(s, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

// validURL: a URL git may push to: not starting with '-', printable without spaces, at
// most 2048 bytes, and no "::" (git's transport helpers, ext:: among them, which run
// commands). The protocols are also limited when git runs (GIT_ALLOW_PROTOCOL).
func validURL(s string) bool {
	if s == "" || len(s) > maxURL || s[0] == '-' || strings.Contains(s, "::") || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r <= ' ' || r == 0x7f || !termsafe.Safe(string(r)) {
			return false
		}
	}
	return true
}

// redactURL is u without what may hold a secret: what is between "://" and "@" (a user
// and password), and a query or fragment.
func redactURL(u string) string {
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	scheme, rest, ok := strings.Cut(u, "://")
	if !ok {
		return u
	}
	host, path, hasPath := strings.Cut(rest, "/")
	if i := strings.LastIndex(host, "@"); i >= 0 {
		host = host[i+1:]
	}
	if hasPath {
		return scheme + "://" + host + "/" + path
	}
	return scheme + "://" + host
}

// The environment git runs in for these: none of the variables that point git at another
// repository, config or program, no prompt for a password (nobody can answer it under the
// TUI), only https and ssh as protocols, and messages in English.
var droppedEnv = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
	"GIT_COMMON_DIR", "GIT_NAMESPACE", "GIT_EXEC_PATH", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT",
	"GIT_ALLOW_PROTOCOL", "GIT_PROTOCOL_FROM_USER", "GIT_TERMINAL_PROMPT", "GIT_EDITOR", "GIT_PAGER", "LC_ALL", "LANGUAGE",
	"SSH_ASKPASS_REQUIRE",
}

func netEnv(e env.Env) []string {
	var vars []string
	for _, kv := range e.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if slices.Contains(droppedEnv, k) || strings.HasPrefix(k, "GIT_CONFIG_KEY_") || strings.HasPrefix(k, "GIT_CONFIG_VALUE_") ||
			strings.HasPrefix(k, "GIT_TRACE") {
			continue
		}
		vars = append(vars, kv)
	}
	protocols := "https:ssh"
	if redirecting() {
		protocols += ":file"
	}
	return append(vars, "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL="+protocols, "LC_ALL=C", "SSH_ASKPASS_REQUIRE=never")
}

// netGit runs git (the one in e's PATH) in dir, without a shell or stdin, in netEnv(e),
// detached from the terminal (ssh cannot ask for a passphrase or a host key over the TUI:
// it fails instead), its output capped, stopped after netGitTimeout when ctx has no
// deadline. A failure is a *RemoteError with git's error output.
func netGit(ctx context.Context, e env.Env, dir string, args ...string) (stdout, stderr string, err error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, netGitTimeout)
		defer cancel()
	}
	vars := netEnv(e)
	if dir == "" {
		// No repository: an empty folder of its own, above which git looks for none.
		tmp, err := os.MkdirTemp("", "yugao-git-")
		if err != nil {
			return "", "", err
		}
		defer os.RemoveAll(tmp)
		dir = tmp
		vars = append(vars, "GIT_CEILING_DIRECTORIES="+filepath.Dir(tmp))
	}
	c, err := env.Command(ctx, e, "git", append([]string{"-C", dir}, args...)...)
	if err != nil {
		// No git in e's PATH (or only in a relative element of it): what exec's Run says.
		return "", "", &RemoteError{Message: clipMsg("git " + subcommand(args) + ": " + oneLine(err.Error()))}
	}
	c.Env = vars
	detach(c)
	out := &capped{max: maxNetStdout}
	errOut := &capped{max: maxNetStderr}
	c.Stdout, c.Stderr = out, errOut
	c.WaitDelay = time.Second
	runErr := c.Run()
	name := subcommand(args)
	if out.over {
		return "", "", &RemoteError{Message: fmt.Sprintf("git %s printed more than %d bytes", name, maxNetStdout)}
	}
	if runErr != nil {
		msg := oneLine(errOut.buf.String())
		e := &RemoteError{NotReached: ctx.Err() != nil || unreachable(msg)}
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			e.exit = ee.ExitCode()
		}
		switch {
		case ctx.Err() != nil:
			msg = ctx.Err().Error()
		case msg == "":
			msg = runErr.Error()
		}
		e.Message = clipMsg("git " + name + ": " + msg)
		return out.buf.String(), errOut.buf.String(), e
	}
	return out.buf.String(), errOut.buf.String(), nil
}

// subcommand is git's command in args, after the -c pins.
func subcommand(args []string) string {
	for i := 0; i < len(args); i++ {
		if args[i] == "-c" {
			i++
			continue
		}
		return args[i]
	}
	return ""
}

// pinnedKeys are the settings of one value that PushPins pins (lowercase, as git config
// lists them). Settings of many values (credential.helper, url.*.insteadOf) cannot be
// pinned with -c: what runs on push is read again right before instead.
var pinnedKeys = map[string]bool{
	"core.sshcommand": true, "core.askpass": true, "core.hookspath": true,
	"http.proxy": true, "http.sslcainfo": true, "http.sslcapath": true, "http.sslcert": true, "http.sslkey": true,
	"http.sslverify": true, "push.gpgsign": true, "gpg.program": true, "gpg.format": true,
	"gpg.ssh.program": true, "gpg.openpgp.program": true, "gpg.x509.program": true, "ssh.variant": true,
	"protocol.allow": true,
}

// PushPins are the settings of one value among runs (what runs on push, as approved:
// read again and found the same), as "key=value", to give git push and the upstream's
// commands with -c: a setting written to the repository after they were read does not
// win over the command line (design.md 7.5). core.hooksPath is always pinned, to the
// hooks folder git uses here when the repository sets none.
func (r *Repo) PushPins(ctx context.Context, runs []outbox.PushRun) ([]string, error) {
	count := map[string]int{}
	for _, x := range runs {
		if x.Kind == outbox.RunConfig {
			count[strings.ToLower(x.Name)]++
		}
	}
	var pins []string
	for _, x := range runs {
		k := strings.ToLower(x.Name)
		// An empty value is not pinned: git config -z prints a boolean set without a value
		// ("[http] sslVerify", true) as empty too, and "-c key=" would read as false. The
		// reading again just before covers it.
		if x.Kind == outbox.RunConfig && pinnedKeys[k] && count[k] == 1 && x.Value != "" {
			pins = append(pins, k+"="+x.Value)
		}
	}
	if count["core.hookspath"] == 0 {
		out, err := run(ctx, r.env, r.dir, maxOutput, "rev-parse", "--path-format=absolute", "--git-path", "hooks")
		if err != nil {
			return nil, err
		}
		pins = append(pins, "core.hookspath="+strings.TrimRight(string(out), "\r\n"))
	}
	return pins, nil
}

// pinArgs are pins as git's -c arguments.
func pinArgs(pins []string) ([]string, error) {
	var args []string
	for _, p := range pins {
		k, _, ok := strings.Cut(p, "=")
		if !ok || !pinnedKeys[k] {
			return nil, fmt.Errorf("%w: a setting to pin (%s)", ErrInvalid, termsafe.String(k))
		}
		args = append(args, "-c", p)
	}
	return args, nil
}

// unreachableWords are what git, curl and ssh say when the remote cannot be reached, as
// opposed to refusing (lowercased; LC_ALL=C keeps them in English).
var unreachableWords = []string{
	"could not resolve host", "could not resolve hostname", "temporary failure in name resolution",
	"name or service not known", "nodename nor servname", "connection refused", "connection timed out",
	"operation timed out", "timed out", "network is unreachable", "no route to host", "failed to connect",
	"connection reset", "couldn't connect to server", "kex_exchange_identification", "connection closed by remote host",
}

func unreachable(msg string) bool {
	m := strings.ToLower(msg)
	for _, w := range unreachableWords {
		if strings.Contains(m, w) {
			return true
		}
	}
	return false
}

// capped keeps up to max bytes and drops the rest, noting that it did.
type capped struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); len(p) > room {
		c.over = true
		c.buf.Write(p[:max(room, 0)])
		return len(p), nil
	}
	return c.buf.Write(p)
}

// oneLine is git's error output on one line: its "hint:" lines dropped, terminal-safe.
func oneLine(s string) string {
	var lines []string
	for _, l := range strings.Split(termsafe.String(s), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "hint:") {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, " ")
}

// clipMsg makes s terminal-safe, folds its spaces, and cuts it to at most maxMessage
// characters, with "…" when it was cut.
func clipMsg(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		return r
	}, termsafe.String(s)))
	if utf8.RuneCountInString(s) <= maxMessage {
		return s
	}
	return string([]rune(s)[:maxMessage-1]) + "…"
}
