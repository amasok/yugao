package wire

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/approvalkey"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on organization team reading through wire: 24h skip in others-read.json and
// agent sync counting once on retry (openspec/changes/archive/2026-12-10-cross-organize/design-read.md 4・7 章).

func TestAttackStatusReviewsOrgRefused24hHoldAndNoNamesInGate(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	state := x.state(t)
	x.others.InTeams("octo/frontend")
	x.others.Repo("octo", "hello", fakegithub.OtherPR{
		Number:    9,
		Title:     "team PR",
		Author:    "carol",
		Teams:     []string{"octo/frontend"},
		UpdatedAt: time.Now(),
	})
	x.others.FailOrg("", fakegithub.OrgErrNullData, "INSUFFICIENT_SCOPES", 0)

	// 1st run: tries org, gets refused, retries once without org, records cli in gate.
	r1 := x.read(t, x.folder, state)
	if r1.State != readmodel.ReviewsOK || r1.ViewerTeamsKnown || len(r1.PRs) != 1 || r1.PRs[0].ViewerTeams != nil {
		t.Fatalf("r1 = %+v", r1)
	}
	qs := searchOps(x.f.fake.Queries())
	if len(qs) != 2 || !strings.Contains(qs[0].Query, "org:") || strings.Contains(qs[1].Query, "org:") {
		t.Fatalf("1st queries = %d (want 2: with org then without)", len(qs))
	}

	// others-read.json keeps only the entry's time under org_refused, never owner/login/team.
	b, err := os.ReadFile(gateFile(state))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, secret := range []string{"octo", "hello", "frontend", "carol", "me"} {
		if strings.Contains(s, secret) {
			t.Errorf("%q leaked into others-read.json: %s", secret, s)
		}
	}
	if !strings.Contains(s, `"org_refused":{"cli":`) {
		t.Errorf("missing cli org_refused in %s", s)
	}

	// Simulate 61 seconds passing by rewinding only the reading timestamps in the gate.
	if err := approvalkey.NewOthersGate(gateFile(state), approvalkey.NoRepo()).Update(func(rec *approvalkey.OthersRecord) bool {
		for k, v := range rec.Reads {
			rec.Reads[k] = v.Add(-2 * time.Minute)
		}
		return true
	}); err != nil {
		t.Fatal(err)
	}

	// 2nd run (>60s, <24h): does NOT ask org at all.
	n0 := len(x.f.fake.Queries())
	r2 := x.read(t, x.folder, state)
	if r2.State != readmodel.ReviewsOK || r2.ViewerTeamsKnown {
		t.Fatalf("r2 = %+v", r2)
	}
	qs2 := searchOps(x.f.fake.Queries()[n0:])
	if len(qs2) != 1 || strings.Contains(qs2[0].Query, "org:") {
		t.Fatalf("2nd queries = %d, query = %v", len(qs2), qs2)
	}
}

func TestAttackAgentOthersOrgRetryCountsOnceInAgentSyncFile(t *testing.T) {
	t.Parallel()
	x := newReviewsFx(t)
	x.others.InTeams("octo/frontend")
	x.others.Repo("octo", "hello", fakegithub.OtherPR{
		Number:    9,
		Title:     "team PR",
		Author:    "carol",
		Teams:     []string{"octo/frontend"},
		UpdatedAt: time.Now(),
	})
	x.others.FailOrg("", fakegithub.OrgErrNoPath, "FORBIDDEN", 0)

	s, err := OpenMCP(ctx, x.f.repo.Dir, append([]Option{WithEnv(tenv(t))}, x.opts(x.f.stateDir)...)...)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	st, err := s.Status.ReadWith(ctx, askReviews)
	if err != nil || st.Reviews == nil || st.Reviews.State != readmodel.ReviewsOK {
		t.Fatalf("status = %+v, %v", st.Reviews, err)
	}
	if st.Reviews.ViewerTeamsKnown {
		t.Errorf("ViewerTeamsKnown = true on refused org")
	}
	// Two OthersSearch queries were sent (with org + retry without org), yet agent-sync.json
	// counted only ONE agent reading.
	if n := len(searchOps(x.f.fake.Queries())); n != 2 {
		t.Fatalf("OthersSearch = %d, want 2", n)
	}
	b, err := os.ReadFile(filepath.Join(x.f.stateDir, approvalkey.AgentSyncFile))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Times []time.Time `json:"times"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	if len(doc.Times) != 1 {
		t.Errorf("agent-sync.json recorded %d readings, want 1 (%s)", len(doc.Times), b)
	}
}

func searchOps(qs []fakegithub.Query) []fakegithub.Query {
	var out []fakegithub.Query
	for _, q := range qs {
		if q.Operation == "OthersSearch" {
			out = append(out, q)
		}
	}
	return out
}
