package readmodel

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/termsafe"
)

// The artifacts' screen of approval show and their item of approval list (#387,
// openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 8 章): version 3 only.

func artifactsIn() ApprovalScreenIn {
	pv := func(name, body, by, kind string, replaces int) ArtifactPreview {
		return ArtifactPreview{ChangeID: "chg_1", Repo: "acme/api", Number: 42, Name: termsafe.TextOf(name), Type: "generic",
			Body: termsafe.TextOf(body), Replaces: replaces, ProposedBy: termsafe.TextOf(by), ProposerKind: kind}
	}
	return ApprovalScreenIn{Kind: ScreenArtifact, AsOf: approvalAt, Repo: "acme/api", PRNumber: 42, Artifacts: []ArtifactPreview{
		pv("plan", "# Plan\n", "agent:mcp:x", "agent", 0),
		pv("test-report", "# Report\nok\n", "user:tui", "user", 2),
	}}
}

// artifactOps is an approval that puts an artifact, as the store holds it.
func artifactOps(state outbox.State) []outbox.Op {
	return []outbox.Op{{Seq: 1, Kind: outbox.KindPutArtifact, ApprovalKind: outbox.ApprovalArtifact, State: state, ApprovedAt: approvalAt,
		ApprovedBy: "user:tui", Digest: strings.Repeat("a", 64),
		Artifact: &outbox.ArtifactPayload{ArtifactName: "test-report", Type: "generic", HasBefore: true, BeforeNumber: 2,
			AfterBody: "SECRET-BODY"}}}
}

func TestApprovalVersion3HasTheArtifacts(t *testing.T) {
	t.Parallel()
	a := ApprovalOf(approvalAt, mine(), []ApprovalScreenIn{respondIn(), artifactsIn()}, map[string]bool{"t_seen": true},
		artifactOps(outbox.Failed), 3)
	if a.SchemaVersion != 3 || len(a.Screens) != 2 || a.HiddenScreens != 0 {
		t.Fatalf("approval = %+v", a)
	}
	s := a.Screens[1]
	want := []string{LeftViewer, LeftPRLinkSignature, LeftArtifactOnGitHub}
	if s.Kind != "artifact_pr" || s.TUIKey != "a" || !s.Opens || !slices.Equal(s.LeftToTUI, want) || len(s.Sends) != 2 ||
		s.Repo != "acme/api" || s.PRNumber != 42 || s.CheckedOnGitHub == nil || *s.CheckedOnGitHub || s.AsOf == nil {
		t.Fatalf("screen = %+v", s)
	}
	x, y := s.Sends[0], s.Sends[1]
	if x.Op != "put_artifact" || x.Artifact == nil || x.Artifact.Name != "plan" || x.Artifact.Type != "generic" || x.Artifact.Replaces != 0 ||
		x.Text == nil || x.Text.Body != "# Plan\n" || x.Author != "agent:mcp:x" || x.AuthorKind != "agent" ||
		x.External == nil || *x.External {
		t.Errorf("the first send = %+v", x)
	}
	if y.Artifact == nil || y.Artifact.Name != "test-report" || y.Artifact.Replaces != 2 || y.AuthorKind != "user" || y.Text.Bytes != 12 {
		t.Errorf("the second send = %+v", y)
	}
	b, _ := json.Marshal(s)
	if !strings.Contains(string(b), `"artifact":{"name":"plan","type":"generic"}`) || strings.Contains(string(b), "commit") {
		t.Errorf("the screen is written %s", b)
	}
	// The record names the artifact, without its body.
	r := a.Recorded
	if r == nil || r.Kind != "artifact_pr" || r.ApprovedBy != "user:tui" || r.HiddenOps != 0 || len(r.Ops) != 1 ||
		r.Ops[0].Op != "put_artifact" || r.Ops[0].State != "failed" || r.Ops[0].Artifact == nil ||
		r.Ops[0].Artifact.Name != "test-report" || r.Ops[0].Artifact.Replaces != 2 {
		t.Fatalf("recorded = %+v", r)
	}
	if b, _ := json.Marshal(a); strings.Contains(string(b), "SECRET-BODY") {
		t.Errorf("the record has the body: %s", b)
	}
}

// Only an operation held or failed is left (no proposal): the screen opens with no send.
func TestApprovalArtifactsScreenWithoutProposal(t *testing.T) {
	t.Parallel()
	in := ApprovalScreenIn{Kind: ScreenArtifact, Repo: "acme/api", PRNumber: 42, Artifacts: []ArtifactPreview{}}
	s := ApprovalOf(approvalAt, mine(), []ApprovalScreenIn{in}, nil, nil, 3).Screens[0]
	if !s.Opens || len(s.Sends) != 0 || s.Kind != ScreenArtifact || len(s.WhyNot) != 0 {
		t.Errorf("screen = %+v", s)
	}
	// Not opening, it says why and shows nothing of the proposals.
	in = artifactsIn()
	in.WhyNot = []string{"busy"}
	s = ApprovalOf(approvalAt, mine(), []ApprovalScreenIn{in}, nil, nil, 3).Screens[0]
	if s.Opens || len(s.Sends) != 0 || len(s.WhyNot) != 1 || s.TUIKey != "a" {
		t.Errorf("screen = %+v", s)
	}
}

// Versions 1 and 2 are written as they were: no artifact_pr screen (counted in
// hidden_screens), and of a recorded approval that puts an artifact only how many
// operations it has (hidden_ops), its kind unknown.
func TestApprovalVersions1And2HideTheArtifacts(t *testing.T) {
	t.Parallel()
	for _, v := range []int{1, 2} {
		a := ApprovalOf(approvalAt, mine(), []ApprovalScreenIn{respondIn(), artifactsIn()}, map[string]bool{"t_seen": true},
			artifactOps(outbox.Held), v)
		if a.SchemaVersion != v || len(a.Screens) != 1 || a.Screens[0].Kind != ScreenRespond || a.HiddenScreens != 1 {
			t.Fatalf("v%d = %+v", v, a)
		}
		if r := a.Recorded; r == nil || r.Kind != "?" || len(r.Ops) != 0 || r.HiddenOps != 1 {
			t.Errorf("v%d recorded = %+v", v, a.Recorded)
		}
		b, _ := json.Marshal(a)
		for _, w := range []string{"artifact_pr", "put_artifact", "artifact_on_github", `"artifact"`, "test-report", "# Plan"} {
			if strings.Contains(string(b), w) {
				t.Errorf("v%d has %s: %s", v, w, b)
			}
		}
	}
	// Version 2 keeps what it had: the rewrite's screen.
	a := ApprovalOf(approvalAt, mine(), []ApprovalScreenIn{editIn(), artifactsIn()}, nil, nil, 2)
	if len(a.Screens) != 1 || a.Screens[0].Kind != ScreenEdit || a.HiddenScreens != 1 {
		t.Errorf("v2 = %+v", a)
	}
}

// The artifacts' bodies are left out to keep within the bound, as the other texts.
func TestApprovalArtifactsFit(t *testing.T) {
	t.Parallel()
	in := artifactsIn()
	big := termsafe.TextOf(strings.Repeat("x", 15<<10))
	var screens []ApprovalScreenIn
	for range 6 {
		s := ApprovalScreenIn{Kind: ScreenArtifact, Repo: "acme/api", PRNumber: 42}
		for range 10 {
			pv := in.Artifacts[0]
			pv.Body = big
			s.Artifacts = append(s.Artifacts, pv)
		}
		screens = append(screens, s)
	}
	a := ApprovalOf(approvalAt, mine(), screens, nil, nil, 3)
	if n := jsonSize(a); n > MaxApprovalOutput {
		t.Fatalf("size = %d", n)
	}
	last := a.Screens[len(a.Screens)-1].Sends
	if x := last[len(last)-1]; x.Text == nil || !x.Text.BodyOmitted || x.Artifact == nil {
		t.Errorf("the last artifact = %+v", x)
	}
}

// The list: one artifact_pr item a change in version 3; versions 1 and 2 leave it out,
// counted in hidden and not in its repository's approvals.
func TestApprovalListVersions1And2HideTheArtifacts(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	item := func(kind string) ApprovalItem {
		return ApprovalItemOf(ApprovalItemIn{Scope: "acme/api", ChangeID: "chg_1", Kind: kind, Summary: "s", CreatedBy: "agent:cli", CreatedAt: now})
	}
	art, edit, resp := item(ScreenArtifact), item(ScreenEdit), item(ScreenRespond)
	if art.Kind != "artifact_pr" || art.ID != "chg_1/artifact_pr" {
		t.Fatalf("the item = %+v", art)
	}
	items := []ApprovalItem{art, edit, resp}
	repos := []ApprovalListRepo{{Scope: "acme/api", Status: CrossOK, Approvals: 3}}
	for v, want := range map[int][]string{3: {"artifact_pr", "edit_pr", "respond_pr"}, 2: {"edit_pr", "respond_pr"}, 1: {"respond_pr"}} {
		l := ApprovalListAt(v, StatusFolder, now, "", items, repos, 0)
		var kinds []string
		for _, it := range l.Approvals {
			kinds = append(kinds, it.Kind)
		}
		slices.Sort(kinds)
		if l.SchemaVersion != v || !slices.Equal(kinds, want) || l.Hidden != 3-len(want) || l.Repos[0].Approvals != len(want) {
			t.Errorf("v%d = %v, hidden %d, the repository's %d", v, kinds, l.Hidden, l.Repos[0].Approvals)
		}
	}
	if l := ApprovalListOf(StatusFolder, now, "", items, repos, 0); l.SchemaVersion != 3 || len(l.Approvals) != 3 {
		t.Errorf("the latest = %+v", l)
	}
	// The browser's list is of the version that has no artifact_pr.
	if l := ApprovalListAt(WebSchemaVersion, StatusFolder, now, "", items, repos, 0); slices.ContainsFunc(l.Approvals,
		func(it ApprovalItem) bool { return it.Kind == ScreenArtifact }) {
		t.Errorf("the browser's list has artifact_pr: %+v", l.Approvals)
	}
}
