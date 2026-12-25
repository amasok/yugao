//go:build !windows

package store

import (
	"strings"
	"testing"
	"time"
)

// The operations that put an artifact (artifact_pr, #387, openspec/changes/archive/2026-12-25-pr-artifacts
// design-write.md 4・8 章) in the candidates of approval list and in the cross-repository
// summary: apart from the other approvals'.

const artOpIn = `INSERT INTO outbox (id, change_id, approval_id, approval_kind, seq, kind, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, created_at, updated_at) VALUES `

func TestApprovalCandidatesKeepArtifactsApart(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	now := time.Now().UTC()
	at := func(d time.Duration) string { return fmtTime(now.Add(d)) }
	rawExec(t, c,
		`INSERT OR REPLACE INTO repo_meta (id, owner, name, remote, updated_at) VALUES (1, 'acme', 'api', 'origin', 'x')`,
		change+`('`+apC1+`','mine','main','feat/a','o','o','h1','agent',1,'published','A','agent:cli','`+at(-3*time.Hour)+`','`+at(0)+`')`,
		change+`('`+apC2+`','mine','main','feat/b','o','o','h2','agent',1,'published','B','agent:cli','`+at(-2*time.Hour)+`','`+at(0)+`')`,
		change+`('`+apC3+`','mine','main','feat/c','o','o','h3','agent',1,'published','C','agent:cli','`+at(-time.Hour)+`','`+at(0)+`')`,
		// c1: a reply done, then an artifact failed and another held (the newest approvals),
		// with two proposals.
		artOpIn+`
  ('o1','`+apC1+`','a1','respond_pr',1,'reply_thread','{}','d','user:tui','x','U','me','done','1','1'),
  ('o2','`+apC1+`','a2','artifact_pr',1,'put_artifact','{}','d','user:tui','x','U','me','failed','2','2'),
  ('o3','`+apC1+`','a3','artifact_pr',1,'put_artifact','{}','d','user:tui','x','U','me','held','3','3')`,
		`INSERT INTO artifact_drafts (change_id, name, body, proposed_by, created_at, updated_at) VALUES
  ('`+apC1+`','plan','p','agent:cli','`+at(-50*time.Minute)+`','`+at(-40*time.Minute)+`'),
  ('`+apC1+`','report','r','agent:mcp:x','`+at(-30*time.Minute)+`','`+at(-10*time.Minute)+`'),
  ('`+apC3+`','report','r','user:tui','`+at(-30*time.Minute)+`','`+at(-20*time.Minute)+`')`,
		// c2: a reply held, then an artifact ready to be sent.
		artOpIn+`
  ('o4','`+apC2+`','a4','respond_pr',1,'reply_thread','{}','d','user:tui','x','U','me','held','1','1'),
  ('o5','`+apC2+`','a5','artifact_pr',1,'put_artifact','{}','d','user:tui','x','U','me','pending','2','2')`,
	)
	r, err := heldDeadline(t).openReadOnly(bg, foundAt(c))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got, err := r.ApprovalCandidates(bg, 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Changes) != 3 || got.Changes[0].ID != apC1 || got.Changes[1].ID != apC2 || got.Changes[2].ID != apC3 {
		t.Fatalf("got = %+v", got.Changes)
	}
	a, b, d := got.Changes[0], got.Changes[1], got.Changes[2]
	// c1: the latest approval is the reply's (done); the artifacts held and failed are
	// neither unfinished, nor stuck for the others, nor blocking: counted on their own.
	if a.ApprovalKind != "respond_pr" || strings.Join(a.LatestStates, ",") != "done" || a.OpsHeld != 0 || a.OpsFailed != 0 ||
		a.Blocking || a.Unfinished != 0 || a.OtherStuck != 0 || a.ArtifactStuck != 2 {
		t.Errorf("c1 = %+v", a)
	}
	// Its proposals: how many, and who wrote the last and when.
	if a.ArtifactDrafts != 2 || a.ArtifactBy != "agent:mcp:x" || a.ArtifactAt.Format(time.RFC3339) != now.Add(-10*time.Minute).Format(time.RFC3339) {
		t.Errorf("c1's proposals = %d, %s, %s", a.ArtifactDrafts, a.ArtifactBy, a.ArtifactAt)
	}
	// c2: the artifact ready to be sent blocks and is unfinished, as any other; the latest
	// approval is still the reply's.
	if b.ApprovalKind != "respond_pr" || strings.Join(b.LatestStates, ",") != "held" || !b.Blocking || b.Unfinished != 2 ||
		b.OtherStuck != 1 || b.ArtifactStuck != 0 || b.ArtifactDrafts != 0 || !b.ArtifactAt.IsZero() {
		t.Errorf("c2 = %+v", b)
	}
	// c3: a proposal alone.
	if d.ApprovalKind != "" || d.Unfinished != 0 || d.ArtifactStuck != 0 || d.ArtifactDrafts != 1 || d.ArtifactBy != "user:tui" {
		t.Errorf("c3 = %+v", d)
	}

	// The cross-repository summary's latest approval is not the artifact's either.
	s, err := r.CrossSummary(bg)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, ch := range s.Changes {
		switch ch.ID {
		case apC1:
			seen++
			if ch.ApprovalKind != "respond_pr" || ch.OpsHeld != 0 || ch.OpsFailed != 0 || ch.OpsPending != 0 {
				t.Errorf("summary c1 = %+v", ch)
			}
		case apC2:
			seen++
			if ch.ApprovalKind != "respond_pr" || ch.OpsHeld != 1 || ch.OpsPending != 0 {
				t.Errorf("summary c2 = %+v", ch)
			}
		}
	}
	if seen != 2 {
		t.Errorf("the summary has %d of the 2 changes: %+v", seen, s.Changes)
	}
}
