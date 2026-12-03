package gitfixture

import (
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
