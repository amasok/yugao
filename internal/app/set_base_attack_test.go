package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on changing the base and starting layers together (openspec/changes/archive/2026-12-25-stacked-prs
// tasks 7): each state of an approval, writers who may not, rings, and writers at once.

// lowFix is a publishing fixture whose feat/x has a commit over feat/low.
func lowFix(t *testing.T) *pubFix {
	t.Helper()
	f := newPubFix(t)
	f.git.setBranch("feat/low", f.git.oid("feat/x"))
	f.git.setTracking("origin/feat/low", f.git.oid("feat/x"))
	f.git.commit("feat/x", "over low")
	return f
}

// Only an approval that is done or discarded lets the base change: each other state of its
// operations refuses it, for the user and the agents, and writes nothing.
func TestAttackSetBaseByOperationState(t *testing.T) {
	t.Parallel()
	for state, ok := range map[outbox.State]bool{
		outbox.Pending: false, outbox.Sending: false, outbox.Held: false, outbox.Failed: false,
		outbox.Done: true, outbox.Discarded: true,
	} {
		t.Run(string(state), func(t *testing.T) {
			t.Parallel()
			f := lowFix(t)
			f.approve(t)
			f.exec(t, "UPDATE outbox SET state='"+string(state)+"'")
			for _, by := range []actor.Actor{pubAgent, pubUser} {
				c, err := f.review.SetBase(context.Background(), by, f.change, "feat/low")
				if ok && (err != nil || c.BaseBranch != "feat/low") {
					t.Errorf("%s: %+v, %v", by, c, err)
				}
				if !ok && !errors.Is(err, ErrSetBaseUnfinished) {
					t.Errorf("%s: err = %v", by, err)
				}
			}
			want := "main"
			if ok {
				want = "feat/low"
			}
			if got := f.storedChange(t, f.change).BaseBranch; got != want {
				t.Errorf("base = %s, want %s", got, want)
			}
		})
	}
	// One operation of the approval done and the other not is not finished.
	f := lowFix(t)
	f.approve(t)
	f.exec(t, "UPDATE outbox SET state='done' WHERE kind='push_branch'")
	if _, err := f.review.SetBase(context.Background(), pubAgent, f.change, "feat/low"); !errors.Is(err, ErrSetBaseUnfinished) {
		t.Errorf("half sent: %v", err)
	}
}

// The browser, the extension and a writer that is none change no base and start no layers.
func TestAttackSetBaseWriters(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStackFix(t)
	before := f.change(t, f.y.ID)
	for _, by := range []actor.Actor{actor.UserWeb, actor.UserChrome, actor.UserAuto, "", "user:tui ", "user:x", "agent:mcp:", "agent:mcp:a\x1bb", "agent:CLI"} {
		if _, err := f.review.SetBase(ctx, by, string(f.y.ID), "main"); err == nil {
			t.Errorf("%q changed the base", by)
		}
		f.git.setBranch("feat/new", f.git.oid("feat/y"))
		f.git.commit("feat/new", "n")
		_, started, err := f.review.StartStack(ctx, by, StartStackInput{StartInput: StartInput{Head: "feat/new", Base: "feat/y", Title: "n"}})
		if err == nil || len(started) != 0 {
			t.Errorf("%q started a stack: %v %v", by, started, err)
		}
	}
	if got := f.change(t, f.y.ID); got.BaseBranch != before.BaseBranch || !got.UpdatedAt.Equal(before.UpdatedAt) {
		t.Errorf("written: %+v", got)
	}
}

// Another person's pull request is refused, and so is a change that has only a pull
// request's number recorded.
func TestAttackSetBaseTheirsAndNumberOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, edit := range map[string]struct {
		edit func(*review.Change)
		want error
	}{
		"theirs": {func(c *review.Change) { c.Role = review.RoleTheirs }, review.ErrTheirs},
		"number": {func(c *review.Change) { c.PRNumber = 9 }, review.ErrBasePublished},
		"node":   {func(c *review.Change) { c.PRNodeID = "PR_x" }, review.ErrBasePublished},
		"state":  {func(c *review.Change) { c.State = review.StatePublished }, review.ErrBasePublished},
	} {
		c := review.Change{State: review.StateOpen, Role: review.RoleMine}
		edit.edit(&c)
		if err := c.CheckBaseSettable(); !errors.Is(err, edit.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	f := newStackFix(t)
	f.rawExec(t, "UPDATE changes SET role='theirs' WHERE id=?", string(f.y.ID))
	for _, by := range []actor.Actor{pubAgent, pubUser} {
		if _, err := f.review.SetBase(ctx, by, string(f.y.ID), "main"); !errors.Is(err, review.ErrTheirs) {
			t.Errorf("%s: %v", by, err)
		}
	}
	if got := f.change(t, f.y.ID).BaseBranch; got != "feat/x" {
		t.Errorf("base = %s", got)
	}
}

// Siblings p, q and r, each one commit over main.
func ringFix(t *testing.T) (*stackFix, map[string]review.Change) {
	t.Helper()
	f := newStackFix(t)
	cs := map[string]review.Change{}
	for _, b := range []string{"p", "q", "r"} {
		f.branchOn(b, "main")
		cs[b] = f.start(t, b, "")
	}
	return f, cs
}

// A ring of three is not made.
func TestAttackSetBaseRingOfThree(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, cs := ringFix(t)
	for _, s := range [][2]string{{"p", "q"}, {"q", "r"}} {
		if _, err := f.review.SetBase(ctx, pubAgent, string(cs[s[0]].ID), s[1]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.review.SetBase(ctx, pubAgent, string(cs["r"].ID), "p"); err == nil {
		t.Error("p -> q -> r -> p was made")
	}
	if got := f.change(t, cs["r"].ID).BaseBranch; got != "main" {
		t.Errorf("r's base = %s", got)
	}
}

// Two opposite changes of base at once: one is made, never both.
func TestAttackSetBaseRingAtOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for range 4 {
		f, cs := ringFix(t)
		var wg sync.WaitGroup
		errs := make([]error, 2)
		start := make(chan struct{})
		for i, s := range [][2]string{{"p", "q"}, {"q", "p"}} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, errs[i] = f.review.SetBase(ctx, pubAgent, string(cs[s[0]].ID), s[1])
			}()
		}
		close(start)
		wg.Wait()
		p, q := f.change(t, cs["p"].ID).BaseBranch, f.change(t, cs["q"].ID).BaseBranch
		if p == "q" && q == "p" || (errs[0] == nil) == (errs[1] == nil) {
			t.Fatalf("p on %s, q on %s: %v, %v", p, q, errs[0], errs[1])
		}
	}
}

// meanwhile runs do once, while the base asked of is read.
type meanwhile struct {
	Git
	of   string
	do   func()
	once sync.Once
}

func (g *meanwhile) MergeBase(ctx context.Context, remote, base, head string) (string, error) {
	oid, err := g.Git.MergeBase(ctx, remote, base, head)
	if base == g.of {
		g.once.Do(g.do)
	}
	return oid, err
}

// The head moved and was read again while SetBase read the new base, which had the merge
// base the change had (nothing of its own to write): the merge base recorded in the end is
// the new base's on the new head.
func TestAttackSetBaseWhileTheHeadMoves(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStackFix(t)
	f.git.setBranch("feat/x2", f.git.oid("feat/x"))
	var moved string
	g := &meanwhile{Git: f.git, of: "feat/x2", do: func() {
		// feat/x2 takes y's new commit, so its merge base with the new head is another.
		moved = f.git.commit("feat/y", "y 2")
		f.git.setBranch("feat/x2", moved)
		f.git.commit("feat/y", "y 3")
		f.refreshOf(t, f.y.ID)
	}}
	rv, _ := New(testStore{f.st}, g, f.clock, fakeLinks{})
	if _, err := rv.SetBase(ctx, pubAgent, string(f.y.ID), "feat/x2"); err != nil {
		t.Fatal(err)
	}
	got := f.change(t, f.y.ID)
	if got.BaseBranch != "feat/x2" || got.HeadOID != f.git.oid("feat/y") || got.BaseOID != moved {
		t.Errorf("base %s at %s, head %s; want at %s, head %s", got.BaseBranch, got.BaseOID, got.HeadOID, moved, f.git.oid("feat/y"))
	}
}

// Another SetBase made while this one read git: this one reads again and wins whole.
func TestAttackSetBaseWhileAnotherSets(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStackFix(t)
	f.git.setBranch("feat/x2", f.git.oid("feat/x"))
	g := &meanwhile{Git: f.git, of: "feat/x2", do: func() {
		if _, err := f.review.SetBase(ctx, pubUser, string(f.y.ID), "main"); err != nil {
			t.Error(err)
		}
	}}
	rv, _ := New(testStore{f.st}, g, f.clock, fakeLinks{})
	if _, err := rv.SetBase(ctx, pubAgent, string(f.y.ID), "feat/x2"); err != nil {
		t.Fatal(err)
	}
	got := f.change(t, f.y.ID)
	if got.BaseBranch != "feat/x2" || got.BaseOID != f.git.oid("feat/x") || got.UnderOID != "" {
		t.Errorf("%+v", got)
	}
}

// The lower layer's head read before the base was changed is not written after it.
func TestAttackStaleUnderAfterSetBase(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStackFix(t)
	old := f.change(t, f.y.ID)
	if _, err := f.review.SetBase(ctx, pubAgent, string(f.y.ID), "main"); err != nil {
		t.Fatal(err)
	}
	if got := f.change(t, f.y.ID); got.UnderOID != "" || got.UnderRewritten {
		t.Errorf("on main the lower layer stays: %q %v", got.UnderOID, got.UnderRewritten)
	}
	f.review.writeUnder(ctx, underPlanned{under: f.git.oid("feat/x"), set: true}, old)
	if got := f.change(t, f.y.ID); got.UnderOID != "" {
		t.Errorf("the lower layer before was written: %q", got.UnderOID)
	}
}

// A SetBase and an approval of a screen opened before, at once: one of the two is made.
func TestAttackSetBaseAndApproveAtOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for range 4 {
		f := lowFix(t)
		in := pubApproveInput(f.prepare(t))
		var wg sync.WaitGroup
		var setErr, apvErr error
		start := make(chan struct{})
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, setErr = f.review.SetBase(ctx, pubAgent, f.change, "feat/low")
		}()
		go func() {
			defer wg.Done()
			<-start
			_, apvErr = f.publish.Approve(ctx, pubUser, in)
		}()
		close(start)
		wg.Wait()
		if (setErr == nil) == (apvErr == nil) {
			t.Fatalf("set %v, approve %v", setErr, apvErr)
		}
		want := "main"
		if setErr == nil {
			want = "feat/low"
		}
		if got := f.storedChange(t, f.change).BaseBranch; got != want {
			t.Fatalf("base = %s, want %s (set %v, approve %v)", got, want, setErr, apvErr)
		}
	}
}

// What was started before a failure is passed over when asked again, and two asking at
// once make each layer once.
func TestAttackStartStackAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStackFix(t)
	f.branchOn("feat/a", "feat/y")
	f.branchOn("feat/b", "feat/a")
	bad := StartStackInput{StartInput: StartInput{Head: "feat/b", Base: "feat/a", Title: ""},
		Lower: []StartInput{{Head: "feat/a", Base: "feat/y", Title: "a"}}}
	if _, started, err := f.review.StartStack(ctx, pubUser, bad); err == nil || strings.Join(started, ",") != "feat/a" {
		t.Fatalf("started %v, %v", started, err)
	}
	good := bad
	good.Title = "b"
	c, started, err := f.review.StartStack(ctx, pubUser, good)
	if err != nil || len(started) != 0 || c.HeadBranch != "feat/b" {
		t.Fatalf("again: %v %v %+v", started, err, c)
	}

	f = newStackFix(t)
	f.branchOn("feat/a", "feat/y")
	f.branchOn("feat/b", "feat/a")
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			var ex *ExistsError
			if _, _, err := f.review.StartStack(ctx, pubUser, good); err != nil && !errors.As(err, &ex) {
				t.Error(err)
			}
		}()
	}
	close(start)
	wg.Wait()
	heads := map[string]int{}
	for _, e := range f.entries(t) {
		heads[e.Node.Head]++
	}
	if heads["feat/a"] != 1 || heads["feat/b"] != 1 {
		t.Errorf("in the store: %v", heads)
	}
}

// Two branches at one commit are both told, neither as what the other sits on; a layer git
// cannot list is an error of the reading, not of the start.
func TestAttackBaseCandidatesAtOneCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStackFix(t)
	f.git.setBranch("feat/y-copy", f.git.oid("feat/y"))
	f.git.worktrees = map[string]bool{"feat/y-copy": true}
	f.branchOn("feat/top", "feat/y")
	b, err := PlannedBases(ctx, f.git, "feat/top", f.entries(t))
	if err != nil {
		t.Fatal(err)
	}
	if got := near(b); got != "feat/y 1, feat/y-copy 1, feat/x 2" {
		t.Errorf("candidates: %s", got)
	}
	cp, _ := b.Of("feat/y-copy")
	y, _ := b.Of("feat/y")
	if cp.Under != "feat/x" || y.Under != "feat/x" {
		t.Errorf("under: copy %s, y %s", cp.Under, y.Under)
	}
	if below := b.Below("feat/y-copy"); len(below) != 1 {
		t.Errorf("together with the copy: %+v", below)
	}
	f.git.tipsErr = errors.New("no refs")
	if _, err := PlannedBases(ctx, f.git, "feat/top", nil); err == nil {
		t.Error("no error")
	}
}

// What GitHub and commits say of a layer is shown without control or direction characters.
func TestAttackBaseCandidatesHostileText(t *testing.T) {
	t.Parallel()
	f := newStackFix(t)
	f.branchOn("feat/top", "feat/y")
	f.git.commit("feat/top", "t\x1b[2J\u202e")
	entries := []readmodel.StackEntry{{Title: "x\x1b]0;a\a\u202e", PRState: review.PROpen,
		Node: review.StackNode{Head: "feat/y", Base: "b\x1b[31m\u202e", Number: 1}}}
	b, err := PlannedBases(context.Background(), f.git, "feat/top", entries)
	if err != nil {
		t.Fatal(err)
	}
	all := b.Head.String() + b.Title.String()
	for _, c := range b.List {
		all += c.Branch.String() + c.Title.String() + c.Under.String()
	}
	if strings.ContainsAny(all, "\x1b\a\u202e") {
		t.Errorf("raw: %q", all)
	}
}
