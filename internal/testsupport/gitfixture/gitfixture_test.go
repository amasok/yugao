package gitfixture

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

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
