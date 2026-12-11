// Written from asagao's internal/agentask/command_unix.go (YUGAO_ added to the dropped
// environment, openspec/changes/archive/2026-12-06-ask-agent design-command.md 4 章).

//go:build unix

package agentask

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/env"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/termsafe"
)

// stderrKeep is how much of the end of the standard error is kept, stderrLines how many of
// its last lines a failure shows.
const (
	stderrKeep  = 4 << 10
	stderrLines = 20
)

// command asks by running argv (design-command.md): the text on its standard input, the
// answer on its standard output.
type command struct {
	argv    []string
	timeout time.Duration
	// env is where the command is looked for (PATH) and what its environment is made from
	// (without the tokens, see env).
	env env.Env
	// grace is how long SIGTERM is given before SIGKILL, and how long the pipes and the
	// process group are waited for once the command has ended.
	grace time.Duration
}

// NewCommand is the Asker that runs argv (no shell; argv[0] a bare name looked for in
// e's PATH, or an absolute path) for each question, giving up after timeout. The command's
// environment is e's without the tokens.
func NewCommand(argv []string, timeout time.Duration, e env.Env) Asker {
	return &command{argv: slices.Clone(argv), timeout: timeout, env: e, grace: 3 * time.Second}
}

type stopReason int

const (
	notStopped stopReason = iota
	stoppedByCaller
	stoppedByTimeout
	stoppedByFull
)

// Ask runs the command in a new session (its own process group, no controlling terminal)
// in an empty temporary folder, with the environment without the tokens (env), and
// returns once its process group has been stopped.
//
// The pipes are yugao's own (os.Pipe), not exec's copying goroutines: Wait returns as soon
// as the command (the group's leader) ends, whatever its children still hold. The group is
// then sent SIGKILL, after Wait has reaped the leader: waitid's WNOWAIT (waiting without
// reaping) is not in the standard library for every unix. A process id is not reused while
// a process group of that id is left, so the signal reaches the command's own children;
// only when the group is already empty can a new group of the same id get it (rare, and
// accepted: design-command.md, 時間と大きさ・止め方と後始末).
func (c *command) Ask(ctx context.Context, text string) (Answer, error) {
	start := time.Now()
	if len(c.argv) == 0 || c.argv[0] == "" {
		return Answer{}, i18n.Errorf(tEmptyCommand)
	}
	if err := ctx.Err(); err != nil {
		return Answer{}, i18n.Errorf(tStopped, err)
	}
	name := c.argv[0]
	shown := termsafe.String(name)
	// Not stopped through a context: Ask stops the whole process group itself (stop). A
	// name with a separator stays relative, read from cmd.Dir (the empty folder below).
	cmd, err := env.Command(context.Background(), c.env, name, c.argv[1:]...)
	if err != nil {
		return Answer{}, i18n.Errorf(tNotFound, shown)
	}
	dir, err := os.MkdirTemp("", "yugao-ask-") // 0700
	if err != nil {
		return Answer{}, err
	}
	defer os.RemoveAll(dir)

	var files []*os.File
	pipe := func() (r, w *os.File) {
		if err != nil {
			return nil, nil
		}
		if r, w, err = os.Pipe(); err == nil {
			files = append(files, r, w)
		}
		return r, w
	}
	inR, inW := pipe()
	outR, outW := pipe()
	errR, errW := pipe()
	defer func() {
		for _, f := range files {
			f.Close()
		}
	}()
	if err != nil {
		return Answer{}, err
	}

	cmd.Dir = dir
	cmd.Env = childEnv(c.env.Environ(), dir)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = inR, outW, errW
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	err = cmd.Start()
	// The child's ends are the child's: closing them here lets the reads end when it ends.
	inR.Close()
	outW.Close()
	errW.Close()
	if err != nil {
		return Answer{}, i18n.Errorf(tNotStarted, shown, termsafe.String(err.Error()))
	}
	pgid := cmd.Process.Pid

	var writer sync.WaitGroup
	writer.Go(func() {
		_, _ = io.WriteString(inW, text) // EPIPE (it did not read it all) is not a failure
		inW.Close()
	})
	out := &capped{max: MaxAnswer, full: make(chan struct{})}
	errTail := &tail{max: stderrKeep}
	var readers sync.WaitGroup
	readers.Go(func() { _, _ = io.Copy(out, outR) })
	readers.Go(func() { _, _ = io.Copy(errTail, errR) })
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()

	timer := time.NewTimer(c.timeout)
	defer timer.Stop()
	var waitErr error
	stopped := notStopped
	select {
	case waitErr = <-waited:
	case <-ctx.Done():
		stopped = stoppedByCaller
	case <-timer.C:
		stopped = stoppedByTimeout
	case <-out.full:
		stopped = stoppedByFull
	}
	if stopped != notStopped {
		waitErr = c.stop(pgid, waited)
	}
	// What the command left behind in its group goes too.
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
	inW.Close() // a write still waiting for a reader
	writer.Wait()
	c.drain(&readers, outR, errR)
	c.waitGroupGone(pgid)

	switch stopped {
	case stoppedByCaller:
		return Answer{}, i18n.Errorf(tStopped, ctx.Err())
	case stoppedByTimeout:
		return Answer{}, i18n.Errorf(tNoAnswerIn, minutes(c.timeout))
	}
	answer, truncated := clean(out.bytes())
	ans := Answer{Text: answer, Truncated: truncated || out.over(), Took: time.Since(start)}
	if stopped == stoppedByFull { // stopped by yugao: how it ended is not a failure
		return ans, nil
	}
	if waitErr != nil {
		return Answer{}, failure(shown, waitErr, errTail.bytes())
	}
	if strings.TrimSpace(ans.Text) == "" {
		return Answer{}, errEmpty
	}
	return ans, nil
}

// stop sends the process group SIGTERM, and SIGKILL after grace, and returns how the
// command (the leader) ended.
func (c *command) stop(pgid int, waited <-chan error) error {
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	t := time.NewTimer(c.grace)
	defer t.Stop()
	select {
	case err := <-waited:
		return err
	case <-t.C:
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		return <-waited
	}
}

// drain waits for the reads of the output to end (the group was sent SIGKILL: its ends
// close), at most grace: then a process that left the group still holds them, and yugao
// closes its own ends.
func (c *command) drain(readers *sync.WaitGroup, files ...*os.File) {
	done := make(chan struct{})
	go func() { readers.Wait(); close(done) }()
	select {
	case <-done:
		return
	case <-time.After(c.grace):
	}
	for _, f := range files {
		f.Close()
	}
	<-done
}

// waitGroupGone waits, at most grace, until no process of the group is left (SIGKILL is
// delivered, and the processes reaped by their new parent, a moment after it is sent).
func (c *command) waitGroupGone(pgid int) {
	deadline := time.Now().Add(c.grace)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(-pgid, 0); err != nil { // ESRCH: gone (EPERM: another's now)
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// failure is the error of a command that ended other than with 0: its status, what that
// means for sbx, and the last lines of its standard error.
func failure(name string, err error, stderr []byte) error {
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return i18n.Errorf(tFailedErr, name, termsafe.String(err.Error()))
	}
	var out error
	code := ee.ExitCode()
	if code < 0 {
		out = i18n.Errorf(tSignaled, name)
	} else {
		out = i18n.Errorf(tFailedCode, name, code)
	}
	if filepath.Base(name) == "sbx" {
		switch code {
		case 125:
			out = i18n.Errorf(tSbxNoRun, out)
		case 127:
			out = i18n.Errorf(tSbxNoCommand, out)
		}
	}
	if s, _ := clean(stderr); strings.TrimSpace(s) != "" {
		lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
		if len(lines) > stderrLines {
			lines = lines[len(lines)-stderrLines:]
		}
		out = i18n.Errorf(tWithStderr, out, strings.Join(lines, "\n"))
	}
	return out
}

// childEnv is environ without what would hand yugao's settings or secrets to the agent
// (design-command.md 4 章, 環境変数): names starting with YUGAO_, ASAGAO_, ASANA_ or OP_,
// names ending with _TOKEN, _KEY, _AUTH and the like, and SSH_AUTH_SOCK (dropEnv), except
// the agents' own logins (agentCredential); and, whatever the name, values holding a URL
// with user information (hasCredentialURL: DATABASE_URL, HTTPS_PROXY=http://u:p@proxy,
// a token in https://ghp_x@github.com, ...). Names are compared in upper case.
// PWD is dir (the command's working folder: exec does not set it when Env is given) and
// OLDPWD is left out, so that neither points the agent at the folder yugao was started in
// (the repository).
func childEnv(environ []string, dir string) []string {
	out := make([]string, 0, len(environ)+1)
	for _, kv := range environ {
		k, v, _ := strings.Cut(kv, "=")
		if !dropEnv(k) && !hasCredentialURL(v) && k != "PWD" && k != "OLDPWD" {
			out = append(out, kv)
		}
	}
	return append(out, "PWD="+dir)
}

func dropEnv(k string) bool {
	k = strings.ToUpper(k)
	for _, p := range []string{"YUGAO_", "ASAGAO_", "ASANA_", "OP_"} {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	// The ssh-agent socket: through it the agent could log in with the user's SSH keys.
	if k == "SSH_AUTH_SOCK" {
		return true
	}
	if agentCredential[k] {
		return false
	}
	// Tokens under any other name (GITHUB_PERSONAL_ACCESS_TOKEN, AWS_SESSION_TOKEN,
	// NPM_TOKEN, ...): the name ends with one of secretSuffixes, or is one of them.
	for _, s := range secretSuffixes {
		if strings.HasSuffix(k, s) || k == s[1:] {
			return true
		}
	}
	return false
}

// secretSuffixes are the endings of names that hold a token, a key or a password.
// GH_TOKEN, GITHUB_TOKEN and the enterprise ones end with _TOKEN; _KEY covers _API_KEY,
// _SECRET_KEY, _ACCESS_KEY, _PRIVATE_KEY and the like.
var secretSuffixes = []string{
	"_TOKEN", "_PAT", "_KEY", "_APIKEY", "_SECRET", "_PASSWORD", "_PASSWD", "_PASS", "_CREDENTIALS", "_AUTH",
}

// hasCredentialURL reports whether v holds a URL with user information anywhere in it: a
// password (scheme://user:pass@host..., a connection string or an authenticated proxy)
// or a user name alone, which is often a token (https://ghp_xxx@github.com). v is cut
// into runs at white space and quotes (which a URL cannot hold), and every "://" in a run
// is looked at: what follows it has user information when an "@" comes before any "/",
// "?" or "#" after it, or when its first ":" comes before the last "@" of the run and
// before any "/", "?" or "#". The "@" may then be after a "/", "?" or "#", so that a
// password written without escaping them (postgres://u:pa/ss@h) is still found.
// https://example.com/a@b and https://example.com/?u=a:b@c (the ":" and "@" are in the
// path or the query) are not; https://host:8080/a@b is (it cannot be told from
// postgres://u:pa/ss@h). A "/" escaped as JSON escapes it (a backslash before it, or
// the \u escape of it: a URL in a JSON value, https:\/\/tok@h) is read as "/" (issue
// #83), and the \u escape of "@" as "@" (issue #93). It takes time linear in len(v).
func hasCredentialURL(v string) bool {
	// JSON in JSON escapes the escape again (https:\\/\\/tok@h): read until nothing
	// changes, a few times at most (each round is linear).
	for range 4 {
		if !strings.Contains(v, `\`) {
			break
		}
		r, changed := jsonSlash(v)
		if !changed {
			break
		}
		v = r
	}
	return hasCredentialURLPlain(v)
}

// jsonSlash reads the JSON escapes of "/" as "/": a backslash then "/", or a backslash
// then "u002f" (either case); the JSON escape of "@" (a backslash then "u0040") as "@"
// (issue #93); and an escaped backslash as one, so that the next round reads what it
// escapes. A "%40" is not read: in a URL it is not the "@" that ends the user
// information, and reading it would drop values with an escaped "@" in a path or a
// query. It looks at the backslashes only (strings.IndexByte between them), so that a
// value of megabytes is read quickly.
func jsonSlash(v string) (string, bool) {
	var b strings.Builder
	done := 0 // v[:done] is in b
	for i := 0; ; {
		j := strings.IndexByte(v[i:], '\\')
		if j < 0 {
			break
		}
		j += i
		rest := v[j:]
		n, out := 0, byte('/')
		switch {
		case strings.HasPrefix(rest, "\\/"):
			n = 2
		case strings.HasPrefix(rest, "\\\\"):
			n, out = 2, '\\'
		case len(rest) >= 6 && rest[1] == 'u' && strings.EqualFold(rest[2:6], "002f"):
			n = 6
		case len(rest) >= 6 && rest[1] == 'u' && rest[2:6] == "0040": // "@" (issue #93)
			n, out = 6, '@'
		}
		if n == 0 { // another escape: kept
			i = j + 1
			continue
		}
		if done == 0 {
			b.Grow(len(v))
		}
		b.WriteString(v[done:j])
		b.WriteByte(out)
		done, i = j+n, j+n
	}
	if b.Len() == 0 && done == 0 {
		return v, false
	}
	b.WriteString(v[done:])
	return b.String(), true
}

// credRuns are v's runs between white space and quotes, as strings.FieldsFunc with
// unicode.IsSpace and the quotes would give, without a call per character: an
// environment value is up to megabytes, read at every command run.
func credRuns(v string) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		start := -1
		for i := 0; i < len(v); {
			c, w, sep := v[i], 1, false
			if c < utf8.RuneSelf {
				sep = credSepASCII[c]
			} else {
				var r rune
				r, w = utf8.DecodeRuneInString(v[i:])
				sep = unicode.IsSpace(r)
			}
			switch {
			case sep && start >= 0:
				if !yield(v[start:i]) {
					return
				}
				start = -1
			case !sep && start < 0:
				start = i
			}
			i += w
		}
		if start >= 0 {
			yield(v[start:])
		}
	}
}

// credSepASCII are the ASCII characters that end a run: white space and quotes.
var credSepASCII = func() (t [utf8.RuneSelf]bool) {
	for c := range utf8.RuneSelf {
		t[c] = unicode.IsSpace(rune(c))
	}
	for _, c := range "\"'`<>" {
		t[c] = true
	}
	return t
}()

// hasCredentialURLPlain is hasCredentialURL of v with no escapes read.
func hasCredentialURLPlain(v string) bool {
	if strings.IndexByte(v, '@') < 0 {
		return false // no user information anywhere
	}
	for run := range credRuns(v) {
		lastAt := strings.LastIndexByte(run, '@')
		if lastAt < 0 {
			continue
		}
		// From the right: colon and sep are the first ":" and the first "/", "?" or "#" at
		// or after i; a "://" ending just before i is then checked.
		colon, sep, at := -1, -1, -1
		for i := len(run) - 1; i >= 0; i-- {
			switch run[i] {
			case ':':
				colon = i
			case '/', '?', '#':
				sep = i
			case '@':
				at = i
			}
			if i < 3 || run[i-3:i] != "://" {
				continue
			}
			// a password (the "@" may be past a "/", see above)
			if colon >= 0 && colon < lastAt && (sep < 0 || colon < sep) {
				return true
			}
			// a user name alone (https://ghp_xxx@github.com): an "@" in the authority
			if at >= 0 && (sep < 0 || at < sep) {
				return true
			}
		}
	}
	return false
}

// agentCredential are the names the agents themselves log in with (Claude Code, Codex,
// Gemini CLI), and the switches of that login. They are left, or a command that logs in
// by environment could not answer.
var agentCredential = map[string]bool{
	"ANTHROPIC_API_KEY":       true,
	"ANTHROPIC_AUTH_TOKEN":    true,
	"CLAUDE_CODE_OAUTH_TOKEN": true,
	"OPENAI_API_KEY":          true,
	"GEMINI_API_KEY":          true,
	// Not secrets but switches ("1") that end with _AUTH: Claude Code through an LLM
	// gateway to Bedrock, Vertex or Foundry, with no cloud credentials of its own.
	"CLAUDE_CODE_SKIP_BEDROCK_AUTH": true,
	"CLAUDE_CODE_SKIP_VERTEX_AUTH":  true,
	"CLAUDE_CODE_SKIP_FOUNDRY_AUTH": true,
}

// capped keeps the first max+1 bytes written (one more, to know it was over), and closes
// full once it has them: the command is then stopped. What comes after is read and
// dropped, so that the command is not left blocked on a full pipe.
type capped struct {
	mu   sync.Mutex
	max  int
	buf  []byte
	full chan struct{}
	once sync.Once
}

func (c *capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if room := c.max + 1 - len(c.buf); room > 0 {
		c.buf = append(c.buf, p[:min(room, len(p))]...)
	}
	if len(c.buf) > c.max {
		c.once.Do(func() { close(c.full) })
	}
	return len(p), nil
}

func (c *capped) bytes() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.buf)
}

func (c *capped) over() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.buf) > c.max
}

// tail keeps the last max bytes written.
type tail struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = slices.Clone(t.buf[len(t.buf)-t.max:])
	}
	return len(p), nil
}

func (t *tail) bytes() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return slices.Clone(t.buf)
}
