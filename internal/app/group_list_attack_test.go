package app

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The list of approvals with groups, pushed at (#213, 1a.4・1a.5).

func attackCands(at time.Time, groups []review.ApprovalGroupCandidate, more int64) review.ApprovalCandidates {
	id := func(n string) string { return "chg_01J00000000000000000000" + n }
	synced := func(c review.ApprovalCandidate) review.ApprovalCandidate {
		c.PRSynced, c.PRState, c.PRHeadOID, c.PRSyncedAt = true, "OPEN", c.HeadOID, at
		return c
	}
	return review.ApprovalCandidates{Changes: []review.ApprovalCandidate{
		synced(review.ApprovalCandidate{ID: id("GB1"), Role: "mine", State: "published", Turn: "user", HeadOID: "h1", CreatedAt: at}),
		synced(review.ApprovalCandidate{ID: id("GB2"), Role: "mine", State: "published", Turn: "user", HeadOID: "h2", CreatedAt: at}),
	}, Groups: groups, GroupsMore: more}
}

func attackItem(n int, change, kind, head string) review.ApprovalGroupItemCandidate {
	return review.ApprovalGroupItemCandidate{N: n, ChangeID: "chg_01J00000000000000000000" + change, Kind: kind, HeadOID: head,
		ChangeHeadOID: head, ChangeState: "published", ChangeRole: "mine"}
}

func listAt(t *testing.T, c review.ApprovalCandidates, v int) readmodel.ApprovalList {
	t.Helper()
	l := NewApprovalList(readmodel.StatusFolder, listRepos{ApprovalListLoad{Entries: []ApprovalListEntry{
		{Scope: "acme/api", Store: candStore{c: c}}}}}, SystemClock{})
	got, err := l.ListAt(context.Background(), "", v, "")
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// Groups only add fields: with them taken away the JSON is the one of a list without them,
// in version 1 and 2 alike.
func TestAttackListGroupsOnlyAddFields(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	g := []review.ApprovalGroupCandidate{{ID: "grp_aaaaaaaaaaaaaaaaaaaa", Reason: "why", CreatedBy: "agent:cli", CreatedAt: at,
		Items: []review.ApprovalGroupItemCandidate{attackItem(1, "GB1", "respond_pr", "h1"), attackItem(2, "GB2", "merge_pr", "h2")}}}
	for _, v := range []int{1, 2} {
		with, without := listAt(t, attackCands(at, g, 4), v), listAt(t, attackCands(at, nil, 0), v)
		a, _ := json.Marshal(with)
		b, _ := json.Marshal(without)
		var ma, mb map[string]any
		if err := json.Unmarshal(a, &ma); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &mb); err != nil {
			t.Fatal(err)
		}
		if _, ok := ma["groups"]; !ok || ma["groups_more"] != float64(4) {
			t.Errorf("v%d: no groups: %s", v, a)
		}
		for _, k := range []string{"groups", "groups_more"} {
			if _, ok := mb[k]; ok {
				t.Errorf("v%d: %s in a list without groups: %s", v, k, b)
			}
			delete(ma, k)
		}
		delete(ma, "read_at")
		delete(mb, "read_at")
		for _, m := range []map[string]any{ma, mb} {
			for _, it := range m["approvals"].([]any) {
				for _, k := range []string{"group_id", "group", "has_rationale"} {
					delete(it.(map[string]any), k)
				}
			}
		}
		if !reflect.DeepEqual(ma, mb) {
			t.Errorf("v%d: more than the fields of groups differ:\n%s\n%s", v, a, b)
		}
		if with.SchemaVersion != v {
			t.Errorf("v%d: schema_version %d", v, with.SchemaVersion)
		}
	}
}

// A group is listed only when it has something still shown; the count of groups is of the
// listed ones, and a group not of its form is left out.
func TestAttackListGroupCounts(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	done := attackItem(1, "GB1", "respond_pr", "h1")
	done.Approved, done.Ops, done.OpsDone = true, 1, 1
	excl := attackItem(1, "GB1", "respond_pr", "h1")
	excl.Excluded = true
	gone := attackItem(1, "GB9", "respond_pr", "h9")
	gone.ChangeState = "closed"
	g := func(id string, items ...review.ApprovalGroupItemCandidate) review.ApprovalGroupCandidate {
		return review.ApprovalGroupCandidate{ID: id, CreatedBy: "agent:cli", CreatedAt: at, Items: items}
	}
	got := listAt(t, attackCands(at, []review.ApprovalGroupCandidate{
		g("grp_aaaaaaaaaaaaaaaaaaaa", attackItem(1, "GB1", "respond_pr", "h1")), // listed
		g("grp_bbbbbbbbbbbbbbbbbbbb", done),                                     // all sent
		g("grp_cccccccccccccccccccc", excl),                                     // all excluded
		g("grp_dddddddddddddddddddd", gone),                                     // all gone
		g("grp_eeeeeeeeeeeeeeeeeeee"),                                           // no item
		g("GRP_ffffffffffffffffffff", attackItem(1, "GB1", "respond_pr", "h1")), // bad id
		g("", attackItem(1, "GB1", "respond_pr", "h1")),
		g("grp_gggggggggggggggggggg", excl, func() review.ApprovalGroupItemCandidate {
			i := attackItem(2, "GB2", "merge_pr", "moved")
			i.ChangeHeadOID = "h2"
			return i
		}()), // one changed: listed
	}, 0), 2)
	if len(got.Groups) != 2 {
		t.Fatalf("groups = %+v", got.Groups)
	}
	for _, g := range got.Groups {
		if g.ID != "grp_aaaaaaaaaaaaaaaaaaaa" && g.ID != "grp_gggggggggggggggggggg" {
			t.Errorf("listed %s", g.ID)
		}
	}
	// A negative count of more is none.
	if got := listAt(t, attackCands(at, nil, -5), 2); got.GroupsMore != 0 {
		t.Errorf("more = %d", got.GroupsMore)
	}
}

// The item's group: the newest group of a screen, and an item that is excluded, approved or
// moved is in none.
func TestAttackListItemGroups(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	moved := attackItem(2, "GB2", "respond_pr", "old")
	moved.ChangeHeadOID = "h2"
	newer := attackItem(1, "GB1", "respond_pr", "h1")
	newer.Label = "new"
	older := attackItem(1, "GB1", "respond_pr", "h1")
	older.Label = "old"
	got := listAt(t, attackCands(at, []review.ApprovalGroupCandidate{
		{ID: "grp_aaaaaaaaaaaaaaaaaaaa", Reason: "r", CreatedBy: "agent:cli", CreatedAt: at, Items: []review.ApprovalGroupItemCandidate{newer, moved}},
		{ID: "grp_bbbbbbbbbbbbbbbbbbbb", Reason: "", CreatedBy: "agent:cli", CreatedAt: at.Add(-time.Hour), Items: []review.ApprovalGroupItemCandidate{older}},
	}, 0), 2)
	for _, it := range got.Approvals {
		switch it.ChangeID[len(it.ChangeID)-3:] + "/" + it.Kind {
		case "GB1/respond_pr":
			if it.GroupID != "grp_aaaaaaaaaaaaaaaaaaaa" || it.Group != "new" || !it.HasRationale {
				t.Errorf("GB1 respond = %+v", it)
			}
		case "GB2/respond_pr":
			if it.GroupID != "" || it.Group != "" || it.HasRationale {
				t.Errorf("GB2 respond moved: %+v", it)
			}
		default:
			if it.GroupID != "" {
				t.Errorf("%s in a group: %+v", it.Kind, it)
			}
		}
	}
	b, _ := json.Marshal(got)
	if strings.Contains(string(b), "grp_bbbbbbbbbbbbbbbbbbbb\",\"label") || strings.Contains(string(b), `"group":"old"`) {
		t.Errorf("the older group is told: %s", b)
	}
}

// has_rationale agrees between the group and its screens, and the rationale itself is in
// no field of the JSON.
func TestAttackListRationale(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		reason string
		want   bool
	}{
		"none": {"", false},
		"text": {"why", true},
	} {
		got := listAt(t, attackCands(at, []review.ApprovalGroupCandidate{
			{ID: "grp_aaaaaaaaaaaaaaaaaaaa", Reason: c.reason, CreatedBy: "agent:cli", CreatedAt: at,
				Items: []review.ApprovalGroupItemCandidate{attackItem(1, "GB1", "respond_pr", "h1")}}}, 0), 2)
		if len(got.Groups) != 1 {
			t.Errorf("%s: groups = %+v", name, got.Groups)
			continue
		}
		var itemHas bool
		for _, it := range got.Approvals {
			if it.GroupID != "" {
				itemHas = it.HasRationale
			}
		}
		if got.Groups[0].HasRationale != itemHas {
			t.Errorf("%s: group has_rationale %v, its screen %v", name, got.Groups[0].HasRationale, itemHas)
		}
		if got.Groups[0].HasRationale != c.want {
			t.Errorf("%s: has_rationale = %v", name, got.Groups[0].HasRationale)
		}
		b, _ := json.Marshal(got)
		if strings.Contains(string(b), "why") {
			t.Errorf("%s: the rationale is in the JSON: %s", name, b)
		}
	}
}

// What an agent writes in the group's writer or a screen's label does not break the list:
// the writer is cut and safe, a label not of its form is dropped.
func TestAttackListHostileValues(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	it := attackItem(1, "GB1", "respond_pr", "h1")
	it.Label = "a\x1b[2Jb"
	got := listAt(t, attackCands(at, []review.ApprovalGroupCandidate{
		{ID: "grp_aaaaaaaaaaaaaaaaaaaa", Reason: "r", CreatedBy: "agent:\x1b[2J‮" + strings.Repeat("x", 500), CreatedAt: at,
			Items: []review.ApprovalGroupItemCandidate{it}}}, 0), 2)
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if strings.Contains(s, "\x1b") || strings.Contains(s, `\u001b`) || strings.Contains(s, "‮") || strings.Contains(s, `‮`) ||
		strings.Contains(s, strings.Repeat("x", 100)) {
		t.Errorf("hostile values in the list: %s", s)
	}
	// A writer of a form not an agent's is left out, or shown safe and cut: never raw.
	if len(got.Groups) > 1 || len(got.Groups) == 1 && got.Groups[0].CreatedBy.String() == "" {
		t.Errorf("groups = %+v", got.Groups)
	}
	for _, i := range got.Approvals {
		if i.Group != "" {
			t.Errorf("a label not of its form: %+v", i)
		}
	}
}

// Groups of many repositories do not push the list past the bound of its output.
func TestAttackListGroupsOfManyRepos(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	var entries []ApprovalListEntry
	for r := 0; r < 20; r++ {
		var gs []review.ApprovalGroupCandidate
		for i := 0; i < review.MaxLiveGroups; i++ {
			gs = append(gs, review.ApprovalGroupCandidate{ID: fmt.Sprintf("grp_%020d", 0), CreatedBy: "agent:mcp:" + strings.Repeat("c", 100),
				CreatedAt: at.Add(time.Duration(i) * time.Second), Items: []review.ApprovalGroupItemCandidate{attackItem(1, "GB1", "respond_pr", "h1")}})
			gs[i].ID = "grp_" + strings.Repeat(string(rune('a'+i%26)), 10) + strings.Repeat(string(rune('a'+i/26)), 10)
		}
		entries = append(entries, ApprovalListEntry{Scope: fmt.Sprintf("acme/%s%02d", strings.Repeat("r", 60), r),
			Store: candStore{c: attackCands(at, gs, 0)}})
	}
	l := NewApprovalList(readmodel.StatusFolder, listRepos{ApprovalListLoad{Entries: entries}}, SystemClock{})
	got, err := l.ListAt(context.Background(), "", 2, "")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(got)
	if len(b) > readmodel.MaxApprovalOutput {
		t.Errorf("%d bytes with %d groups: past %d", len(b), len(got.Groups), readmodel.MaxApprovalOutput)
	}
}
