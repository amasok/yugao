package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// The merge's guard for a base that is another pull request's branch
// (openspec/changes/stacked-prs design-local.md 2 章, tasks 6.4・6.6), on mergeable's pull
// request #1 of feat/x into main.

// stackedMergeable is mergeable with the repository's default branch another one (trunk),
// so that the base main is a branch GitHub is asked of.
func stackedMergeable(t *testing.T) *sendFix {
	t.Helper()
	f := mergeable(t)
	f.git.defaultBranch = "trunk"
	return f
}

func (f *sendFix) headPullsOf(branch string, got review.HeadPulls) {
	f.remote.mu.Lock()
	defer f.remote.mu.Unlock()
	if f.remote.headPulls == nil {
		f.remote.headPulls = map[string]review.HeadPulls{}
	}
	f.remote.headPulls[branch] = got
}

func (f *sendFix) asked(name string) int {
	f.remote.mu.Lock()
	defer f.remote.mu.Unlock()
	return f.remote.calls[name]
}

// A pull request into the default branch merges as before, and GitHub is not asked whose
// branch the base is; nor is it refused when the answer would refuse it.
func TestMergeGuardNotAskedOfTheDefaultBranch(t *testing.T) {
	t.Parallel()
	f := mergeable(t)
	f.headPullsOf("main", review.HeadPulls{Pulls: []review.HeadPull{{Number: 9}}})
	f.remote.headPullsErr = errors.New("must not be asked")
	pv := f.prepareMerge(t)
	if pv.Base != "main" || f.asked("HeadPulls") != 0 {
		t.Fatalf("base %q, asked %d times", pv.Base, f.asked("HeadPulls"))
	}
	if _, err := f.publish.ApproveMerge(context.Background(), pubUser, pv); err != nil {
		t.Fatal(err)
	}
	if res := f.send(t); len(res.Merged) != 1 {
		t.Errorf("not merged: %+v", res)
	}
}

// A base that is no pull request's branch (asked once), and one whose only pull request
// is this one: merged as before.
func TestMergeGuardLetsAnOrdinaryBaseThrough(t *testing.T) {
	t.Parallel()
	f := stackedMergeable(t)
	if pv := f.prepareMerge(t); pv.Base != "main" || f.asked("HeadPulls") != 1 {
		t.Fatalf("base %q, asked %d times", pv.Base, f.asked("HeadPulls"))
	}
	f.headPullsOf("main", review.HeadPulls{Pulls: []review.HeadPull{{Number: 1}}, BranchOID: strings.Repeat("a", 40)})
	pv := f.prepareMerge(t)
	if _, err := f.publish.ApproveMerge(context.Background(), pubUser, pv); err != nil {
		t.Fatal(err)
	}
	if res := f.send(t); len(res.Merged) != 1 {
		t.Errorf("not merged: %+v", res)
	}
}

// The layer under it is open: refused with its number, and the words say it can be merged
// on GitHub. Nothing is sent.
func TestMergeGuardLowerOpen(t *testing.T) {
	t.Parallel()
	f := stackedMergeable(t)
	oid := strings.Repeat("a", 40)
	// (A merged one of the same branch, older, does not hide the open one.)
	f.headPullsOf("main", review.HeadPulls{BranchOID: oid, Pulls: []review.HeadPull{{Number: 7}, {Number: 3, Merged: true, HeadOID: oid}}})
	_, err := f.publish.PrepareMerge(context.Background(), pubUser, f.change)
	if !errors.Is(err, ErrMergeLowerOpen) || errors.Is(err, ErrMergeBaseMerged) {
		t.Fatalf("prepare merge = %v, want the lower layer open", err)
	}
	for l, want := range map[i18n.Lang][]string{i18n.Ja: {"#7", "main", "GitHub で merge できます"}, i18n.En: {"#7", "main", "merge it on GitHub"}} {
		msg := i18n.Message(l, err)
		for _, w := range want {
			if !strings.Contains(msg, w) {
				t.Errorf("%v: %q does not say %q", l, msg, w)
			}
		}
	}
	f.noMerge(t)
	// A layer of a GitHub stack: yugao cannot merge it yet, said so.
	f.hub.edit(1, func(p *hubPR) { p.stack = review.StackRef{Number: 900, Position: 2, Size: 2} })
	_, err = f.publish.PrepareMerge(context.Background(), pubUser, f.change)
	if msg := i18n.Message(i18n.Ja, err); !errors.Is(err, ErrMergeLowerOpen) || !strings.Contains(msg, "GitHub の stack") || !strings.Contains(msg, "GitHub で merge してください") {
		t.Errorf("a GitHub stack: %v (%q)", err, msg)
	}
}

// The layer under it was merged and its branch is where it was merged: the base was not
// changed yet, refused. Once the branch moved on (an integration branch merged before and
// still used), or was deleted, it is let through.
func TestMergeGuardBaseMerged(t *testing.T) {
	t.Parallel()
	f := stackedMergeable(t)
	at, later := strings.Repeat("a", 40), strings.Repeat("b", 40)
	f.headPullsOf("main", review.HeadPulls{BranchOID: at, Pulls: []review.HeadPull{{Number: 7, Merged: true, HeadOID: at}, {Number: 3, Merged: true, HeadOID: later}}})
	_, err := f.publish.PrepareMerge(context.Background(), pubUser, f.change)
	if !errors.Is(err, ErrMergeBaseMerged) || errors.Is(err, ErrMergeLowerOpen) {
		t.Fatalf("prepare merge = %v, want the base merged", err)
	}
	if msg := i18n.Message(i18n.Ja, err); !strings.Contains(msg, "#7") || !strings.Contains(msg, "GitHub で base を変えて") || !strings.Contains(msg, "GitHub で merge できます") {
		t.Errorf("%q", msg)
	}
	f.noMerge(t)
	for name, got := range map[string]review.HeadPulls{
		"moved on":             {BranchOID: later, Pulls: []review.HeadPull{{Number: 7, Merged: true, HeadOID: at}}},
		"only an older one at": {BranchOID: at, Pulls: []review.HeadPull{{Number: 7, Merged: true, HeadOID: later}, {Number: 3, Merged: true, HeadOID: at}}},
		"the branch is gone":   {Pulls: []review.HeadPull{{Number: 7, Merged: true, HeadOID: at}}},
		"no head known":        {BranchOID: at, Pulls: []review.HeadPull{{Number: 7, Merged: true}}},
	} {
		f.headPullsOf("main", got)
		if _, err := f.publish.PrepareMerge(context.Background(), pubUser, f.change); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// GitHub cannot be asked: the merge screen does not open (it is not let through unasked).
func TestMergeGuardCannotAsk(t *testing.T) {
	t.Parallel()
	f := stackedMergeable(t)
	boom := errors.New("offline")
	f.remote.headPullsErr = boom
	if _, err := f.publish.PrepareMerge(context.Background(), pubUser, f.change); !errors.Is(err, boom) {
		t.Fatalf("prepare merge = %v", err)
	}
	f.noMerge(t)
}
