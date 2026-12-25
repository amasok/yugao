package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The state of a group's item judged on the store (#213, design-approve.md 1 章).
func TestGroupItemState(t *testing.T) {
	t.Parallel()
	live := groupItemSeen{live: true, headSame: true, judged: true, screen: true}
	with := func(f func(*groupItemSeen)) groupItemSeen { s := live; f(&s); return s }
	for name, c := range map[string]struct {
		s    groupItemSeen
		want review.GroupItemState
	}{
		"waiting":            {live, review.GroupWaiting},
		"not judged":         {with(func(s *groupItemSeen) { s.judged, s.screen = false, false }), review.GroupWaiting},
		"excluded":           {with(func(s *groupItemSeen) { s.excluded, s.headSame = true, false }), review.GroupExcluded},
		"head moved":         {with(func(s *groupItemSeen) { s.headSame = false }), review.GroupChanged},
		"blocked":            {with(func(s *groupItemSeen) { s.why = ErrUnfinished }), review.GroupBlocked},
		"closed":             {with(func(s *groupItemSeen) { s.live = false }), review.GroupGone},
		"no screen":          {with(func(s *groupItemSeen) { s.screen = false }), review.GroupGone},
		"link approved":      {with(func(s *groupItemSeen) { s.approved, s.linkKind = true, true }), review.GroupSent},
		"approved, no ops":   {with(func(s *groupItemSeen) { s.approved = true }), review.GroupGone},
		"sending":            {with(func(s *groupItemSeen) { s.approved, s.ops, s.done = true, 2, 1 }), review.GroupSending},
		"sent":               {with(func(s *groupItemSeen) { s.approved, s.ops, s.done = true, 2, 2 }), review.GroupSent},
		"held":               {with(func(s *groupItemSeen) { s.approved, s.ops, s.held = true, 2, 1 }), review.GroupHeld},
		"failed":             {with(func(s *groupItemSeen) { s.approved, s.ops, s.failed = true, 2, 1 }), review.GroupFailed},
		"discarded":          {with(func(s *groupItemSeen) { s.approved, s.ops, s.discarded = true, 2, 2 }), review.GroupGone},
		"approved, closed":   {with(func(s *groupItemSeen) { s.approved, s.ops, s.done, s.live = true, 1, 1, false }), review.GroupSent},
		"excluded, approved": {with(func(s *groupItemSeen) { s.excluded, s.approved = true, true }), review.GroupExcluded},
	} {
		if got := groupItemState(c.s); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// The list (design-ui.md 4.1): the items in a group carry its id, label and whether it
// has a rationale; the groups are counted; one with nothing left to do is not listed;
// version 1 has the same fields added.
func TestApprovalListGroups(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	id := func(n string) string { return "chg_01J00000000000000000000" + n }
	synced := func(c review.ApprovalCandidate) review.ApprovalCandidate {
		c.PRSynced, c.PRState, c.PRHeadOID, c.PRSyncedAt = true, "OPEN", c.HeadOID, at
		return c
	}
	cands := review.ApprovalCandidates{Changes: []review.ApprovalCandidate{
		synced(review.ApprovalCandidate{ID: id("GA1"), Role: "mine", State: "published", Turn: "user", HeadOID: "h1", CreatedAt: at}),
		synced(review.ApprovalCandidate{ID: id("GA2"), Role: "mine", State: "published", Turn: "user", HeadOID: "h2new", CreatedAt: at}),
		{ID: id("GA3"), Role: "mine", State: "open", Turn: "agent", HeadOID: "h3", CreatedAt: at},
		synced(review.ApprovalCandidate{ID: id("GA4"), Role: "mine", State: "published", Turn: "user", HeadOID: "h4", CreatedAt: at}),
	}, Groups: []review.ApprovalGroupCandidate{
		{ID: "grp_aaaaaaaaaaaaaaaaaaaa", Reason: "why\x1b[31m\nsecond", CreatedBy: "agent:mcp:claude", CreatedAt: at, Items: []review.ApprovalGroupItemCandidate{
			{N: 1, ChangeID: id("GA1"), Kind: "respond_pr", Label: "req-7", HeadOID: "h1", ChangeHeadOID: "h1", ChangeState: "published", ChangeRole: "mine"},
			{N: 2, ChangeID: id("GA2"), Kind: "respond_pr", Label: "req-7", HeadOID: "h2", ChangeHeadOID: "h2new", ChangeState: "published", ChangeRole: "mine"},
			{N: 3, ChangeID: id("GA3"), Kind: "publish_pr", HeadOID: "h3", ChangeHeadOID: "h3", ChangeState: "open", ChangeRole: "mine"},
			{N: 4, ChangeID: id("GA4"), Kind: "merge_pr", HeadOID: "h4", ChangeHeadOID: "h4", ChangeState: "published", ChangeRole: "mine", Excluded: true},
			{N: 5, ChangeID: id("GA9"), Kind: "merge_pr", HeadOID: "h9", ChangeHeadOID: "h9", ChangeState: "published", ChangeRole: "mine",
				Approved: true, Ops: 2, OpsDone: 1, OpsFailed: 1},
		}},
		// Older: everything sent or gone: not listed.
		{ID: "grp_bbbbbbbbbbbbbbbbbbbb", CreatedBy: "agent:cli", CreatedAt: at.Add(-time.Hour), Items: []review.ApprovalGroupItemCandidate{
			{N: 1, ChangeID: id("GA4"), Kind: "respond_pr", HeadOID: "h4", ChangeHeadOID: "h4", ChangeState: "published", ChangeRole: "mine",
				Approved: true, Ops: 1, OpsDone: 1},
			{N: 2, ChangeID: id("GA8"), Kind: "respond_pr", HeadOID: "h8", ChangeState: "closed", ChangeRole: "mine"},
		}},
	}, GroupsMore: 2}
	l := NewApprovalList(readmodel.StatusFolder, listRepos{ApprovalListLoad{Entries: []ApprovalListEntry{
		{Scope: "acme/api", Store: candStore{c: cands}}}}}, SystemClock{})
	for _, v := range []int{1, 2} {
		got, err := l.ListAt(context.Background(), "", v, "")
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Groups) != 1 || got.GroupsMore != 2 {
			t.Fatalf("v%d: groups = %+v, more %d", v, got.Groups, got.GroupsMore)
		}
		g := got.Groups[0]
		if g.ID != "grp_aaaaaaaaaaaaaaaaaaaa" || g.Scope != "acme/api" || !g.HasRationale || g.Items != 5 || g.Waiting != 1 ||
			g.Excluded != 1 || g.Approved != 1 || g.Failed != 1 || g.Sent != 0 || g.ReasonLine != "why[31m" {
			t.Errorf("v%d: group = %+v", v, g)
		}
		items := map[string]readmodel.ApprovalItem{}
		for _, it := range got.Approvals {
			items[it.ChangeID[len(it.ChangeID)-3:]+"/"+it.Kind] = it
		}
		if it := items["GA1/respond_pr"]; it.GroupID != g.ID || it.Group != "req-7" || !it.HasRationale {
			t.Errorf("v%d: GA1 = %+v", v, it)
		}
		// The head moved: not in the group as the list tells; the other screen of GA1 neither.
		for _, k := range []string{"GA2/respond_pr", "GA1/merge_pr", "GA4/merge_pr", "GA4/respond_pr"} {
			if it, ok := items[k]; ok && it.GroupID != "" {
				t.Errorf("v%d: %s in a group: %+v", v, k, it)
			}
		}
		b, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		for _, w := range []string{`"group_id":"grp_aaaaaaaaaaaaaaaaaaaa"`, `"group":"req-7"`, `"has_rationale":true`,
			`"groups":[{"scope":"acme/api"`, `"groups_more":2`} {
			if !strings.Contains(s, w) {
				t.Errorf("v%d: no %s in %s", v, w, s)
			}
		}
		if strings.Contains(s, "why") || strings.Contains(s, "second") || strings.Contains(s, "\x1b") {
			t.Errorf("v%d: the rationale is in the list: %s", v, s)
		}
	}
	// The item states: GA3 is the agent's turn (blocked); GA9 is not among those read.
	states := map[int]review.GroupItemState{}
	gates := map[string][]gate{}
	for _, cd := range cands.Changes {
		cv, ok, err := candidateOf("", cd)
		if err != nil || !ok {
			t.Fatal(err)
		}
		gates[cd.ID] = cv.gates()
	}
	for _, it := range cands.Groups[0].Items {
		states[it.N] = listedItemState(it, gates)
	}
	want := map[int]review.GroupItemState{1: review.GroupWaiting, 2: review.GroupChanged, 3: review.GroupBlocked,
		4: review.GroupExcluded, 5: review.GroupFailed}
	for n, w := range want {
		if states[n] != w {
			t.Errorf("item %d: %s, want %s", n, states[n], w)
		}
	}
}

// An item says the group has a rationale as the group does (a rationale of spaces only is
// none, both), and a group in another writer's name gives its items none.
func TestApprovalListGroupRationaleAndWriter(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	c1, c2 := "chg_01J00000000000000000000GB1", "chg_01J00000000000000000000GB2"
	cand := func(id string) review.ApprovalCandidate {
		return review.ApprovalCandidate{ID: id, Role: "mine", State: "open", Turn: "user", HeadOID: "h", CreatedAt: at}
	}
	item := func(id string) []review.ApprovalGroupItemCandidate {
		return []review.ApprovalGroupItemCandidate{{N: 1, ChangeID: id, Kind: "publish_pr", HeadOID: "h", ChangeHeadOID: "h",
			ChangeState: "open", ChangeRole: "mine"}}
	}
	cands := review.ApprovalCandidates{Changes: []review.ApprovalCandidate{cand(c1), cand(c2)},
		Groups: []review.ApprovalGroupCandidate{
			{ID: "grp_aaaaaaaaaaaaaaaaaaaa", Reason: " \n\t ", CreatedBy: "agent:cli", CreatedAt: at, Items: item(c1)},
			{ID: "grp_bbbbbbbbbbbbbbbbbbbb", Reason: "x", CreatedBy: "user:tui", CreatedAt: at, Items: item(c2)},
		}}
	l := NewApprovalList(readmodel.StatusFolder, listRepos{ApprovalListLoad{Entries: []ApprovalListEntry{
		{Scope: "acme/api", Store: candStore{c: cands}}}}}, SystemClock{})
	got, err := l.List(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Groups) != 1 || got.Groups[0].HasRationale {
		t.Fatalf("groups = %+v", got.Groups)
	}
	for _, it := range got.Approvals {
		switch it.ChangeID {
		case c1:
			if it.GroupID != "grp_aaaaaaaaaaaaaaaaaaaa" || it.HasRationale {
				t.Errorf("c1 = %+v", it)
			}
		case c2:
			if it.GroupID != "" {
				t.Errorf("c2 in the forged group: %+v", it)
			}
		}
	}
}

// A list without groups writes no field of them (the output as it was).
func TestApprovalListWithoutGroups(t *testing.T) {
	t.Parallel()
	l := NewApprovalList(readmodel.StatusFolder, listRepos{ApprovalListLoad{Entries: []ApprovalListEntry{
		{Scope: "acme/api", Store: candStore{c: review.ApprovalCandidates{}}}}}}, SystemClock{})
	got, err := l.List(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(got)
	if strings.Contains(string(b), "group") {
		t.Errorf("%s", b)
	}
	if _, err := l.ListAt(context.Background(), "", 4, ""); err == nil || errors.Is(err, nil) {
		t.Errorf("version 4: %v", err)
	}
}
