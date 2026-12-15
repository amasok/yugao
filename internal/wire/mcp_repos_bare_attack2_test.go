package wire

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/gitfixture"
)

// Two seats (two worktrees of one repository) written at once, each to its own change:
// every write lands, none is lost or mixed, and no SQLITE_BUSY reaches the caller.
func TestMCPReposBareAttackTwoSeatsWriteCounts(t *testing.T) {
	t.Parallel()
	f := newBareFix(t, gitfixture.FormDotGit, true)
	w2 := f.b.AddWorktree("w2", "w2", true)
	w2.Write("b.go", "x\n")
	w2.Commit("b")
	main := f.startOn(t, "w2")
	feat := f.startOn(t, "feat/x")
	const n = 20
	var wg sync.WaitGroup
	errc := make(chan error, 4*n)
	for _, w := range []struct{ head, change string }{{"w2", main}, {"feat/x", feat}} {
		for g := range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range n / 2 {
					s, rel, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Head: w.head}, true)
					if err != nil {
						errc <- err
						return
					}
					_, err = s.Review.AddComment(ctx, agent, app.CommentInput{Change: w.change, Body: "c" + strconv.Itoa(g*100+i)})
					rel()
					if err != nil {
						errc <- err
					}
				}
			}()
		}
	}
	wg.Wait()
	close(errc)
	for err := range errc {
		t.Error(err)
	}
	for _, c := range []string{main, feat} {
		s, rel, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Change: c}, false)
		if err != nil {
			t.Fatal(err)
		}
		d, err := s.Query.Detail(ctx, user, c)
		rel()
		if err != nil {
			t.Fatal(err)
		}
		if got := d.Threads.Open; got != n {
			t.Errorf("change %s: %d threads, want %d", c, got, n)
		}
	}
}

// Another person's pull request in every bare form: G/HEAD's branch (main), else the
// first found.
func TestMCPReposBareAttackTheirsForms(t *testing.T) {
	t.Parallel()
	for name, form := range bareForms {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newBareFix(t, form, true)
			s, rel, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{PR: 7}, true)
			if err != nil {
				t.Fatal(err)
			}
			rel()
			if topOf(s) != f.b.Main.Dir {
				t.Errorf("opened %s, want main's %s", topOf(s), f.b.Main.Dir)
			}
			f.b.Git("worktree", "remove", "--force", f.b.Main.Dir)
			s, rel, err = f.m.Lookup(ctx, "acme/infra", MCPTarget{PR: 7}, true)
			if err != nil {
				t.Fatal(err)
			}
			rel()
			if topOf(s) != f.b.Feature.Dir {
				t.Errorf("opened %s, want the first found %s", topOf(s), f.b.Feature.Dir)
			}
		})
	}
}

// More worktrees than are looked at and the branch not among them: unavailable (not "no
// worktree"), once in the user's log, and nothing of it in the answer.
func TestMCPReposBareAttackWorktreesMore(t *testing.T) {
	t.Parallel()
	f := newBareFix(t, gitfixture.FormDotGit, true)
	for i := range 55 {
		f.b.Git("worktree", "add", "-q", "--detach", filepath.Join(f.b.WorktreeDir, "d"+strconv.Itoa(i)), "main")
	}
	for range 2 {
		_, _, err := f.m.Lookup(ctx, "acme/infra", MCPTarget{Head: "not-found-branch"}, true)
		if !errors.Is(err, ErrRepoUnavailable) {
			t.Fatalf("%v, want ErrRepoUnavailable", err)
		}
	}
	log := f.log.String()
	if n := strings.Count(strings.TrimSpace(log), "\n") + 1; strings.TrimSpace(log) == "" || n != 1 {
		t.Errorf("the log has %d lines: %q", n, log)
	}
	if strings.Contains(log, f.b.Dir) || strings.Contains(log, "not-found-branch") {
		t.Errorf("the log holds a path or the input: %q", log)
	}
	noBareStore(t, f.b)
}
