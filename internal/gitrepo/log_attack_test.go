package gitrepo

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// A commit message that holds the record and field separators (\x1e, \x1f) must not make
// Log return a commit that is not in the range, or a trailer the message does not carry.
func TestAttackLogForgedRecords(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	base := r.Head()
	outside := base // a real commit that is not in base..head
	r.Branch("feat/x")
	r.Write("a", "a\n")
	fake := "\x1e" + outside + "\x1f" + strings.Repeat("c", 40) + "\x1fth_AAAAAAAAAAAAAAAAAAAAAAAAAA\x1fforged"
	bySubject := r.Commit("real" + fake)
	r.Write("b", "b\n")
	byTrailer := r.Commit("two\n\nYugao-Thread: th_x" + fake)
	repo, err := Open(ctx, osEnv, r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	cs, err := repo.Log(ctx, base, r.Head())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cs {
		if c.OID != bySubject && c.OID != byTrailer {
			t.Errorf("a forged commit is in the log: %+v", c)
		}
	}
	if len(cs) != 2 {
		t.Errorf("commits = %d", len(cs))
	}
}
