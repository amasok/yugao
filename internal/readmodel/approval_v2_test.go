package readmodel

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// The rewrite's screen of approval show (openspec/changes/archive/2026-12-15-pr-edit design-ui.md 3 章).
func editIn() ApprovalScreenIn {
	return ApprovalScreenIn{Kind: ScreenEdit, AsOf: approvalAt, Edit: &EditPreview{ChangeID: "chg_1", Repo: "acme/api", Number: 42,
		ProposedBy: "agent:cli", ProposerKind: "agent", SetBody: true, BeforeTitle: "T", AfterTitle: "T",
		BeforeBody: termsafe.TextOf("Why"), AfterBody: termsafe.TextOf("Why\nRefs"), Markers: 1}}
}

func TestApprovalVersion2HasTheRewrite(t *testing.T) {
	a := ApprovalOf(approvalAt, mine(), []ApprovalScreenIn{respondIn(), editIn()}, map[string]bool{"t_seen": true}, nil, 2)
	if a.SchemaVersion != 2 || len(a.Screens) != 2 || a.HiddenScreens != 0 {
		t.Fatalf("approval = %+v", a)
	}
	s := a.Screens[1]
	if s.Kind != ScreenEdit || s.TUIKey != "E" || !s.Opens || !slices.Contains(s.LeftToTUI, LeftPRText) || len(s.Sends) != 1 {
		t.Fatalf("screen = %+v", s)
	}
	x := s.Sends[0]
	if x.Op != "update_pr" || x.Author != "agent:cli" || x.AuthorKind != "agent" || x.Edit == nil || !x.Edit.SetBody ||
		x.Edit.After.Body != "Why\nRefs" || x.Edit.InheritedMarkers != 1 {
		t.Errorf("send = %+v", x)
	}
	b, _ := json.Marshal(a)
	if strings.Contains(string(b), "hidden_screens") {
		t.Errorf("hidden_screens is written though 0: %s", b)
	}
}

// A proposal written by the user does not make GitHub's text the user's: the before and
// the after's fields not changed are marked GitHub's, in the screen and in the record.
func TestApprovalRewriteMarksGitHubsText(t *testing.T) {
	in := editIn()
	in.Edit.ProposedBy, in.Edit.ProposerKind = "user:tui", "user"
	a := ApprovalOf(approvalAt, mine(), []ApprovalScreenIn{in}, nil, nil, 2)
	x := a.Screens[0].Sends[0]
	if x.AuthorKind != "user" || !x.Edit.Before.TitleExternal || !x.Edit.Before.BodyExternal ||
		!x.Edit.After.TitleExternal || x.Edit.After.BodyExternal {
		t.Errorf("edit = %+v / %+v", x.Edit.Before, x.Edit.After)
	}
	ops := []outbox.Op{{Seq: 1, Kind: outbox.KindUpdatePR, ApprovalKind: outbox.ApprovalEdit, State: outbox.Held, ApprovedAt: approvalAt,
		Digest: strings.Repeat("a", 64), Edit: &outbox.EditPayload{SetTitle: true, BeforeTitle: "a", AfterTitle: "b", BeforeBody: "x", AfterBody: "x"}}}
	r := ApprovalOf(approvalAt, mine(), nil, nil, ops, 2).Recorded.Ops[0].Edit
	if !r.Before.TitleExternal || !r.Before.BodyExternal || r.After.TitleExternal || !r.After.BodyExternal {
		t.Errorf("recorded = %+v / %+v", r.Before, r.After)
	}
}

// Version 1 is written as it was: no edit_pr screen (counted in hidden_screens), the
// recorded rewrite's kind and op unknown ("?") and without its edit.
func TestApprovalVersion1HidesTheRewrite(t *testing.T) {
	ops := []outbox.Op{{Seq: 1, Kind: outbox.KindUpdatePR, ApprovalKind: outbox.ApprovalEdit, State: outbox.Held, ApprovedAt: approvalAt,
		Digest: strings.Repeat("a", 64), Edit: &outbox.EditPayload{SetBody: true, BeforeBody: "b", AfterBody: "a"}}}
	v1 := ApprovalOf(approvalAt, mine(), []ApprovalScreenIn{respondIn(), editIn()}, map[string]bool{"t_seen": true}, ops, 1)
	if v1.SchemaVersion != 1 || len(v1.Screens) != 1 || v1.Screens[0].Kind != ScreenRespond || v1.HiddenScreens != 1 {
		t.Fatalf("v1 = %+v", v1)
	}
	if r := v1.Recorded; r == nil || r.Kind != "?" || r.Ops[0].Op != "?" || r.Ops[0].Edit != nil {
		t.Errorf("v1 recorded = %+v", v1.Recorded)
	}
	b, _ := json.Marshal(v1)
	for _, w := range []string{"edit_pr", "update_pr", "pr_text", `"edit"`} {
		if strings.Contains(string(b), w) {
			t.Errorf("v1 has %s: %s", w, b)
		}
	}
	v2 := ApprovalOf(approvalAt, mine(), nil, nil, ops, 2)
	r := v2.Recorded
	if r == nil || r.Kind != "edit_pr" || r.Ops[0].Op != "update_pr" || r.Ops[0].Edit == nil || r.Ops[0].Edit.After.Body != "a" ||
		r.Ops[0].Edit.Before.Body != "b" {
		t.Errorf("v2 recorded = %+v", r)
	}
}

// The rewrite's bodies are left out to keep within the bound, as the other texts.
func TestApprovalRewriteFits(t *testing.T) {
	in := editIn()
	big := strings.Repeat("x", 15<<10)
	var screens []ApprovalScreenIn
	for range 40 {
		e := *in.Edit
		e.BeforeBody, e.AfterBody = termsafe.TextOf(big), termsafe.TextOf(big+"y")
		screens = append(screens, ApprovalScreenIn{Kind: ScreenEdit, Edit: &e})
	}
	a := ApprovalOf(approvalAt, mine(), screens, nil, nil, 2)
	if n := jsonSize(a); n > MaxApprovalOutput {
		t.Fatalf("size = %d", n)
	}
	if e := a.Screens[len(a.Screens)-1].Sends[0].Edit; e == nil || !e.After.BodyOmitted {
		t.Errorf("last rewrite = %+v", e)
	}
}

func TestCheckSchemaVersion(t *testing.T) {
	for v, ok := range map[int]bool{1: true, 2: true, 3: true, 0: false, 4: false, -1: false} {
		if (CheckSchemaVersion(v) == nil) != ok {
			t.Errorf("%d: %v", v, CheckSchemaVersion(v))
		}
	}
}

// The list of version 1 leaves the edit_pr items out, counted in hidden and not in their
// repository's approvals (design-ui.md 4 章).
func TestApprovalListVersion1HidesTheRewrite(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	edit := ApprovalItemOf(ApprovalItemIn{Scope: "acme/api", ChangeID: "chg_1", Kind: ScreenEdit, Summary: "s", CreatedBy: "agent:cli", CreatedAt: now})
	resp := ApprovalItemOf(ApprovalItemIn{Scope: "acme/api", ChangeID: "chg_1", Kind: ScreenRespond, Summary: "s", CreatedBy: "agent:cli", CreatedAt: now})
	if edit.Kind != ScreenEdit || edit.ID != "chg_1/edit_pr" {
		t.Fatalf("edit item = %+v", edit)
	}
	repos := []ApprovalListRepo{{Scope: "acme/api", Status: CrossOK, Approvals: 2}}
	v2 := ApprovalListAt(2, StatusFolder, now, "", []ApprovalItem{edit, resp}, repos, 0)
	if v2.SchemaVersion != 2 || len(v2.Approvals) != 2 || v2.Hidden != 0 || v2.Repos[0].Approvals != 2 {
		t.Errorf("v2 = %+v", v2)
	}
	v1 := ApprovalListAt(1, StatusFolder, now, "", []ApprovalItem{edit, resp}, repos, 0)
	if v1.SchemaVersion != 1 || len(v1.Approvals) != 1 || v1.Approvals[0].Kind != ScreenRespond || v1.Hidden != 1 || v1.Repos[0].Approvals != 1 {
		t.Errorf("v1 = %+v", v1)
	}
	if repos[0].Approvals != 2 {
		t.Error("the caller's repositories were changed")
	}
	b, _ := json.Marshal(v2)
	if strings.Contains(string(b), `"hidden"`) {
		t.Errorf("hidden is written though 0: %s", b)
	}
}

// One's own pull request's title and body (design.md 3.3): the body without markers, how
// many there were; nothing before the copy.
func TestPRStateWithMine(t *testing.T) {
	marker := "<!-- yugao:op=" + strings.Repeat("A", 22) + " -->"
	var p PRState
	p.WithMine(review.PRSnapshot{Title: "T", Body: "Why\n" + marker + "\n", TextRead: true, BodyCut: true})
	if !p.External || p.Title != "T" || p.Body != "Why" || p.Markers != 1 || !p.BodyTruncated {
		t.Errorf("pr = %+v", p)
	}
	var q PRState
	q.WithMine(review.PRSnapshot{Title: "T", Body: "B"})
	if q.External || q.Title != "" || q.Body != "" {
		t.Errorf("not read = %+v", q)
	}
}

func TestFromPREdit(t *testing.T) {
	body := "new"
	snap := review.PRSnapshot{Title: "T", Body: "old", TextRead: true}
	e := review.PREdit{Body: &body, SeenBody: review.TextDigest("old"), CreatedBy: "agent:cli", UpdatedAt: approvalAt}
	s := FromPREdit(e, snap)
	if s.SetTitle || s.Title != "" || !s.SetBody || s.Body != "new" || s.Author != "agent:cli" || s.AuthorKind != "agent" || s.Stale {
		t.Errorf("state = %+v", s)
	}
	snap.Body = "moved"
	if !FromPREdit(e, snap).Stale {
		t.Error("a body moved on GitHub is not stale")
	}
	b, _ := json.Marshal(s)
	if strings.Contains(string(b), `"title"`) {
		t.Errorf("a field not changed is written: %s", b)
	}
}
