package gitrepo

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// A commit object is anyone's to write: whatever its committer line says, Commits lists it
// (openspec/changes/local-canvas design-review.md 1.3), with a time only when it reads.
func TestCommitsWithHostileCommitterAttack(t *testing.T) {
	t.Parallel()
	r := gitfixture.New(t)
	base := r.Head()
	tree := strings.TrimSpace(r.Git("rev-parse", "HEAD^{tree}"))
	good := time.Unix(1700000000, 0).UTC()
	for name, tc := range map[string]struct {
		committer string
		want      time.Time
	}{
		"missing":       {"", time.Time{}},
		"empty":         {"committer \n", time.Time{}},
		"no mail":       {"committer 1700000000 +0000\n", good},
		"only >":        {"committer >>>>\n", time.Time{}},
		"the future":    {"committer a <a@x> 99999999999 +0000\n", time.Time{}},
		"negative":      {"committer a <a@x> -1700000000 +0000\n", time.Time{}},
		"int64 max":     {"committer a <a@x> 9223372036854775807 +0000\n", time.Time{}},
		"past 62 bits":  {"committer a <a@x> 18446744073709551615 +0000\n", time.Time{}},
		"controls":      {"committer a\x1b[31m\x07 <a\u202e@x> 1700000000 +0000\n", good},
		"controls time": {"committer a <a@x> 17\x1b00 +0000\n", time.Time{}},
		"long name":     {"committer " + strings.Repeat("n", 200000) + " <a@x> 1700000000 +0000\n", good},
		"many fields":   {"committer a <a@x> " + strings.Repeat("1 ", 50000) + "+0000\n", time.Time{}},
		"zone of junk":  {"committer a <a@x> 1700000000 +-100\n", time.Time{}},
		"two lines":     {"committer a <a@x> bad +0000\ncommitter a <a@x> 1700000000 +0000\n", time.Time{}},
		"cr":            {"committer a <a@x> 1700000000 +0000\r\n", good},
	} {
		body := "tree " + tree + "\nparent " + base + "\nauthor a <a@x> 1700000000 +0000\n" + tc.committer + "\nsubject " + name + "\n"
		r.Write("obj", body)
		oid := strings.TrimSpace(r.Git("hash-object", "-w", "-t", "commit", "--literally", "obj"))
		repo, err := Open(ctx, osEnv, r.Dir)
		if err != nil {
			t.Fatal(err)
		}
		cs, err := repo.Commits(ctx, base, oid)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if len(cs) != 1 || !cs[0].At.Equal(tc.want) || cs[0].Subject != "subject "+name {
			t.Errorf("%s: %d commits, %+v, want at %v", name, len(cs), cs, tc.want)
		}
	}
}
