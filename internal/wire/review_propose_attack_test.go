package wire

import (
	"encoding/json"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/amasok/yugao/internal/mcpserver"
)

// Attacks on propose_review and review propose (#168 b): the writer is the entry point's
// whatever the input says, values outside the table (and other cases) and a reason over
// 1,024 bytes, with NUL or broken UTF-8 are refused writing nothing, terminal controls
// do not come out, and GitHub is never asked.
func TestProposeReviewAttack(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	m := w.openMCP(t)
	cs := connectMCP(t, &mcpserver.Server{Agent: m.Agent(), Version: "test"})
	call := func(args map[string]any) (string, bool) {
		t.Helper()
		res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "propose_review", Arguments: args})
		if err != nil {
			return err.Error(), false // schema refusal
		}
		var sb strings.Builder
		for _, ct := range res.Content {
			if tc, ok := ct.(*mcpsdk.TextContent); ok {
				sb.WriteString(tc.Text)
			}
		}
		return sb.String(), !res.IsError
	}
	from := len(w.fake.Queries())

	// A writer in the input is not taken (and not put).
	for _, k := range []string{"proposed_by", "by", "actor", "writer"} {
		raw, ok := call(map[string]any{"change": "pr:2", "event": "COMMENT", k: "user:tui"})
		if ok {
			t.Errorf("%s in the input was taken: %s", k, raw)
		}
	}
	if _, ok, _ := reviewProposalOf(w, c); ok {
		t.Fatal("a refused call wrote a proposal")
	}

	// Outside the table, other cases, blanks.
	for _, args := range []map[string]any{
		{"event": "comment"}, {"event": "Approve"}, {"event": "DISMISS"}, {"event": " COMMENT"}, {"event": "COMMENT\n"},
		{"send_mode": "SUBMIT"}, {"send_mode": "Pending"}, {"send_mode": "now"}, {"send_mode": "submit "},
		{"event": "COMMENT\x00"}, {},
		{"event": "", "send_mode": ""},
	} {
		args["change"] = "pr:2"
		if raw, ok := call(args); ok {
			t.Errorf("%q was taken: %s", args, raw)
		}
	}
	if _, ok, _ := reviewProposalOf(w, c); ok {
		t.Fatal("a refused call wrote a proposal")
	}

	// The reason: 1,024 bytes pass, 1,025 do not; NUL and broken UTF-8 do not.
	if raw, ok := call(map[string]any{"change": "pr:2", "event": "COMMENT", "reason": strings.Repeat("a", 1024)}); !ok {
		t.Errorf("1024 bytes: %s", raw)
	}
	if raw, ok := call(map[string]any{"change": "pr:2", "event": "REQUEST_CHANGES", "reason": strings.Repeat("a", 1025)}); ok {
		t.Errorf("1025 bytes: %s", raw)
	}
	if p, ok, _ := reviewProposalOf(w, c); !ok || p.Event != "COMMENT" {
		t.Errorf("the refused reason replaced the proposal: %+v", p)
	}
	// 1024 bytes of multibyte characters (341 * 3 + 1) are ok; more is not.
	if raw, ok := call(map[string]any{"change": "pr:2", "event": "COMMENT", "reason": strings.Repeat("あ", 341) + "a"}); !ok {
		t.Errorf("multibyte 1024: %s", raw)
	}
	if raw, ok := call(map[string]any{"change": "pr:2", "event": "COMMENT", "reason": strings.Repeat("あ", 342)}); ok {
		t.Errorf("multibyte 1026: %s", raw)
	}
	// (Broken UTF-8 cannot be sent as JSON: the client turns it into U+FFFD. The CLI below
	// takes it as an argument.)
	for _, r := range []string{"a\x00b"} {
		if raw, ok := call(map[string]any{"change": "pr:2", "event": "COMMENT", "reason": r}); ok {
			t.Errorf("reason %q was taken: %s", r, raw)
		}
	}

	// Controls and direction marks of the reason do not come out of the tool.
	bad := "a\x1b[2Jb\x07c\u009bd‮E⁦f​g\r\nh\x7f"
	raw, ok := call(map[string]any{"change": "pr:2", "send_mode": "pending", "reason": bad})
	if !ok {
		t.Fatalf("controls reason: %s", raw)
	}
	for _, s := range []string{"\x1b", "\x07", "\u009b", "‮", "⁦", "​", "\x7f", `\u001b`, `‮`, `\u0007`, `\u007f`} {
		if strings.Contains(raw, s) {
			t.Errorf("%q came out: %s", s, raw)
		}
	}
	var res map[string]any
	if err := json.Unmarshal([]byte(raw), &res); err != nil {
		t.Fatal(err)
	}
	if p := res["proposal"].(map[string]any); p["proposed_by"] != "agent:mcp:claude-code" {
		t.Errorf("writer = %v", p["proposed_by"])
	}

	// CLI: the same refusals and the same cleaning.
	for _, args := range [][]string{
		{"--event", "comment"}, {"--send-mode", "SUBMIT"}, {}, {"--event", "COMMENT", "--reason", strings.Repeat("a", 1025)},
		{"--event", "COMMENT", "--reason", "a\x00b"}, {"--event", "COMMENT", "--reason", "a\xffb"},
	} {
		if out, err := w.runReviewCLI(t, append([]string{"propose", "pr:2"}, args...)...); err == nil {
			t.Errorf("cli %q was taken: %s", args, out)
		}
	}
	out, err := w.runReviewCLI(t, "propose", "pr:2", "--event", "COMMENT", "--reason", bad)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"\x1b", "\x07", "\u009b", "‮", "⁦", "​", "\x7f"} {
		if strings.Contains(out, s) {
			t.Errorf("cli: %q came out: %q", s, out)
		}
	}
	out, err = w.runReviewCLI(t, "propose", "pr:2", "--event", "COMMENT", "--reason", bad, "--json")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"\x1b", "‮", `\u001b`, `‮`, "\x7f"} {
		if strings.Contains(out, s) {
			t.Errorf("cli json: %q came out: %q", s, out)
		}
	}

	ops, mutations := queriesOf(w.pubFixture, from)
	if len(ops) != 0 || mutations != 0 {
		t.Errorf("GitHub was asked: %v (%d mutations)", ops, mutations)
	}
}

// The confirmation screen's proposal (the real preview): the reason and writer carry no
// controls, the writer is the entry point's, the proposal is the screen's choice only
// when it is not APPROVE, and a proposal does not choose for the user.
func TestProposeReviewAttackPreview(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	bad := "x\x1b[2Jy\x07z‮w⁦v​u\x7f\u009b"
	if _, err := w.runReviewCLI(t, "propose", "pr:2", "--event", "APPROVE", "--reason", bad); err != nil {
		t.Fatal(err)
	}
	pv := w.prepareReview(t, id)
	v := pv.Proposal
	if !v.Used() || v.By != "agent:cli" || v.Event != "APPROVE" {
		t.Fatalf("proposal = %+v", v)
	}
	for _, s := range []string{"\x1b", "\x07", "‮", "⁦", "​", "\x7f", "\u009b"} {
		if strings.Contains(v.Reason.String(), s) || strings.Contains(v.By.String(), s) {
			t.Errorf("%q in the preview's proposal: %+v", s, v)
		}
	}
	if pv.Event == "APPROVE" {
		t.Errorf("APPROVE became the first choice: %q", pv.Event)
	}
	// pending: the first choice is the way, whatever else.
	if _, err := w.runReviewCLI(t, "propose", "pr:2", "--event", "REQUEST_CHANGES", "--send-mode", "pending"); err != nil {
		t.Fatal(err)
	}
	pv = w.prepareReview(t, id)
	if !pv.IsPending() {
		t.Errorf("send mode = %q", pv.SendMode)
	}
}

// A closed change refuses both the proposal and its discard, writing nothing and asking
// GitHub nothing.
func TestProposeReviewAttackClosed(t *testing.T) {
	t.Parallel()
	w := newTheirs(t)
	c := w.start(t)
	m := w.openMCP(t)
	cs := connectMCP(t, &mcpserver.Server{Agent: m.Agent(), Version: "test"})
	from := len(w.fake.Queries())
	try := func(args map[string]any) bool {
		res, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{Name: "propose_review", Arguments: args})
		return err == nil && !res.IsError
	}
	if !try(map[string]any{"change": "pr:2", "event": "COMMENT"}) {
		t.Fatal("a proposal on an open change was refused")
	}
	if err := w.s.Review.Close(ctx, user, "pr:2"); err != nil {
		t.Fatal(err)
	}
	before, okBefore, _ := reviewProposalOf(w, c)
	for _, args := range []map[string]any{
		{"change": "pr:2", "event": "REQUEST_CHANGES"},
		{"change": "pr:2", "discard": true},
		{"change": string(c.ID), "send_mode": "submit"},
	} {
		if try(args) {
			t.Errorf("a closed change took %v", args)
		}
	}
	after, okAfter, _ := reviewProposalOf(w, c)
	if okBefore != okAfter || before.Event != after.Event || before.SendMode != after.SendMode || !after.ProposedAt.Equal(before.ProposedAt) {
		t.Errorf("a closed change was written: %+v -> %+v", before, after)
	}
	ops, mutations := queriesOf(w.pubFixture, from)
	if len(ops) != 0 || mutations != 0 {
		t.Errorf("GitHub was asked: %v (%d mutations)", ops, mutations)
	}
}
