package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/termsafe"
)

// Sending a branch to GitHub (design.md 7 章): the push URL of a remote and whether it is
// the repository's on github.com, what a remote branch points at, a push of an approved
// commit (never forced), and the upstream of the local branch.

// The bounds of running git for these.
const (
	maxNetStdout = 4 << 20  // what git prints (ls-remote of one ref, a porcelain push)
	maxNetStderr = 64 << 10 // its error output, kept for the message
	maxMessage   = 200      // characters of git's error output in an error
	maxURL       = 2048
)

var (
	// ErrInvalid is an argument refused before git is run: a remote, branch, oid or URL
	// not of its form (one starting with '-' would be read as an option).
	ErrInvalid = errors.New("gitrepo: not of its form")
	// ErrNotTheRepository is a push URL that is not the expected repository's on
	// github.com (a fork, another host, rewritten by insteadOf).
	ErrNotTheRepository = errors.New("gitrepo: the push URL is not the repository's on github.com")
)

// RemoteError is git failing to talk to the remote (not connected, not found, no access).
// Message is git's error output, terminal-safe, on one line, at most 200 characters.
type RemoteError struct{ Message string }

func (e *RemoteError) Error() string { return "gitrepo: " + e.Message }

// PushError is a push that did not happen. Rejected: the remote answered and refused it
// (not a fast-forward: it has commits the local branch has not; or a hook of the remote
// declined it); otherwise git could not talk to it. Message is git's words, terminal-safe,
// on one line, at most 200 characters.
type PushError struct {
	Rejected bool
	Message  string
}

func (e *PushError) Error() string {
	if e.Rejected {
		return "gitrepo: the push was rejected: " + e.Message
	}
	return "gitrepo: the push failed: " + e.Message
}

// PushURL is remote's push URL (`git remote get-url --push`, which applies insteadOf and
// pushInsteadOf), when it is repository owner/name's on github.com (https or ssh; names
// compared without case). Another URL is ErrNotTheRepository, with the URL (without
// what may be a password) in the message.
func PushURL(ctx context.Context, dir, remote, owner, name string) (string, error) {
	if !validRef(remote) {
		return "", fmt.Errorf("%w: the remote %q", ErrInvalid, clip(remote))
	}
	out, _, err := netGit(ctx, dir, "remote", "get-url", "--push", "--", remote)
	if err != nil {
		return "", err
	}
	u := strings.TrimSpace(out)
	o, n, ok := GitHubRepoOf(u)
	if !ok || !strings.EqualFold(o, owner) || !strings.EqualFold(n, name) {
		return "", fmt.Errorf("%w: %s is not github.com/%s/%s", ErrNotTheRepository, clip(withoutUserinfo(u)), clip(owner), clip(name))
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

// LsRemote is the commit branch points at on the remote at url (`git ls-remote`), and
// whether the branch is there. Failing to talk to it is a *RemoteError.
func LsRemote(ctx context.Context, dir, url, branch string) (oid string, found bool, err error) {
	if !validURL(url) || !validRef(branch) {
		return "", false, fmt.Errorf("%w: the remote branch to read", ErrInvalid)
	}
	ref := "refs/heads/" + branch
	out, _, err := netGit(ctx, dir, "ls-remote", "--refs", "--", url, ref)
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
// not have refuses it. The remote already at oid is no error. The errors are *PushError
// (Rejected or not) and ErrInvalid.
func Push(ctx context.Context, dir, url, oid, branch string) error {
	if !validURL(url) || !validOID(oid) || !validRef(branch) {
		return fmt.Errorf("%w: the push", ErrInvalid)
	}
	ref := "refs/heads/" + branch
	out, errOut, err := netGit(ctx, dir, "push", "--porcelain", "--no-follow-tags", "--recurse-submodules=no", "--", url, oid+":"+ref)
	if err == nil {
		return nil
	}
	var re *RemoteError
	if !errors.As(err, &re) {
		return err
	}
	// --porcelain prints a line for each ref: "!\t<src>:<dst>\t[rejected] (non-fast-forward)".
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(line, "\t", 3)
		if len(f) == 3 && f[0] == "!" && strings.HasSuffix(f[1], ":"+ref) {
			msg := f[2]
			if hint := oneLine(errOut); hint != "" {
				msg += ": " + hint
			}
			return &PushError{Rejected: true, Message: clip(msg)}
		}
	}
	return &PushError{Message: re.Message}
}

// SetUpstream makes branch track branch of remote (branch.<branch>.remote and .merge) and
// sets remote's tracking ref of it to oid, what a push to the remote by its name does (a
// push to its URL does not).
func SetUpstream(ctx context.Context, dir, remote, branch, oid string) error {
	if !validRef(remote) || !validRef(branch) || !validOID(oid) {
		return fmt.Errorf("%w: the upstream", ErrInvalid)
	}
	for _, args := range [][]string{
		{"config", "--", "branch." + branch + ".remote", remote},
		{"config", "--", "branch." + branch + ".merge", "refs/heads/" + branch},
		{"update-ref", "-m", "yugao: push", "--", "refs/remotes/" + remote + "/" + branch, oid},
	} {
		if _, _, err := netGit(ctx, dir, args...); err != nil {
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

// withoutUserinfo is u without what is between "://" and "@" (a user and password).
func withoutUserinfo(u string) string {
	scheme, rest, ok := strings.Cut(u, "://")
	if !ok {
		return u
	}
	host, path, _ := strings.Cut(rest, "/")
	if i := strings.LastIndex(host, "@"); i >= 0 {
		host = host[i+1:]
	}
	if path != "" || strings.Contains(rest, "/") {
		return scheme + "://" + host + "/" + path
	}
	return scheme + "://" + host
}

// The environment git runs in for these: none of the variables that point git at another
// repository, config or program, no prompt for a password (nobody can answer it under the
// TUI), only https, ssh and local files as protocols, and messages in English.
var droppedEnv = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
	"GIT_COMMON_DIR", "GIT_NAMESPACE", "GIT_EXEC_PATH", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT",
	"GIT_ALLOW_PROTOCOL", "GIT_PROTOCOL_FROM_USER", "GIT_TERMINAL_PROMPT", "GIT_EDITOR", "GIT_PAGER", "LC_ALL", "LANGUAGE",
}

func netEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if slices.Contains(droppedEnv, k) || strings.HasPrefix(k, "GIT_CONFIG_KEY_") || strings.HasPrefix(k, "GIT_CONFIG_VALUE_") ||
			strings.HasPrefix(k, "GIT_TRACE") {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https:ssh:file", "LC_ALL=C")
}

// netGit runs git in dir, without a shell or stdin, in netEnv, its output capped. A
// failure is a *RemoteError with git's error output.
func netGit(ctx context.Context, dir string, args ...string) (stdout, stderr string, err error) {
	c := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	c.Env = netEnv()
	out := &capped{max: maxNetStdout}
	errOut := &capped{max: maxNetStderr}
	c.Stdout, c.Stderr = out, errOut
	c.WaitDelay = time.Second
	runErr := c.Run()
	if out.over {
		return "", "", &RemoteError{Message: fmt.Sprintf("git %s printed more than %d bytes", args[0], maxNetStdout)}
	}
	if runErr != nil {
		msg := oneLine(errOut.buf.String())
		if msg == "" {
			msg = runErr.Error()
		}
		return out.buf.String(), errOut.buf.String(), &RemoteError{Message: clip("git " + args[0] + ": " + msg)}
	}
	return out.buf.String(), errOut.buf.String(), nil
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

// clip makes s terminal-safe, folds its spaces, and cuts it to at most maxMessage
// characters, with "…" when it was cut.
func clip(s string) string {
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
