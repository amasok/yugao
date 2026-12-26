// Package fakeherdr is a herdr program for the tests (#433): the test's own binary, found as
// "herdr" in a PATH of its own, which answers what the test wrote and writes how it was
// run. The real herdr, and the user's screens in it, are never touched. NewRex is the same as
// "rex".
//
// A package that uses it calls Run in an init of the file with its TestMain.
package fakeherdr

import (
	"encoding/json"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// dirVar names the fake's folder; it is only in the environment Env makes.
const dirVar = "YUGAO_FAKE_HERDR_DIR"

// Answer is how one run ends.
type Answer struct {
	Out  string `json:"out"`
	Err  string `json:"err"`
	Code int    `json:"code"`
	Hang bool   `json:"hang"` // it does not end by itself
	Big  int    `json:"big"`  // this many bytes more are written to the standard output
}

// Call is how the fake was run.
type Call struct {
	Args  []string `json:"args"`
	Dir   string   `json:"dir"`
	Env   []string `json:"env"`   // the HERDR_ (or REX_) variables and PWD
	Stdin int      `json:"stdin"` // bytes read from the standard input
}

// Fake is one fake herdr.
type Fake struct {
	t   testing.TB
	dir string
}

// New makes a fake with no answers: every command fails with an unknown code.
func New(t testing.TB) *Fake {
	t.Helper()
	return newAs(t, "herdr")
}

// NewRex is New for a fake rex. Its commands are told without the options before them.
func NewRex(t testing.TB) *Fake {
	t.Helper()
	return newAs(t, "rex")
}

func newAs(t testing.TB, name string) *Fake {
	t.Helper()
	f := &Fake{t: t, dir: t.TempDir()}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(f.Bin(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(exe, filepath.Join(f.Bin(), name)); err != nil {
		t.Fatal(err)
	}
	return f
}

// Bin is the folder with the program, for PATH.
func (f *Fake) Bin() string { return filepath.Join(f.dir, "bin") }

// Env adds to vars what makes "herdr" this fake (PATH first in vars' own), and returns it.
func (f *Fake) Env(vars map[string]string) map[string]string {
	vars[dirVar] = f.dir
	if p := vars["PATH"]; p != "" {
		vars["PATH"] = f.Bin() + string(os.PathListSeparator) + p
	} else {
		vars["PATH"] = f.Bin()
	}
	return vars
}

// Answer makes the runs of the command (its words joined by spaces: "agent list", "agent get
// w1:p1", "pane send-text"; the longest that begins the arguments is taken) end as the
// answers say, one after another, the last from then on.
func (f *Fake) Answer(command string, answers ...Answer) {
	f.t.Helper()
	b, err := json.Marshal(answers)
	if err != nil {
		f.t.Fatal(err)
	}
	p := filepath.Join(f.dir, file(command))
	_ = os.Remove(p + ".n")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		f.t.Fatal(err)
	}
}

// Calls are the runs so far, in order.
func (f *Fake) Calls() []Call {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join(f.dir, "calls"))
	if err != nil {
		return nil
	}
	var out []Call
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var c Call
		if err := json.Unmarshal([]byte(l), &c); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

func file(command string) string {
	return "answer-" + strings.NewReplacer(" ", "-", ":", "_", "/", "_").Replace(command)
}

// Run is the fake's own run, and ends the process, when it was started as one; else nothing.
func Run() {
	dir := os.Getenv(dirVar)
	name := filepath.Base(os.Args[0])
	if dir == "" || name != "herdr" && name != "rex" {
		return
	}
	args := os.Args[1:]
	in, _ := io.ReadAll(os.Stdin)
	wd, _ := os.Getwd()
	c := Call{Args: args, Dir: wd, Stdin: len(in)}
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, strings.ToUpper(name)+"_") || strings.HasPrefix(kv, "PWD=") {
			c.Env = append(c.Env, kv)
		}
	}
	b, _ := json.Marshal(c)
	if log, err := os.OpenFile(filepath.Join(dir, "calls"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		_, _ = log.Write(append(b, '\n'))
		log.Close()
	}
	a := answer(dir, args)
	_, _ = io.WriteString(os.Stdout, a.Out)
	for n := a.Big; n > 0; n -= 1024 {
		_, _ = io.WriteString(os.Stdout, strings.Repeat("x", 1024))
	}
	_, _ = io.WriteString(os.Stderr, a.Err)
	if a.Hang {
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt)
		<-stop
	}
	os.Exit(a.Code)
}

// answer is the next answer for args.
func answer(dir string, args []string) Answer {
	for len(args) > 0 && strings.HasPrefix(args[0], "--") {
		args = args[1:]
	}
	for n := len(args); n > 0; n-- {
		p := filepath.Join(dir, file(strings.Join(args[:n], " ")))
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var as []Answer
		if json.Unmarshal(b, &as) != nil || len(as) == 0 {
			break
		}
		i := 0
		if b, err := os.ReadFile(p + ".n"); err == nil {
			i, _ = strconv.Atoi(string(b))
		}
		_ = os.WriteFile(p+".n", []byte(strconv.Itoa(i+1)), 0o600)
		return as[min(i, len(as)-1)]
	}
	return Answer{Err: `{"error":{"code":"no_answer","message":"the test gave no answer"}}`, Code: 1}
}
