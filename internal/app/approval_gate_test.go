package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The store's stage of the screens (openspec/changes/archive/2026-12-14-approval-list design.md 4.2).
func TestGatesOf(t *testing.T) {
	t.Parallel()
	synced := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	open := prSeen{synced: true, state: review.PROpen, headOID: "h", syncedAt: synced}
	mine := func(st review.State, turn review.Turn) review.Change {
		return review.Change{ID: "chg_1", Role: review.RoleMine, State: st, Turn: turn, HeadOID: "h"}
	}
	theirs := review.Change{ID: "chg_2", Role: review.RoleTheirs, State: review.StateOpen, Turn: review.TurnUser, HeadOID: "h"}
	held := opsStateOf([]outbox.Op{{ApprovalID: "apv_1", State: outbox.Held}})
	held.counted = true
	for name, tc := range map[string]struct {
		c     review.Change
		s     opsState
		pr    prSeen
		kinds []string
		errs  []error
	}{
		"publish opens":         {mine(review.StateOpen, review.TurnUser), opsState{}, prSeen{}, []string{readmodel.ScreenPublish}, []error{nil}},
		"publish agent's turn":  {mine(review.StateOpen, review.TurnAgent), opsState{}, prSeen{}, []string{readmodel.ScreenPublish}, []error{ErrAgentTurnPublish}},
		"publish sending":       {mine(review.StateOpen, review.TurnUser), opsState{blocking: true}, prSeen{}, []string{readmodel.ScreenPublish}, []error{ErrUnfinished}},
		"publish held, again":   {mine(review.StateOpen, review.TurnUser), held, prSeen{}, []string{readmodel.ScreenPublish}, []error{nil}},
		"publish other unfin.":  {mine(review.StateOpen, review.TurnUser), opsState{counted: true}, prSeen{}, []string{readmodel.ScreenPublish}, []error{ErrUnfinished}},
		"published not synced":  {mine(review.StatePublished, review.TurnUser), opsState{}, prSeen{}, []string{readmodel.ScreenRespond, readmodel.ScreenMerge}, []error{errNotRead, errNotRead}},
		"published open":        {mine(review.StatePublished, review.TurnUser), opsState{}, open, []string{readmodel.ScreenRespond, readmodel.ScreenMerge}, []error{nil, nil}},
		"published closed PR":   {mine(review.StatePublished, review.TurnUser), opsState{}, prSeen{synced: true, state: review.PRClosed}, []string{readmodel.ScreenRespond, readmodel.ScreenMerge}, []error{ErrPRNotOpen, ErrPRNotOpen}},
		"theirs open":           {theirs, opsState{}, open, []string{readmodel.ScreenReview}, []error{nil}},
		"theirs pushed":         {theirs, opsState{}, prSeen{synced: true, state: review.PROpen, headOID: "other"}, []string{readmodel.ScreenReview}, []error{ErrTheirsPushed}},
		"closed has no screens": {mine(review.StateClosed, review.TurnUser), opsState{}, open, nil, nil},
	} {
		got := gatesOf(tc.c, tc.s, tc.pr, editSeen{}, linkSeen{})
		if len(got) != len(tc.kinds) {
			t.Errorf("%s: %d gates, want %d", name, len(got), len(tc.kinds))
			continue
		}
		for i, g := range got {
			if g.kind != tc.kinds[i] || !errors.Is(g.err, tc.errs[i]) || (tc.errs[i] == nil) != (g.err == nil) {
				t.Errorf("%s: gate %d = %s %v, want %s %v", name, i, g.kind, g.err, tc.kinds[i], tc.errs[i])
			}
			if g.kind != readmodel.ScreenPublish && tc.pr.synced && !g.asOf.Equal(tc.pr.syncedAt) {
				t.Errorf("%s: as of %v", name, g.asOf)
			}
		}
	}
}

type listRepos struct{ load ApprovalListLoad }

func (r listRepos) Load(context.Context, string) (ApprovalListLoad, error) { return r.load, nil }

type candStore struct {
	c   review.ApprovalCandidates
	err error
}

func (s candStore) ApprovalCandidates(context.Context, int) (review.ApprovalCandidates, error) {
	return s.c, s.err
}

// The changes chosen (design.md 4.1): one's own on ●, ⏸, ✗ rows; another person's open
// change of the same marks. A store's error is its row only.
func TestApprovalListChooses(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	id := func(n string) string { return "chg_01J00000000000000000000" + n }
	cands := review.ApprovalCandidates{More: 3, Changes: []review.ApprovalCandidate{
		{ID: id("AA1"), Role: "mine", State: "open", Turn: "user", CreatedAt: at},                                                       // ●
		{ID: id("AA2"), Role: "mine", State: "open", Turn: "agent", CreatedAt: at},                                                      // ◆
		{ID: id("AA3"), Role: "mine", State: "open", Turn: "agent", OpsHeld: 1, LatestStates: []string{"held"}, CreatedAt: at},          // ⏸
		{ID: id("AA4"), Role: "mine", State: "open", Turn: "user", OpsPending: 1, Blocking: true, CreatedAt: at},                        // ⇡
		{ID: id("AA5"), Role: "mine", State: "published", Turn: "user", PRSynced: true, PRState: "CLOSED", CreatedAt: at},               // PR closed
		{ID: id("AA6"), Role: "theirs", State: "open", Turn: "user", PRSynced: true, PRState: "OPEN", CreatedAt: at},                    // theirs
		{ID: id("AA7"), Role: "theirs", State: "open", Turn: "agent", CreatedAt: at},                                                    // theirs, agent's
		{ID: id("AA8"), Role: "mine", State: "published", Turn: "agent", OpsFailed: 1, LatestStates: []string{"failed"}, CreatedAt: at}, // ✗
	}}
	l := NewApprovalList(readmodel.StatusFolder, listRepos{ApprovalListLoad{Entries: []ApprovalListEntry{
		{Scope: "acme/api", Store: candStore{c: cands}},
		{Scope: "acme/bad", Store: candStore{err: errors.New("/home/x/secret broke")}},
	}}}, SystemClock{})
	got, err := l.List(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, it := range got.Approvals {
		seen[it.ChangeID[len(it.ChangeID)-3:]+"/"+it.Kind] = true
	}
	want := map[string]bool{"AA1/publish_pr": true, "AA3/publish_pr": true, "AA6/review_pr": true, "AA8/respond_pr": true, "AA8/merge_pr": true}
	if len(seen) != len(want) {
		t.Errorf("listed %v, want %v", seen, want)
	}
	for k := range want {
		if !seen[k] {
			t.Errorf("%s not listed (%v)", k, seen)
		}
	}
	if len(got.Repos) != 2 || got.Repos[0].More != 3 || got.Repos[0].Approvals != len(got.Approvals) ||
		got.Repos[1].Status != readmodel.CrossUnreadable || got.Repos[1].Reason == "" {
		t.Errorf("repos = %+v", got.Repos)
	}
	for _, r := range got.Repos {
		if strings.Contains(string(r.Reason), "/home") || strings.Contains(string(r.Reason), "secret") {
			t.Errorf("reason shows the error: %q", r.Reason)
		}
	}
}
