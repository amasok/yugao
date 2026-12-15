package wire

import (
	"testing"
)

// The registration of one get_status outside a repository is read once (its rows look
// entries up one by one), and read again for the next get_status.
func TestMCPReposFolderBookReadOnce(t *testing.T) {
	t.Parallel()
	f := newMCPFix(t, `"acme/api", "acme/web"`)
	m := f.repos(t)
	book := allowedBook{m: m, snap: &allowedSnap{}}
	es, err := book.Load()
	if err != nil || len(es.Repos) != 2 {
		t.Fatalf("first = %+v, %v", es, err)
	}
	writeMCPConfig(t, `"acme/api"`)
	if es, err := book.Load(); err != nil || len(es.Repos) != 2 {
		t.Errorf("the same get_status read config.toml again: %+v, %v", es, err)
	}
	if _, ok := book.Lookup(es.Repos[1].Key()); !ok {
		t.Error("lookup in the same get_status")
	}
	// A later get_status (a new book) reads it again.
	if es, err := (allowedBook{m: m, snap: &allowedSnap{}}).Load(); err != nil || len(es.Repos) != 1 {
		t.Errorf("next = %+v, %v", es, err)
	}
	if es, err := (allowedBook{m: m}).Load(); err != nil || len(es.Repos) != 1 {
		t.Errorf("without snap = %+v, %v", es, err)
	}
}
