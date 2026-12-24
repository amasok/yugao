package wire

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/cli"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/mcpserver"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on approving in the browser (openspec/changes/archive/2026-12-07-web-approval stage 3), through the
// real wiring.

func (f *pubFixture) rows(t *testing.T, table string) int {
	t.Helper()
	var n int
	if err := f.db(t).QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// ApprovalDigests is the fingerprint the TUI's approval of the same screen records, for
// all four kinds.
func TestAttackDigestsMatchTheTUIApprovalOfEveryKind(t *testing.T) {
	t.Parallel()
	t.Run("publish", func(t *testing.T) {
		f := newPubFixture(t)
		pv, err := f.s.Publish.Prepare(ctx, web, f.change, false)
		if err != nil {
			t.Fatal(err)
		}
		item, err := f.s.Publish.ApprovalDigests(ctx, web, pv)
		if err != nil {
			t.Fatal(err)
		}
		ops, err := f.s.Publish.Approve(ctx, user, app.ApproveInputOf(pv))
		if err != nil {
			t.Fatal(err)
		}
		if item.Kind != readmodel.ScreenPublish || item.Change != f.change || item.Fingerprint != readmodel.ApprovalFingerprint(ops) {
			t.Errorf("item %+v, approved %s", item, readmodel.ApprovalFingerprint(ops))
		}
		if a := showApproval(t, f.repo.Dir, "feat/x"); a.Recorded == nil || a.Recorded.Fingerprint != item.Fingerprint {
			t.Errorf("recorded = %+v", a.Recorded)
		}
	})
	t.Run("respond", func(t *testing.T) {
		f, _, _ := fixed(t)
		pv, err := f.s.Publish.PrepareRespond(ctx, web, f.change, false)
		if err != nil {
			t.Fatal(err)
		}
		item, err := f.s.Publish.ApprovalDigests(ctx, web, pv)
		if err != nil {
			t.Fatal(err)
		}
		ops, err := f.s.Publish.ApproveRespond(ctx, user, pv)
		if err != nil {
			t.Fatal(err)
		}
		if item.Kind != readmodel.ScreenRespond || item.Change != f.change || item.Fingerprint != readmodel.ApprovalFingerprint(ops) {
			t.Errorf("item %+v, approved %s", item, readmodel.ApprovalFingerprint(ops))
		}
		if a := showApproval(t, f.repo.Dir, "feat/x"); a.Recorded == nil || a.Recorded.Fingerprint != item.Fingerprint {
			t.Errorf("recorded = %+v", a.Recorded)
		}
	})
	t.Run("merge", func(t *testing.T) {
		f := mergeable(t)
		pv, err := f.s.Publish.PrepareMerge(ctx, web, f.change)
		if err != nil {
			t.Fatal(err)
		}
		item, err := f.s.Publish.ApprovalDigests(ctx, web, pv)
		if err != nil {
			t.Fatal(err)
		}
		ops, err := f.s.Publish.ApproveMerge(ctx, user, pv)
		if err != nil {
			t.Fatal(err)
		}
		if item.Kind != readmodel.ScreenMerge || item.Fingerprint != readmodel.ApprovalFingerprint(ops) {
			t.Errorf("item %+v, approved %s", item, readmodel.ApprovalFingerprint(ops))
		}
		if a := showApproval(t, f.repo.Dir, "feat/x"); a.Recorded == nil || a.Recorded.Fingerprint != item.Fingerprint {
			t.Errorf("recorded = %+v", a.Recorded)
		}
	})
	t.Run("review", func(t *testing.T) {
		w, _ := drafted(t)
		id := w.reviewID(t)
		pv, err := w.s.Publish.PrepareReview(ctx, web, id, false)
		if err != nil {
			t.Fatal(err)
		}
		pv.Lines[0].Selected = true
		item, err := w.s.Publish.ApprovalDigests(ctx, web, pv)
		if err != nil {
			t.Fatal(err)
		}
		ops, err := w.s.Publish.ApproveReview(ctx, user, pv)
		if err != nil {
			t.Fatal(err)
		}
		if item.Kind != readmodel.ScreenReview || item.Change != id || item.Fingerprint != readmodel.ApprovalFingerprint(ops) {
			t.Errorf("item %+v, approved %s", item, readmodel.ApprovalFingerprint(ops))
		}
		if a := showApproval(t, w.repo.Dir, "pr:2"); a.Recorded == nil || a.Recorded.Fingerprint != item.Fingerprint {
			t.Errorf("recorded = %+v", a.Recorded)
		}
	})
}

// ApprovalDigests writes nothing, whichever the kind, and a refused one writes nothing.
func TestAttackDigestsWriteNothing(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	pv, err := f.s.Publish.PrepareRespond(ctx, web, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	tables := []string{"outbox", "web_approvals", "changes", "threads"}
	count := func() []int {
		var out []int
		for _, tb := range tables {
			out = append(out, f.rows(t, tb))
		}
		return out
	}
	before, v0 := count(), mustVersion(t, f)
	for range 3 {
		if _, err := f.s.Publish.ApprovalDigests(ctx, web, pv); err != nil {
			t.Fatal(err)
		}
	}
	// A refused writer and a stale screen leave nothing either.
	if _, err := f.s.Publish.ApprovalDigests(ctx, actor.AgentCLI, pv); err == nil {
		t.Error("an agent bound a screen")
	}
	if _, err := f.s.Publish.ApprovalDigests(ctx, web, &pv); err == nil {
		t.Error("a pointer to a screen was bound")
	}
	stale := pv
	stale.LocalOID = strings.Repeat("a", 40)
	if _, err := f.s.Publish.ApprovalDigests(ctx, web, stale); !errors.Is(err, app.ErrChanged) {
		t.Errorf("stale = %v", err)
	}
	after := count()
	for i := range tables {
		if before[i] != after[i] {
			t.Errorf("%s: %d -> %d", tables[i], before[i], after[i])
		}
	}
	if v1 := mustVersion(t, f); v1 != v0 {
		t.Errorf("data_version %d -> %d", v0, v1)
	}
}

func mustVersion(t *testing.T, f *pubFixture) int64 {
	t.Helper()
	other := f.open(t)
	v, err := other.DataVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// A refused approval of the TUI's (a screen that is not the store's now) leaves the held
// operations as they were: nothing is discarded before the screen is checked (3.1).
func TestAttackTUIRefusalKeepsHeldOps(t *testing.T) {
	t.Parallel()
	f := approved(t)
	f.repo.Switch("feat/x")
	f.repo.Write("b.go", "b\n")
	f.repo.Commit("more")
	if r := f.send(t); r.Sent != 0 {
		t.Fatalf("send = %+v", r)
	}
	if got := f.states(t); got != "held,pending" {
		t.Fatalf("ops = %s", got)
	}
	pv, err := f.s.Publish.Prepare(ctx, user, f.change, true)
	if err != nil {
		t.Fatal(err)
	}
	in := app.ApproveInputOf(pv)
	in.Title = "ちがう題" // not the title of the screen the store makes now
	if _, err := f.s.Publish.Approve(ctx, user, in); !errors.Is(err, app.ErrChanged) {
		t.Fatalf("approve = %v", err)
	}
	in = app.ApproveInputOf(pv)
	in.HeadOID = strings.Repeat("c", 40)
	if _, err := f.s.Publish.Approve(ctx, user, in); !errors.Is(err, app.ErrChanged) {
		t.Fatalf("approve = %v", err)
	}
	if got := f.states(t); got != "held,pending" {
		t.Errorf("ops after refusals = %s", got)
	}
	// The right screen still approves.
	if _, err := f.s.Publish.Approve(ctx, user, app.ApproveInputOf(pv)); err != nil {
		t.Fatalf("approve again: %v", err)
	}
}

// The same for the merge and the response: a refused approval discards nothing.
func TestAttackTUIRefusalKeepsHeldOpsMergeRespond(t *testing.T) {
	t.Parallel()
	f, _, _ := fixed(t)
	pv := f.prepareRespond(t)
	if _, err := f.s.Publish.ApproveRespond(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	before := f.states(t)
	// The agent drafts more; the screen already approved is stale, the store is not touched.
	stale := pv
	stale.LocalOID = strings.Repeat("d", 40)
	if _, err := f.s.Publish.ApproveRespond(ctx, user, stale); err == nil {
		t.Error("a stale respond screen was approved")
	}
	if got := f.states(t); got != before {
		t.Errorf("ops %s -> %s", before, got)
	}
}

// Two screens of two changes are approved with one proof; one of them changed after the
// proof is refused and the other is still approved.
func TestAttackTwoScreensOneProof(t *testing.T) {
	t.Parallel()
	for _, publishFirst := range []bool{true, false} {
		w, _ := drafted(t)
		webCreds(w.s.Publish, &memCreds{counts: map[string]uint32{}})
		id := w.reviewID(t)
		pub, err := w.s.Publish.Prepare(ctx, web, w.change, false)
		if err != nil {
			t.Fatal(err)
		}
		rv, err := w.s.Publish.PrepareReview(ctx, web, id, false)
		if err != nil {
			t.Fatal(err)
		}
		rv.Lines[0].Selected = true
		proof, items := webApprove(t, w.pubFixture, newSoftKey(t), pub.Repo, pub, rv)
		if len(items) != 2 {
			t.Fatalf("items = %+v", items)
		}
		// The title changes after the proof; the publish screen comes again.
		title := "別の題"
		if _, err := w.s.Review.UpdateDescription(ctx, actor.AgentCLI, "", w.change, &title, nil); err != nil {
			t.Fatal(err)
		}
		pub2, err := w.s.Publish.Prepare(ctx, web, w.change, false)
		if err != nil {
			t.Fatal(err)
		}
		do := func(which string) {
			switch which {
			case "pub":
				if _, err := w.s.Publish.ApproveVerified(ctx, web, pub2, proof); !errors.Is(err, app.ErrChangedSinceProof) {
					t.Errorf("publish = %v, want ErrChangedSinceProof", err)
				}
			case "rv":
				ops, err := w.s.Publish.ApproveVerified(ctx, web, rv, proof)
				if err != nil {
					t.Fatalf("review: %v", err)
				}
				if _, ok := webApprovalRow(t, w.pubFixture, ops[0].ApprovalID); !ok {
					t.Error("no web_approvals row for the review")
				}
			}
		}
		if publishFirst {
			do("pub")
			do("rv")
		} else {
			do("rv")
			do("pub")
		}
		if n := w.rows(t, "web_approvals"); n != 1 {
			t.Errorf("web_approvals = %d, want 1", n)
		}
		if len(w.ops(t)) != 0 {
			t.Errorf("the refused publish queued: %s", w.states(t))
		}
		if len(w.reviewOps(t, id)) == 0 {
			t.Error("the review was not approved")
		}
	}
}

// Both screens are approved with one proof; the passkey's result is kept for each, the
// same challenge input.
func TestAttackTwoScreensBothApproved(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	webCreds(w.s.Publish, &memCreds{counts: map[string]uint32{}})
	id := w.reviewID(t)
	pub, err := w.s.Publish.Prepare(ctx, web, w.change, false)
	if err != nil {
		t.Fatal(err)
	}
	rv, err := w.s.Publish.PrepareReview(ctx, web, id, false)
	if err != nil {
		t.Fatal(err)
	}
	rv.Lines[0].Selected = true
	proof, items := webApprove(t, w.pubFixture, newSoftKey(t), pub.Repo, pub, rv)
	o1, err := w.s.Publish.ApproveVerified(ctx, web, pub, proof)
	if err != nil {
		t.Fatal(err)
	}
	o2, err := w.s.Publish.ApproveVerified(ctx, web, rv, proof)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := webApprovalRow(t, w.pubFixture, o1[0].ApprovalID)
	b, _ := webApprovalRow(t, w.pubFixture, o2[0].ApprovalID)
	if a.ApprovalID == b.ApprovalID || a.ChallengeInput == "" || a.ChallengeInput != b.ChallengeInput {
		t.Errorf("rows %+v / %+v", a, b)
	}
	got := map[string]string{}
	for _, it := range items {
		got[it.Change] = it.Fingerprint
	}
	if got[w.change] != readmodel.ApprovalFingerprint(o1) || got[id] != readmodel.ApprovalFingerprint(o2) {
		t.Errorf("fingerprints differ from the items: %+v", items)
	}
	// And a second use of the proof for either is refused.
	if _, err := w.s.Publish.ApproveVerified(ctx, web, rv, proof); !errors.Is(err, app.ErrNotInChallenge) {
		t.Errorf("reuse = %v", err)
	}
}

// The web_approvals row is in the approval's transaction: when it cannot be written, the
// approval is not queued; a refused approval leaves no row.
func TestAttackWebApprovalRowIsInTheTransaction(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	pv, err := f.s.Publish.Prepare(ctx, web, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	proof, _ := webApprove(t, f, newSoftKey(t), pv.Repo, pv)
	if _, err := f.db(t).Exec(`CREATE TRIGGER nowrite BEFORE INSERT ON web_approvals BEGIN SELECT RAISE(ABORT, 'no'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); err == nil {
		t.Fatal("approved though the passkey's result could not be kept")
	}
	if n := len(f.ops(t)); n != 0 {
		t.Errorf("ops queued: %s", f.states(t))
	}
	if n := f.rows(t, "outbox"); n != 0 {
		t.Errorf("outbox rows = %d", n)
	}
	if f.send(t); creates(f) != 0 {
		t.Error("something was sent")
	}
}

// The challenge names another repository: not approved, nothing written.
func TestAttackChallengeOfAnotherRepository(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	pv, err := f.s.Publish.Prepare(ctx, web, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	proof, _ := webApprove(t, f, newSoftKey(t), "evil/hello", pv)
	// The proof has no part of this repository's scope: the screen is not one it covers.
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); !errors.Is(err, app.ErrNotInChallenge) && !errors.Is(err, app.ErrChangedSinceProof) {
		t.Fatalf("approve = %v", err)
	}
	if f.rows(t, "outbox") != 0 || f.rows(t, "web_approvals") != 0 {
		t.Error("something was written")
	}
	// The same screens' repository with another case is the same repository.
	f2 := newPubFixture(t)
	webCreds(f2.s.Publish, &memCreds{counts: map[string]uint32{}})
	pv2, err := f2.s.Publish.Prepare(ctx, web, f2.change, false)
	if err != nil {
		t.Fatal(err)
	}
	proof2, _ := webApprove(t, f2, newSoftKey(t), strings.ToUpper(string(pv2.Repo)), pv2)
	if _, err := f2.s.Publish.ApproveVerified(ctx, web, pv2, proof2); err != nil {
		t.Errorf("same repository in capitals = %v", err)
	}
}

// What the screen holds changed between the passkey's check and the approval: for the
// reply to send (an agent's draft edited), nothing is approved and the store is the same.
func TestAttackRespondChangedAfterTheProof(t *testing.T) {
	t.Parallel()
	f, line, _ := fixed(t)
	webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
	pv, err := f.s.Publish.PrepareRespond(ctx, web, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	proof, _ := webApprove(t, f, newSoftKey(t), pv.Repo, pv)
	// The draft is rewritten after the check (by the user: an agent may not rewrite a draft
	// the user accepted, tui-redesign design-agent.md 2 章).
	if _, err := f.s.Review.DraftReply(ctx, user, line.ID, "やっぱり 3 にしました"); err != nil {
		t.Fatal(err)
	}
	before := f.rows(t, "outbox")
	// The old screen is stale; the new one is not what the passkey signed.
	pv2, err := f.s.Publish.PrepareRespond(ctx, web, f.change, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv2, proof); !errors.Is(err, app.ErrChangedSinceProof) {
		t.Errorf("the new screen = %v, want ErrChangedSinceProof", err)
	}
	if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); err == nil {
		t.Error("the old screen was approved")
	}
	if f.rows(t, "outbox") != before || f.rows(t, "web_approvals") != 0 {
		t.Error("the store changed")
	}
	f.send(t)
	if len(f.pulls.Writes()) != 0 {
		t.Errorf("sent: %s", writeOps(f.pulls.Writes()))
	}
}

// Every kind is approved with a proof as user:web, signed so that it is sent.
func TestAttackWebApprovesRespondMergeReviewAndTheyAreSent(t *testing.T) {
	t.Parallel()
	t.Run("respond", func(t *testing.T) {
		f, _, _ := fixed(t)
		webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
		pv, _ := f.s.Publish.PrepareRespond(ctx, web, f.change, false)
		proof, _ := webApprove(t, f, newSoftKey(t), pv.Repo, pv)
		ops, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range ops {
			if o.ApprovedBy != actor.UserWeb {
				t.Errorf("by %q", o.ApprovedBy)
			}
		}
		f.send(t)
		if len(f.pulls.Writes()) == 0 {
			t.Error("nothing sent")
		}
	})
	t.Run("merge", func(t *testing.T) {
		f := mergeable(t)
		webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
		pv, _ := f.s.Publish.PrepareMerge(ctx, web, f.change)
		proof, _ := webApprove(t, f, newSoftKey(t), pv.Repo, pv)
		if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); err != nil {
			t.Fatal(err)
		}
		f.send(t)
		if len(f.pulls.Merges()) != 1 {
			t.Errorf("merges = %d", len(f.pulls.Merges()))
		}
	})
	t.Run("review", func(t *testing.T) {
		w, _ := drafted(t)
		webCreds(w.s.Publish, &memCreds{counts: map[string]uint32{}})
		id := w.reviewID(t)
		pv, _ := w.s.Publish.PrepareReview(ctx, web, id, false)
		pv.Lines[0].Selected = true
		proof, _ := webApprove(t, w.pubFixture, newSoftKey(t), pv.Repo, pv)
		if _, err := w.s.Publish.ApproveVerified(ctx, web, pv, proof); err != nil {
			t.Fatal(err)
		}
		w.send(t)
		if len(w.pulls.ReviewWrites()) == 0 {
			t.Error("nothing sent")
		}
	})
}

// A sandbox that wrote an approval of the browser into the store without the key is not
// sent: the browser's approved_by is no more trusted than the TUI's.
func TestAttackForgedWebApprovalNotSent(t *testing.T) {
	t.Parallel()
	f := approved(t)
	if _, err := f.db(t).Exec(`UPDATE outbox SET approved_by = 'user:web'`); err != nil {
		t.Fatal(err)
	}
	if r := f.send(t); r.Sent != 0 {
		t.Errorf("send = %+v", r)
	}
	if creates(f) != 0 {
		t.Error("a PR was made")
	}
}

// recorded.approved_by is the same on the CLI and the MCP tool: user:web for the browser's
// approval, user:tui for the TUI's.
func TestAttackApprovedByIsTheSameOnCLIAndMCP(t *testing.T) {
	t.Parallel()
	read := func(t *testing.T, f *pubFixture) (fromCLI, fromMCP readmodel.Approval) {
		t.Helper()
		sh, err := OpenApproval(ctx, f.repo.Dir, WithEnv(tenv(t)))
		if err != nil {
			t.Fatal(err)
		}
		root := &cobra.Command{Use: "yugao", SilenceUsage: true, SilenceErrors: true}
		root.AddCommand(cli.ApprovalCommand(func(context.Context) (*app.ApprovalShow, error) { return sh, nil }))
		var buf bytes.Buffer
		root.SetOut(&buf)
		root.SetErr(io.Discard)
		root.SetArgs([]string{"approval", "show", "feat/x", "--json"})
		if err := root.ExecuteContext(ctx); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(buf.Bytes(), &fromCLI); err != nil {
			t.Fatalf("%v: %s", err, buf.String())
		}
		cs := connectMCP(t, &mcpserver.Server{Agent: f.s.Agent(), Approval: sh, Version: "test"})
		res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "get_approval", Arguments: map[string]any{"change": "feat/x"}})
		if err != nil || res.IsError {
			t.Fatalf("get_approval: %v %+v", err, res)
		}
		var txt string
		for _, c := range res.Content {
			if tc, ok := c.(*mcpsdk.TextContent); ok {
				txt += tc.Text
			}
		}
		if err := json.Unmarshal([]byte(txt), &fromMCP); err != nil {
			t.Fatalf("%v: %s", err, txt)
		}
		return
	}
	t.Run("web", func(t *testing.T) {
		f := newPubFixture(t)
		webCreds(f.s.Publish, &memCreds{counts: map[string]uint32{}})
		pv, _ := f.s.Publish.Prepare(ctx, web, f.change, false)
		proof, _ := webApprove(t, f, newSoftKey(t), pv.Repo, pv)
		if _, err := f.s.Publish.ApproveVerified(ctx, web, pv, proof); err != nil {
			t.Fatal(err)
		}
		c, m := read(t, f)
		if c.Recorded == nil || m.Recorded == nil || c.Recorded.ApprovedBy != "user:web" || m.Recorded.ApprovedBy != "user:web" {
			t.Errorf("cli %+v, mcp %+v", c.Recorded, m.Recorded)
		}
	})
	t.Run("tui", func(t *testing.T) {
		f := approved(t)
		c, m := read(t, f)
		if c.Recorded == nil || m.Recorded == nil || c.Recorded.ApprovedBy != "user:tui" || m.Recorded.ApprovedBy != "user:tui" {
			t.Errorf("cli %+v, mcp %+v", c.Recorded, m.Recorded)
		}
	})
}
