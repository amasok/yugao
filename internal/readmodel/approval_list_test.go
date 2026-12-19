package readmodel

import (
	"encoding/json"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/review"
)

// The list of approvals' form (openspec/changes/archive/2026-12-14-approval-list design-output.md 1 章).

func listKeys(t *testing.T, v any) []string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func TestApprovalListKeys(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	it := ApprovalItemOf(ApprovalItemIn{Scope: "acme/api", ChangeID: "chg_1", Kind: ScreenRespond, Summary: "s", CreatedBy: "agent:cli",
		CreatedAt: now, WhyNot: []string{"no"}, AsOf: now})
	l := ApprovalListOf(StatusFolder, now, "", []ApprovalItem{it}, []ApprovalListRepo{{Scope: "acme/api", Status: CrossOK}}, 1)
	if got, want := listKeys(t, l), []string{"approvals", "mode", "more", "note", "read_at", "repos", "schema_version", "unscoped"}; !reflect.DeepEqual(got, want) {
		t.Errorf("list keys = %v", got)
	}
	if got, want := listKeys(t, it), []string{"as_of", "change_id", "checked_git", "created_at", "created_by", "id", "kind", "lane", "opens",
		"scope", "state", "summary", "tool", "web_path", "why_not"}; !reflect.DeepEqual(got, want) {
		t.Errorf("item keys = %v", got)
	}
	if got, want := listKeys(t, l.Repos[0]), []string{"approvals", "bare", "more", "scope", "status"}; !reflect.DeepEqual(got, want) {
		t.Errorf("repo keys = %v", got)
	}
	if it.Tool != "yugao" || it.ID != "chg_1/respond_pr" || it.State != ApprovalBlocked || it.Opens || it.CheckedGit {
		t.Errorf("item = %+v", it)
	}
	// Empty lists are [], not null.
	e := ApprovalListOf(StatusRepo, now, "", nil, nil, 0)
	b, _ := json.Marshal(e)
	if !strings.Contains(string(b), `"approvals":[]`) || !strings.Contains(string(b), `"repos":[]`) {
		t.Errorf("empty = %s", b)
	}
}

func TestWebPathRoundTrip(t *testing.T) {
	p := WebPath("acme/api", "chg_01J")
	if p != "/c/acme%2Fapi/chg_01J" {
		t.Fatalf("WebPath = %q", p)
	}
	parts := strings.Split(strings.TrimPrefix(p, "/c/"), "/")
	scope, err1 := url.PathUnescape(parts[0])
	id, err2 := url.PathUnescape(parts[1])
	if err1 != nil || err2 != nil || scope != "acme/api" || id != "chg_01J" {
		t.Errorf("back = %q %q", scope, id)
	}
	if WebPath("", "chg_1") != "" {
		t.Error("an empty scope has a path")
	}
	// A bare registration has none.
	if it := ApprovalItemOf(ApprovalItemIn{Scope: "acme/api", Bare: true, ChangeID: "chg_1", Kind: ScreenPublish}); it.WebPath != "" {
		t.Errorf("bare web_path = %q", it.WebPath)
	}
}

func TestApprovalItemOfCleansAndCuts(t *testing.T) {
	long := strings.Repeat("あ", 4096)
	it := ApprovalItemOf(ApprovalItemIn{Scope: "acme/api", ChangeID: "chg_1\x1b[2J", Kind: "evil",
		Summary: "a\x1b[31mb\nc‮" + long, CreatedBy: strings.Repeat("x", 1024),
		WhyNot: []string{"1", "2", "3", "4", "5", "6", strings.Repeat("w", 1000)}})
	if strings.ContainsAny(string(it.Summary), "\x1b\n‮") || utf8.RuneCountInString(string(it.Summary)) > 60 {
		t.Errorf("summary = %q", it.Summary)
	}
	if utf8.RuneCountInString(string(it.CreatedBy)) > 64 {
		t.Errorf("created_by = %d", utf8.RuneCountInString(string(it.CreatedBy)))
	}
	if strings.ContainsRune(it.ChangeID, 0x1b) || it.Kind != "?" {
		t.Errorf("id = %q kind = %q", it.ChangeID, it.Kind)
	}
	if len(it.WhyNot) != 5 {
		t.Errorf("why_not = %d", len(it.WhyNot))
	}
}

func TestApprovalListOfOrderAndBounds(t *testing.T) {
	t0 := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	mk := func(scope, id string, d time.Duration, open bool) ApprovalItem {
		in := ApprovalItemIn{Scope: scope, ChangeID: id, Kind: ScreenPublish, CreatedAt: t0.Add(d)}
		if !open {
			in.WhyNot = []string{"no"}
		}
		return ApprovalItemOf(in)
	}
	l := ApprovalListOf(StatusFolder, t0, "", []ApprovalItem{
		mk("b/b", "chg_3", time.Minute, true), mk("a/a", "chg_1", 0, false), mk("a/a", "chg_2", time.Minute, true),
	}, []ApprovalListRepo{{Scope: "b/b"}, {Scope: "A/a"}}, 0)
	var ids []string
	for _, it := range l.Approvals {
		ids = append(ids, it.Scope+" "+it.ChangeID)
	}
	if want := []string{"a/a chg_2", "b/b chg_3", "a/a chg_1"}; !reflect.DeepEqual(ids, want) {
		t.Errorf("order = %v", ids)
	}
	if l.Repos[0].Scope != "A/a" {
		t.Errorf("repos = %+v", l.Repos)
	}
	// 600 items: 500 kept, 100 more; the JSON within the MCP server's bound.
	var many []ApprovalItem
	for i := range 600 {
		many = append(many, ApprovalItemOf(ApprovalItemIn{Scope: "acme/api", ChangeID: "chg_" + strings.Repeat("x", 30) + string(rune('a'+i%26)),
			Kind: ScreenPublish, Summary: strings.Repeat("題", 60), CreatedBy: strings.Repeat("b", 64), CreatedAt: t0}))
	}
	l = ApprovalListOf(StatusFolder, t0, "", many, nil, 0)
	if len(l.Approvals)+l.More != 600 || len(l.Approvals) > MaxApprovalListItems || jsonSize(l) > MaxApprovalOutput {
		t.Errorf("kept %d, more %d, size %d", len(l.Approvals), l.More, jsonSize(l))
	}
}

func TestMarkOfAndNeedsYou(t *testing.T) {
	for _, tc := range []struct {
		c    review.CrossChange
		mark string
		need bool
	}{
		{review.CrossChange{State: "open", Turn: "user"}, MarkUser, true},
		{review.CrossChange{State: "open", Turn: "agent"}, MarkAgent, false},
		{review.CrossChange{State: "open", Turn: "agent", OpsHeld: 1}, MarkHeld, true},
		{review.CrossChange{State: "open", Turn: "agent", OpsFailed: 1}, MarkFailed, true},
		{review.CrossChange{State: "open", Turn: "user", OpsPending: 1}, MarkSending, false},
		{review.CrossChange{State: "published", Turn: "user", PRState: review.PRClosed}, MarkPRClosed, false},
	} {
		if got := MarkOf(tc.c); got != tc.mark || NeedsYou(got) != tc.need {
			t.Errorf("%+v: mark %q (needs %v), want %q", tc.c, got, NeedsYou(got), tc.mark)
		}
		if r := CrossRowOf("r", tc.c); r.Mark != tc.mark {
			t.Errorf("CrossRowOf mark = %q, MarkOf = %q", r.Mark, tc.mark)
		}
	}
}
