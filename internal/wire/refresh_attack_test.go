package wire

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Attacks on refreshing a change and its fix commits that need the real git: the log's
// record separators in a commit message, a branch named like an oid, and refreshes at the
// same time while the branch moves. The rules of the fix commits and of the diffs are
// tested in app (refresh_attack_test.go, #136).

func fileLines(r *gitfixture.Repo, rev, path string) []string {
	return strings.Split(strings.TrimSuffix(r.Git("show", rev+":"+path), "\n"), "\n")
}

func linkOIDs(th readmodel.Thread) map[string]readmodel.FixCommit {
	m := map[string]readmodel.FixCommit{}
	for _, f := range th.FixCommits {
		m[f.OID] = f
	}
	return m
}

// A commit message that holds the record separators must not put a commit that is not in
// the change's range into the log: mark_addressed would accept it, and a trailer in the
// forged record would link it.
func TestAttackForgedLogRecord(t *testing.T) {
	t.Parallel()
	r, s, c, th := setup60(t)
	mainOID := r.OID("main")
	r.Write("a.go", lines(60, with(map[int]string{50: "x"})))
	forged := "\x1e" + mainOID + "\x1f\x1f" + string(th.ID) + "\x1fforged"
	r.Commit("fix" + forged)
	var ie *app.InputError
	if _, err := s.Review.MarkAddressed(ctx, agent, string(th.ID), []string{mainOID}, ""); !errors.As(err, &ie) || ie.Field != "commits" {
		t.Errorf("a commit outside the range was taken: %v", err)
	}
	request(t, s, c)
	if l := linkOIDs(oneThread(t, s, string(th.ID))); len(l) != 0 {
		for oid := range l {
			if oid == mainOID {
				t.Errorf("the forged record linked the base commit: %+v", l)
			}
		}
	}
}

// A revision expression of 7+ hex characters that is also a branch name still has to be
// an in-range commit (the real git's rev-parse; the rest of mark_addressed's refusals are
// app's TestAttackMarkAddressedMore).
func TestAttackMarkAddressedMore(t *testing.T) {
	t.Parallel()
	r, s, _, th := setup60(t)
	r.Write("a.go", lines(60, with(map[int]string{50: "x"})))
	fix := r.Commit("fix")
	r.Git("branch", "abcdef0", "main")
	if _, err := s.Review.MarkAddressed(ctx, agent, string(th.ID), []string{"abcdef0"}, ""); err == nil {
		t.Error("a branch named like an oid took a commit outside the range")
	}
	if got, err := s.Review.MarkAddressed(ctx, agent, string(th.ID), []string{fix[:12]}, "done"); err != nil || len(oneThread(t, s, string(got.ID)).FixCommits) != 1 {
		t.Fatalf("mark the in-range commit: %v", err)
	}
}

// Two services refresh, request a review and comment at the same time while the branch
// moves. Whatever interleaving: no thread is lost, and every thread that is not outdated
// points at the text it was made on.
func TestAttackRefreshConcurrent(t *testing.T) {
	t.Parallel()
	r, s1, c, th := setup60(t)
	s2 := open(t, r.Dir)
	content := lines(60, with(nil))
	made := []string{string(th.ID)}
	var mu sync.Mutex
	for i := 0; i < 8; i++ {
		content = fmt.Sprintf("top %d\n", i) + content
		r.Write("a.go", content)
		r.Commit(fmt.Sprintf("top %d", i))
		var wg sync.WaitGroup
		start := make(chan struct{})
		run := func(f func()) {
			wg.Add(1)
			go func() { defer wg.Done(); <-start; f() }()
		}
		run(func() { s1.Review.Refresh(ctx, agent, string(c.ID)) })
		run(func() { s2.Review.Refresh(ctx, agent, string(c.ID)) })
		run(func() { s2.Review.RequestReview(ctx, agent, "", string(c.ID), "x") })
		run(func() {
			// the line of "changed 42" as the file is now
			n := 0
			for j, l := range strings.Split(content, "\n") {
				if l == "changed 42" {
					n = j + 1
				}
			}
			nt, err := s1.Review.AddComment(ctx, agent, app.CommentInput{Change: string(c.ID), Body: fmt.Sprintf("c%d", i), Path: "a.go", Line: n})
			if err == nil {
				mu.Lock()
				made = append(made, string(nt.ID))
				mu.Unlock()
			}
		})
		close(start)
		wg.Wait()
	}
	for _, s := range []*Services{s1, s2} {
		if _, err := s.Review.Refresh(ctx, agent, string(c.ID)); err != nil {
			t.Fatal(err)
		}
	}
	ths, err := s1.Query.Threads(ctx, user, string(c.ID), app.ThreadFilter{})
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]readmodel.Thread{}
	for _, x := range ths {
		have[x.ID] = x
	}
	for _, id := range made {
		x, ok := have[id]
		if !ok {
			t.Errorf("thread %s was lost", id)
			continue
		}
		a := x.Anchor
		if a == nil || a.Outdated {
			continue
		}
		if a.Current == nil {
			t.Errorf("%s: not outdated and no current position: %+v", id, a)
			continue
		}
		was := fileLines(r, a.CommitOID, string(a.Path))[a.Line-1]
		now := fileLines(r, "feat/x", string(a.Current.Path))
		if a.Current.Line < 1 || a.Current.Line > len(now) || now[a.Current.Line-1] != was {
			t.Errorf("%s: pointed at %q on %s, now at line %d of head", id, was, a.CommitOID[:7], a.Current.Line)
		}
	}
}
