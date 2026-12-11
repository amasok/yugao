package gitfixture

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

func init() {
	if err := ProcessEnv(); err != nil {
		panic(err)
	}
}

// fatalTB records Fatal and stops there (as testing's does).
type fatalTB struct {
	testing.TB
	msg string
}

type stopped struct{}

func (f *fatalTB) Helper() {}
func (f *fatalTB) Fatal(args ...any) {
	f.msg, _ = args[0].(string)
	panic(stopped{})
}

// Without ProcessEnv, Env stops the test (it no longer sets the environment with t.Setenv).
func TestEnvNeedsProcessEnv(t *testing.T) {
	processWide.Store(false)
	t.Cleanup(func() { processWide.Store(true) })
	f := &fatalTB{TB: t}
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(stopped); !ok {
					panic(r)
				}
			}
		}()
		Env(f)
	}()
	if !strings.Contains(f.msg, "ProcessEnv was not called") {
		t.Errorf("Env without ProcessEnv: Fatal %q", f.msg)
	}
}

func TestNewRepo(t *testing.T) {
	r := New(t)
	oid := r.Feature("feat/x", "a/b.txt", "x\n")
	if r.Head() != oid || r.OID("feat/x") != oid || r.OID("main") == oid {
		t.Errorf("heads: %s %s %s", r.Head(), r.OID("feat/x"), r.OID("main"))
	}
}

// A message longer than one argument may be on Linux (128 KiB) is committed whole.
func TestCommitLongMessage(t *testing.T) {
	r := New(t)
	msg := "long\n\n" + strings.Repeat("Yugao-Thread: th_0123456789abcdef\n", 6000)
	r.Commit(msg)
	if got := r.Git("log", "-1", "--format=%B"); strings.TrimRight(got, "\n") != strings.TrimRight(msg, "\n") {
		t.Errorf("message of %d bytes came back as %d bytes", len(msg), len(got))
	}
}
