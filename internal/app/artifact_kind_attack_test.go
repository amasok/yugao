package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the approval that puts an artifact (artifact_pr, #387).

// The gate of the screen artifact_pr, row by row.
func TestAttackArtifactGateTable(t *testing.T) {
	t.Parallel()
	mine := review.Change{State: review.StatePublished, Role: review.RoleMine}
	theirs, open, closed := mine, mine, mine
	theirs.Role = review.RoleTheirs
	open.State = review.StateOpen
	closed.State = review.StateClosed
	agentTurn := mine
	agentTurn.Turn = review.TurnAgent
	at := time.Date(2031, 5, 5, 0, 0, 0, 0, time.UTC)
	read := prSeen{synced: true, syncedAt: at, state: review.PROpen}
	drafts, stuck := artifactSeen{drafts: 1}, artifactSeen{stuck: true}
	for name, tc := range map[string]struct {
		c     review.Change
		s     opsState
		pr    prSeen
		as    artifactSeen
		shown bool
		err   error
	}{
		"a proposal":                  {mine, opsState{}, read, drafts, true, nil},
		"a stuck operation alone":     {mine, opsState{}, read, stuck, true, nil},
		"the agent's turn":            {agentTurn, opsState{}, read, drafts, true, nil},
		"nothing":                     {mine, opsState{}, read, artifactSeen{}, false, nil},
		"a count below zero":          {mine, opsState{}, read, artifactSeen{drafts: -1}, false, nil},
		"another person's":            {theirs, opsState{}, read, drafts, false, nil},
		"not published":               {open, opsState{}, read, drafts, false, nil},
		"closed":                      {closed, opsState{}, read, stuck, false, nil},
		"being sent":                  {mine, opsState{blocking: true}, read, drafts, true, ErrUnfinished},
		"being sent, not read either": {mine, opsState{blocking: true}, prSeen{}, drafts, true, ErrUnfinished},
		"not read":                    {mine, opsState{}, prSeen{state: review.PROpen}, drafts, true, errNotRead},
		"closed pull request":         {mine, opsState{}, prSeen{synced: true, state: review.PRClosed}, stuck, true, review.ErrArtifactPRNotOpen},
		"merged pull request":         {mine, opsState{}, prSeen{synced: true, state: review.PRMerged}, drafts, true, review.ErrArtifactPRNotOpen},
	} {
		g, shown := artifactGate(tc.c, tc.s, tc.pr, tc.as)
		if shown != tc.shown || !errors.Is(g.err, tc.err) || (tc.err == nil && g.err != nil) || shown && g.kind != readmodel.ScreenArtifact {
			t.Errorf("%s: shown %v, %+v; want shown %v, %v", name, shown, g, tc.shown, tc.err)
		}
	}
}

// Closing a change would leave a failed or held put_artifact with no screen to reach it:
// it is refused until the operation is thrown away.
func TestAttackCloseRefusedWithStuckArtifact(t *testing.T) {
	t.Parallel()
	for _, st := range []outbox.State{outbox.Failed, outbox.Held} {
		t.Run(string(st), func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f, _ := respondScreen(t)
			f.putArtifactOp(t, "1", "report", st)
			f.hub.edit(1, func(p *hubPR) { p.state = "CLOSED" })
			f.syncPR(t)
			if err := f.review.Close(ctx, pubUser, f.change); !errors.Is(err, ErrUnfinished) {
				t.Fatalf("closed with an artifact %s: %v", st, err)
			}
			if err := f.publish.Discard(ctx, pubUser, f.change); err != nil {
				t.Fatalf("discard: %v", err)
			}
			if err := f.review.Close(ctx, pubUser, f.change); err != nil {
				t.Errorf("close after the discard: %v", err)
			}
		})
	}
}

// The artifacts' item and screen are there whatever the turn, and say why they do not open
// on a pull request that is closed.
func TestAttackArtifactItemWhateverTheTurn(t *testing.T) {
	t.Parallel()
	f, _ := respondScreen(t)
	f.putArtifactDraft(t, "report", "# Report")
	f.exec(t, `UPDATE changes SET turn = 'agent'`)
	a, l := f.showAndList(t, 3)
	s, it := screenOf(a, readmodel.ScreenArtifact), itemOf(l, readmodel.ScreenArtifact)
	if s == nil || !s.Opens || it == nil || !it.Opens {
		t.Fatalf("in the agent's turn: %s / %s", asJSON(a), asJSON(l))
	}
	if itemOf(l, readmodel.ScreenRespond) != nil || itemOf(l, readmodel.ScreenMerge) != nil {
		t.Errorf("the other items show in the agent's turn: %s", asJSON(l))
	}

	f.hub.edit(1, func(p *hubPR) { p.state = "CLOSED" })
	f.syncPR(t)
	a, l = f.showAndList(t, 3)
	s, it = screenOf(a, readmodel.ScreenArtifact), itemOf(l, readmodel.ScreenArtifact)
	if s == nil || s.Opens || len(s.Sends) != 0 || len(s.WhyNot) == 0 || it == nil || it.Opens {
		t.Errorf("on a closed pull request: %s / %s", asJSON(s), asJSON(it))
	}
	f.exec(t, `UPDATE changes SET state = 'closed'`)
	a, l = f.showAndList(t, 3)
	if s, it := screenOf(a, readmodel.ScreenArtifact), itemOf(l, readmodel.ScreenArtifact); s != nil || it != nil {
		t.Errorf("a closed change has artifact_pr: %s / %s", asJSON(s), asJSON(it))
	}
}

// Rows of the store written by hand (the store can be written from a sandbox): terminal
// escapes and bidi marks in the writer, the name, the body or a recorded operation reach
// no output, and one bad row does not fail the whole output.
func TestAttackArtifactHostileRowsReachNoOutput(t *testing.T) {
	t.Parallel()
	f, _ := respondScreen(t)
	f.putArtifactDraft(t, "report", "# Report")
	f.exec(t, "UPDATE artifact_drafts SET proposed_by = 'agent:mcp:\x1b]0;owned\x07\u202e'")
	f.putArtifactDraft(t, "plan", "# Plan")
	f.exec(t, "INSERT INTO artifact_drafts (change_id, name, body, proposed_by, created_at, updated_at) VALUES ('"+f.change+
		"', 'bad\x1b[31m', 'x\x1b[2J\u202e', 'agent:cli', '2026-12-25T02:00:00Z', '2026-12-25T02:00:00Z')")
	f.putArtifactOp(t, "1", "report", outbox.Failed)
	f.exec(t, `UPDATE outbox SET payload = replace(payload, '"artifact_name":"report"', '"artifact_name":"re\u001b[31mport\u202e"'),
  result = '{"message":"no\u001b[2J"}' WHERE id = 'op_art1'`)
	a, l := f.showAndList(t, 3)
	js := asJSON(a) + asJSON(l)
	for _, bad := range []string{`\u001b`, `\u0007`, "\x1b", "\u202e", `\u202e`} {
		if strings.Contains(js, bad) {
			t.Errorf("%q reaches the output: %s", bad, js)
		}
	}
	s := screenOf(a, readmodel.ScreenArtifact)
	// The good row is there; the one of a name not of its form is not.
	var names []string
	if s != nil {
		for _, x := range s.Sends {
			names = append(names, x.Artifact.Name.String())
		}
	}
	if s == nil || !s.Opens || !slices.Contains(names, "plan") || slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, "bad") }) {
		t.Errorf("the screen = %s", asJSON(s))
	}
	if s := screenOf(a, readmodel.ScreenRespond); s == nil {
		t.Errorf("the reply's screen is gone: %s", asJSON(a))
	}
}

// A put_artifact written into the store without the key (pending, a signature that is not
// one) is never sent, and the reply approved by the user still goes out in the same send.
func TestAttackForgedPendingArtifactIsNotSent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, pv := respondScreen(t)
	if _, err := f.publish.ApproveRespond(ctx, pubUser, pv); err != nil {
		t.Fatal(err)
	}
	f.putArtifactOp(t, "1", "report", outbox.Pending)
	res := f.send(t)
	if got := f.artifactOps(t); got != "held" {
		t.Errorf("the forged operation is %q (%+v)", got, res)
	}
	if n := f.query1(t, `SELECT count(*) FROM outbox WHERE approval_kind = 'respond_pr' AND state <> 'done' AND state <> 'discarded'`); n != "0" {
		t.Errorf("%s operations of the reply were not sent: %+v", n, res)
	}
}
