package outbox

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

func whole() RespondPayload {
	return RespondPayload{Owner: "octo", Name: "hello", Number: 1, PRNodeID: "PR_1", PushURL: "https://github.com/octo/hello.git",
		Remote: "origin", Branch: "feat/x", HeadOID: strings.Repeat("b", 40), GitHubOID: strings.Repeat("a", 40), Push: true,
		PushRuns: "runs"}
}

func respondApproval(ops ...RespondOp) RespondApproval {
	return RespondApproval{ChangeID: "chg_1", ApprovalID: "apv_1", By: actor.UserTUI, At: now,
		Viewer: Viewer{ID: "U_me", Login: "me"}, Whole: whole(), PushID: "op_p", Ops: ops}
}

func reply(id, target, tok, body string) RespondOp {
	return RespondOp{Kind: KindReply, Target: target, ID: id, Token: tok, ThreadNodeID: "PRRT_" + target, ReplyID: "rpl_" + target, Body: body}
}

// The operations are put in the order they are sent (design.md 6.1), the push first.
func TestNewRespondApprovalOrder(t *testing.T) {
	ops, err := NewRespondApproval(respondApproval(
		RespondOp{Kind: KindRequest, ID: "op_q", Reviewers: []Reviewer{{ID: "U_rev", Login: "rev"}}},
		RespondOp{Kind: KindResolve, Target: "thr_2", ID: "op_r", ThreadNodeID: "PRRT_2"},
		RespondOp{Kind: KindComment, Target: "thr_c", ID: "op_c", Token: token, ReplyID: "rpl_c", Body: "c"},
		reply("op_1", "thr_1", "abcdefghijABCDEFGHIJ02", "one"),
		reply("op_3", "thr_3", "abcdefghijABCDEFGHIJ03", "three"),
	))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for i, o := range ops {
		got = append(got, o.ID)
		if o.Seq != i+1 || o.State != Pending || o.ApprovalKind != ApprovalRespond || o.Respond == nil {
			t.Errorf("%s: %+v", o.ID, o)
		}
		if o.Digest != RespondDigest(o.Kind, *o.Respond, "U_me") {
			t.Errorf("%s: digest", o.ID)
		}
	}
	if s := strings.Join(got, ","); s != "op_p,op_1,op_3,op_c,op_r,op_q" {
		t.Fatalf("order = %s", s)
	}
	if ops[1].Marker != "abcdefghijABCDEFGHIJ02" || ops[0].Marker != "" || ops[4].Marker != "" {
		t.Errorf("markers: %q %q %q", ops[1].Marker, ops[0].Marker, ops[4].Marker)
	}
	if ops[0].Respond.Body != "" || ops[4].Respond.Body != "" || ops[5].Respond.ThreadNodeID != "" {
		t.Errorf("an operation carries another's payload: %+v %+v", ops[0].Respond, ops[5].Respond)
	}
}

func TestNewRespondApprovalRefuses(t *testing.T) {
	many := make([]RespondOp, MaxRespondOps+1)
	for i := range many {
		many[i] = RespondOp{Kind: KindResolve, Target: "thr", ID: "op", ThreadNodeID: "PRRT"}
	}
	nopush := respondApproval()
	nopush.Whole.Push = false
	twoComments := respondApproval(RespondOp{Kind: KindComment, ID: "a", Token: token, Body: "a"},
		RespondOp{Kind: KindComment, ID: "b", Token: "abcdefghijABCDEFGHIJ09", Body: "b"})
	long := respondApproval(reply("op_1", "thr_1", token, strings.Repeat("x", MaxSentBody)))
	agent := respondApproval()
	agent.By = actor.AgentMCP("x")
	for name, a := range map[string]RespondApproval{
		"21 ops": respondApproval(many...), "nothing": nopush, "two comments": twoComments,
		"bad token": respondApproval(reply("op_1", "thr_1", "short", "x")), "too long": long, "agent": agent,
		"push kind":   respondApproval(RespondOp{Kind: KindPush, ID: "x"}),
		"create kind": respondApproval(RespondOp{Kind: KindCreatePR, ID: "x"}),
	} {
		if _, err := NewRespondApproval(a); err == nil {
			t.Errorf("%s: approved", name)
		}
	}
	if _, err := NewRespondApproval(respondApproval(many...)); !errors.Is(err, ErrTooManyOps) {
		t.Errorf("21 ops: %v", err)
	}
	if _, err := NewRespondApproval(respondApproval(many[:MaxRespondOps]...)); err != nil {
		t.Errorf("20 ops: %v", err)
	}
	for _, bad := range []string{"fr", "en", "JA"} {
		a := respondApproval(reply("op_1", "thr_1", token, "one"))
		a.Whole.Lang = bad
		if _, err := NewRespondApproval(a); !errors.Is(err, ErrBadLang) {
			t.Errorf("lang %q: %v", bad, err)
		}
	}
	ja := respondApproval(reply("op_1", "thr_1", token, "one"))
	ja.Whole.Lang = "ja"
	if ops, err := NewRespondApproval(ja); err != nil || ops[0].Respond.Lang != "ja" || ops[1].Respond.Lang != "ja" {
		t.Errorf("lang ja: ops=%+v err=%v", ops, err)
	}
}

// The digest changes with every value of the whole approval, and with the operation's own.
func TestRespondDigest(t *testing.T) {
	base := whole()
	base.ThreadNodeID, base.ReplyID, base.Body = "PRRT_1", "rpl_1", "本文"
	seen := map[string]string{RespondDigest(KindReply, base, "U_me"): "base"}
	for name, f := range map[string]func(*RespondPayload){
		"owner": func(p *RespondPayload) { p.Owner = "x" }, "name": func(p *RespondPayload) { p.Name = "x" },
		"number": func(p *RespondPayload) { p.Number = 2 }, "pr": func(p *RespondPayload) { p.PRNodeID = "PR_2" },
		"push url": func(p *RespondPayload) { p.PushURL += "x" }, "branch": func(p *RespondPayload) { p.Branch = "y" },
		"head": func(p *RespondPayload) { p.HeadOID = strings.Repeat("c", 40) },
		"gh":   func(p *RespondPayload) { p.GitHubOID = strings.Repeat("d", 40) },
		"push": func(p *RespondPayload) { p.Push = false }, "runs": func(p *RespondPayload) { p.PushRuns = "other" },
		"thread": func(p *RespondPayload) { p.ThreadNodeID = "PRRT_2" }, "body": func(p *RespondPayload) { p.Body = "別" },
	} {
		p := base
		f(&p)
		d := RespondDigest(KindReply, p, "U_me")
		if other, ok := seen[d]; ok {
			t.Errorf("%s: the digest is %s's", name, other)
		}
		seen[d] = name
		if RespondChanges(KindReply, base, p) == nil && name != "push" {
			t.Errorf("%s: no change named", name)
		}
	}
	if RespondDigest(KindReply, base, "U_other") == RespondDigest(KindReply, base, "U_me") {
		t.Error("the viewer is not in the digest")
	}
	// The owner's case does not matter (GitHub's names are not).
	p := base
	p.Owner = "OCTO"
	if RespondDigest(KindReply, p, "U_me") != RespondDigest(KindReply, base, "U_me") {
		t.Error("the owner's case changes the digest")
	}
}

// v1 stays the signed message of a publish_pr operation; another kind's is v2 and covers
// its payload.
func TestSignedMessageVersions(t *testing.T) {
	pub := Op{ID: "op_1", ApprovalID: "apv_1", Kind: KindCreatePR, Seq: 1}
	if !bytes.Equal(SignedMessage(pub), func() []byte { o := pub; o.ApprovalKind = ApprovalPublish; return SignedMessage(o) }()) {
		t.Error("an empty approval kind is not publish_pr's message")
	}
	if bytes.Contains(SignedMessage(pub), []byte("yugao-approval-v2")) {
		t.Error("publish_pr signs v2")
	}
	ops, err := NewRespondApproval(respondApproval(reply("op_1", "thr_1", token, "one")))
	if err != nil {
		t.Fatal(err)
	}
	o := ops[1]
	m := SignedMessage(o)
	if !bytes.HasPrefix(m, []byte(`["yugao-approval-v2","respond_pr"`)) {
		t.Fatalf("message = %s", m)
	}
	for name, f := range map[string]func(*Op){
		"body":   func(o *Op) { p := *o.Respond; p.Body = "other"; o.Respond = &p },
		"thread": func(o *Op) { p := *o.Respond; p.ThreadNodeID = "PRRT_x"; o.Respond = &p },
		"pr":     func(o *Op) { p := *o.Respond; p.PRNodeID = "PR_x"; o.Respond = &p },
		"target": func(o *Op) { o.Target = "thr_x" }, "marker": func(o *Op) { o.Marker = "abcdefghijABCDEFGHIJ77" },
		"kind": func(o *Op) { o.Kind = KindResolve }, "approval kind": func(o *Op) { o.ApprovalKind = ApprovalMerge },
		"seq": func(o *Op) { o.Seq = 9 }, "viewer": func(o *Op) { o.Viewer.ID = "U_x" },
	} {
		x := o
		f(&x)
		if bytes.Equal(SignedMessage(x), m) {
			t.Errorf("%s: not in the signed message", name)
		}
	}
}

func posted(id, author, body string) Posted {
	return Posted{NodeID: id, URL: "https://github.com/octo/hello/pull/1#discussion_r1", AuthorID: author, Body: body,
		CreatedAt: now}
}

// The look for a reply (design.md 6.5).
func TestCollate(t *testing.T) {
	ops, err := NewRespondApproval(respondApproval(reply("op_1", "thr_1", token, "one")))
	if err != nil {
		t.Fatal(err)
	}
	o := ops[1]
	prev := o // an earlier approval's reply to the same thread
	prev.ID, prev.ApprovalID, prev.Marker, prev.State = "op_0", "apv_0", "abcdefghijABCDEFGHIJ00", Discarded
	pv := *prev.Respond
	prev.Respond = &pv
	mineBody := WithMarker("one", token)
	prevBody := WithMarker("one", prev.Marker)

	// Mine, the viewer's: found.
	c := Collate(o, nil, []Posted{posted("C_1", "U_me", mineBody)}, now)
	if c.Verdict != FoundIt || c.Result.NodeID != "C_1" || !c.Result.At.Equal(now) {
		t.Errorf("mine: %+v", c)
	}
	// Someone else's with my marker (copied) is not mine.
	if c := Collate(o, nil, []Posted{posted("C_1", "U_rev", mineBody)}, now); c.Verdict != SendNow {
		t.Errorf("another's copy: %+v", c)
	}
	// The marker not at the end does not count.
	if c := Collate(o, nil, []Posted{posted("C_1", "U_me", mineBody+"\nmore")}, now); c.Verdict != SendNow {
		t.Errorf("marker inside: %+v", c)
	}
	// An earlier approval's reply of the same draft and body: found, and it is recorded.
	c = Collate(o, []Op{prev}, []Posted{posted("C_0", "U_me", prevBody)}, now)
	if c.Verdict != FoundIt || c.Result.NodeID != "C_0" || len(c.Others) != 1 || c.Others[0].Op.ID != "op_0" {
		t.Errorf("same body earlier: %+v", c)
	}
	// Of another body: held.
	pv.Body = "older"
	c = Collate(o, []Op{prev}, []Posted{posted("C_0", "U_me", WithMarker("older", prev.Marker))}, now)
	if c.Verdict != HoldIt || len(c.Others) != 1 {
		t.Errorf("other body earlier: %+v", c)
	}
	// Of another thread: not looked at.
	other := prev
	other.Target = "thr_9"
	if c := Collate(o, []Op{other}, []Posted{posted("C_0", "U_me", prevBody)}, now); c.Verdict != SendNow || len(c.Others) != 0 {
		t.Errorf("other target: %+v", c)
	}
	// A done one is not looked for again.
	done := prev
	done.State = Done
	if c := Collate(o, []Op{done}, []Posted{posted("C_0", "U_me", prevBody)}, now); c.Verdict != SendNow {
		t.Errorf("done: %+v", c)
	}
	// Not found: sent a minute ago or more, or never: send; less: wait.
	o.FirstSentAt = now.Add(-30 * time.Second)
	if c := Collate(o, nil, nil, now); c.Verdict != WaitMore {
		t.Errorf("30s: %+v", c)
	}
	if c := Collate(o, nil, nil, now.Add(30*time.Second)); c.Verdict != SendNow {
		t.Errorf("60s: %+v", c)
	}
}

func TestInFlight(t *testing.T) {
	for _, tc := range []struct {
		kind   Kind
		state  State
		verify bool
		want   bool
	}{
		{KindReply, Pending, false, true}, {KindReply, Sending, false, true}, {KindComment, Pending, false, true},
		{KindReply, Failed, true, true}, {KindReply, Held, true, true}, {KindReply, Failed, false, false},
		{KindReply, Held, false, false}, {KindReply, Done, true, false}, {KindReply, Discarded, true, false},
		{KindResolve, Pending, false, false}, {KindPush, Pending, false, false},
	} {
		if got := InFlight(Op{Kind: tc.kind, State: tc.state, Verify: tc.verify}); got != tc.want {
			t.Errorf("%s %s verify=%v: %v", tc.kind, tc.state, tc.verify, got)
		}
	}
}

func TestReplyBody(t *testing.T) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	for _, tc := range []struct {
		l    i18n.Lang
		head string
	}{
		{i18n.En, "Fixed in "},
		{i18n.Ja, "修正: "},
	} {
		got := ReplyBody(tc.l, "直しました", "octo", "hello", 1, []string{a, b})
		want := "直しました\n\n" + tc.head + "[aaaaaaa](https://github.com/octo/hello/pull/1/commits/" + a + ")\n" +
			tc.head + "[bbbbbbb](https://github.com/octo/hello/pull/1/commits/" + b + ")"
		if got != want {
			t.Errorf("%v: body = %q, want %q", tc.l, got, want)
		}
		if got := ReplyBody(tc.l, "x", "octo", "hello", 1, nil); got != "x" {
			t.Errorf("%v: no fixes = %q", tc.l, got)
		}
		// A marker the draft carries is taken out: only the approval's is sent.
		if got := ReplyBody(tc.l, WithMarker("x", token), "octo", "hello", 1, nil); strings.Contains(got, "yugao:op") {
			t.Errorf("%v: marker kept: %q", tc.l, got)
		}
	}
	at := MaxSentBody - len(Marker(token)) - 2
	if err := CheckSent(strings.Repeat("x", at)); err != nil {
		t.Errorf("at the limit: %v", err)
	}
	if len(WithMarker(strings.Repeat("x", at), token)) > MaxSentBody {
		t.Error("the limit lets through more than GitHub takes")
	}
	if err := CheckSent(strings.Repeat("x", at+1)); err == nil {
		t.Error("over the limit")
	}
	if err := CheckSent("\xff"); err == nil {
		t.Error("not UTF-8")
	}
}
