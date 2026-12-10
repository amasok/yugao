package outbox

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/testguard"
)

func TestMain(m *testing.M) { testguard.Main(m) }

var now = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

const token = "abcdefghijABCDEFGHIJ01"

func values() Fingerprint {
	return Fingerprint{Owner: "octo", Name: "hello", PushURL: "https://github.com/octo/hello.git", BaseBranch: "main",
		BaseOID: strings.Repeat("a", 40), HeadBranch: "feat/x", HeadOID: strings.Repeat("b", 40), Title: "題", Body: "本文",
		ViewerID: "U_me"}
}

func approval(by actor.Actor) Approval {
	return Approval{ChangeID: "chg_1", ApprovalID: "apv_1", PushID: "op_1", CreateID: "op_2", Token: token, By: by, At: now,
		Remote: "origin", RepoID: "R_1", Viewer: Viewer{ID: "U_me", Login: "me"}, Values: values()}
}

func TestDigestChangesWithEveryValue(t *testing.T) {
	base := values()
	seen := map[string]string{base.Digest(): "base"}
	for name, f := range map[string]func(*Fingerprint){
		"owner": func(f *Fingerprint) { f.Owner = "other" }, "name": func(f *Fingerprint) { f.Name = "x" },
		"push": func(f *Fingerprint) { f.PushURL += "x" }, "base": func(f *Fingerprint) { f.BaseBranch = "dev" },
		"base oid": func(f *Fingerprint) { f.BaseOID = strings.Repeat("c", 40) },
		"head":     func(f *Fingerprint) { f.HeadBranch = "feat/y" },
		"head oid": func(f *Fingerprint) { f.HeadOID = strings.Repeat("d", 40) },
		"title":    func(f *Fingerprint) { f.Title = "別" }, "body": func(f *Fingerprint) { f.Body = "別" },
		"draft": func(f *Fingerprint) { f.Draft = true }, "viewer": func(f *Fingerprint) { f.ViewerID = "U_other" },
		"task_link": func(f *Fingerprint) { f.TaskLink = TaskURL("1") },
		"lang":      func(f *Fingerprint) { f.Lang = "ja" },
		"task+lang": func(f *Fingerprint) { f.TaskLink, f.Lang = TaskURL("1"), "ja" },
		// Values that would run into each other if they were joined without a separator.
		"shift": func(f *Fingerprint) { f.Title, f.Body = "題本", "文" },
	} {
		v := base
		f(&v)
		d := v.Digest()
		if other, ok := seen[d]; ok {
			t.Errorf("%s: the digest is the same as %s's", name, other)
		}
		seen[d] = name
	}
	if values().Digest() != base.Digest() {
		t.Error("the digest of the same values differs")
	}
}

func TestNewApprovalOnlyUser(t *testing.T) {
	for _, by := range []actor.Actor{actor.AgentCLI, actor.AgentMCP("x"), "user:cli", "user:web ", ""} {
		if _, err := NewApproval(approval(by)); err == nil {
			t.Errorf("%q approved", by)
		}
	}
	// The browser approves too (ADR 0112): the use case lets it only through the passkey.
	if ops, err := NewApproval(approval(actor.UserWeb)); err != nil || ops[0].ApprovedBy != actor.UserWeb {
		t.Errorf("user:web: %v", err)
	}
	ops, err := NewApproval(approval(actor.UserTUI))
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 2 || ops[0].Kind != KindPush || ops[0].Seq != 1 || ops[1].Kind != KindCreatePR || ops[1].Seq != 2 {
		t.Fatalf("ops = %+v", ops)
	}
	for _, o := range ops {
		if o.State != Pending || o.Digest != values().Digest() || o.ChangeID != "chg_1" || o.ApprovalID != "apv_1" {
			t.Errorf("op %+v", o)
		}
	}
	if ops[1].Marker != token || ops[0].Marker != "" {
		t.Error("only the create has the marker")
	}
	if got := Approved(ops); got != values() {
		t.Errorf("Approved = %+v", got)
	}
	a := approval(actor.UserTUI)
	a.Token = "short"
	if _, err := NewApproval(a); !errors.Is(err, ErrBadToken) {
		t.Errorf("a bad token: %v", err)
	}
	for _, bad := range []string{"fr", "en", "JA"} {
		a := approval(actor.UserTUI)
		a.Values.Lang = bad
		if _, err := NewApproval(a); !errors.Is(err, ErrBadLang) {
			t.Errorf("lang %q: %v", bad, err)
		}
	}
	a = approval(actor.UserTUI)
	a.Values.Lang = "ja"
	if ops, err := NewApproval(a); err != nil || ops[1].Create.Lang != "ja" || Approved(ops).Lang != "ja" {
		t.Errorf("lang ja: ops=%+v err=%v", ops, err)
	}
}

// The push never goes to the base (#51), nor to no branch.
func TestNewApprovalRefusesHeadIsBase(t *testing.T) {
	for _, f := range []func(*Fingerprint){
		func(v *Fingerprint) { v.HeadBranch = v.BaseBranch },
		func(v *Fingerprint) { v.HeadBranch = "" },
		func(v *Fingerprint) { v.BaseBranch = "" },
	} {
		a := approval(actor.UserTUI)
		f(&a.Values)
		if ops, err := NewApproval(a); !errors.Is(err, ErrSameBranch) || ops != nil {
			t.Errorf("NewApproval(head %q, base %q) = %d ops, %v", a.Values.HeadBranch, a.Values.BaseBranch, len(ops), err)
		}
	}
}

func TestChanges(t *testing.T) {
	a := values()
	b := a
	b.HeadOID = strings.Repeat("d", 40)
	b.Body = "x"
	b.Lang = "ja"
	got := strings.Join(Changes(a, b), ", ")
	if got != "head が bbbbbbb → ddddddd, 本文, 本文の言語" {
		t.Errorf("Changes = %q", got)
	}
	if len(Changes(a, a)) != 0 {
		t.Error("no change has changes")
	}
}

func op(state State) Op { return Op{Kind: KindCreatePR, State: state} }

func TestTransitions(t *testing.T) {
	o := op(Pending)
	if err := o.BeginSend(now); err != nil || o.State != Sending {
		t.Fatal(err)
	}
	if err := o.BeginSend(now); !errors.Is(err, ErrNotPending) {
		t.Error("began twice")
	}
	o.NotReached("no network", now)
	if o.State != Pending || o.Attempts != 0 {
		t.Errorf("not reached: %+v", o)
	}
	for i := 1; i < MaxAttempts; i++ {
		_ = o.BeginSend(now)
		o.Unknown("cut", now)
		if o.State != Pending || !o.Verify || o.Attempts != i {
			t.Fatalf("unknown %d: %+v", i, o)
		}
	}
	_ = o.BeginSend(now)
	o.Unknown("cut", now)
	if o.State != Failed || !o.Verify {
		t.Fatalf("after %d tries: %+v", MaxAttempts, o)
	}
	if err := o.Retry(now); err != nil || o.State != Pending || !o.Verify || o.Attempts != 0 {
		t.Fatalf("retry keeps verify: %+v %v", o, err)
	}
	if err := o.Retry(now); !errors.Is(err, ErrNotFailed) {
		t.Error("a pending op retried")
	}
	_ = o.BeginSend(now)
	if err := o.Succeed(Result{Number: 3}, now); err != nil || o.State != Done || o.Result.Number != 3 {
		t.Fatal(err)
	}
	if err := o.Discard(now); !errors.Is(err, ErrFinished) {
		t.Error("a done op discarded")
	}
}

func TestRecoverAndDiscard(t *testing.T) {
	o := op(Sending)
	if err := o.Discard(now); !errors.Is(err, ErrSending) {
		t.Error("a sending op discarded")
	}
	o.Recover(now)
	if o.State != Pending || !o.Verify {
		t.Errorf("recover: %+v", o)
	}
	for _, s := range []State{Pending, Held, Failed} {
		o := op(s)
		if err := o.Discard(now); err != nil || o.State != Discarded {
			t.Errorf("discard %s: %v", s, err)
		}
	}
	d := op(Done)
	d.Recover(now)
	if d.State != Done {
		t.Error("recover changed a done op")
	}
}

func TestSentFirstOnce(t *testing.T) {
	var o Op
	o.SentFirst(now)
	o.SentFirst(now.Add(time.Hour))
	if !o.FirstSentAt.Equal(now) {
		t.Errorf("first sent at %v", o.FirstSentAt)
	}
}

func TestNext(t *testing.T) {
	ops := []Op{{Seq: 2, State: Pending}, {Seq: 1, State: Done}}
	if n := Next(ops); n == nil || n.Seq != 2 {
		t.Errorf("next = %+v", n)
	}
	ops = []Op{{Seq: 1, State: Held}, {Seq: 2, State: Pending}}
	if n := Next(ops); n.Seq != 1 {
		t.Error("the create went before the held push")
	}
	if Next([]Op{{Seq: 1, State: Done}, {Seq: 2, State: Discarded}}) != nil {
		t.Error("finished ops have a next")
	}
}

func TestMarkers(t *testing.T) {
	body := "本文\n<!-- yugao:op=aaaaaaaaaaaaaaaaaaaaaa -->\n<!--YUGAO:OP=x-->続き"
	got := WithMarker(body, token)
	if strings.Count(got, "yugao:op=") != 1 || !strings.HasSuffix(got, Marker(token)) {
		t.Errorf("WithMarker = %q", got)
	}
	if tok, ok := MarkerAtEnd(got + "\r\n"); !ok || tok != token {
		t.Errorf("MarkerAtEnd = %q %v", tok, ok)
	}
	if _, ok := MarkerAtEnd(Marker(token) + "\nmore"); ok {
		t.Error("a marker not at the end was read")
	}
	if WithMarker("", token) != Marker(token) {
		t.Error("an empty body")
	}
	if !ValidToken(token) || ValidToken(token+"x") || ValidToken(strings.Repeat("-", 22)) {
		t.Error("ValidToken")
	}
}

func TestApply(t *testing.T) {
	for _, tc := range []struct {
		kind     Kind
		outcome  Outcome
		state    State
		verify   bool
		attempts int
	}{
		{KindCreatePR, Sent, Done, false, 0},
		{KindCreatePR, NotSent, Pending, false, 0},
		{KindCreatePR, Unsure, Pending, true, 1},
		{KindPush, Unsure, Pending, false, 1}, // a push is checked on the remote, not looked for
		{KindPush, Retryable, Pending, false, 1},
		{KindPush, Refused, Failed, false, 0},
		{KindCreatePR, Moved, Held, false, 0},
	} {
		o := Op{Kind: tc.kind, State: Sending}
		if err := o.Apply(Report{Outcome: tc.outcome, Message: "m", Result: Result{Number: 1}}, now); err != nil {
			t.Fatal(err)
		}
		if o.State != tc.state || o.Verify != tc.verify || o.Attempts != tc.attempts {
			t.Errorf("%s %d: %+v", tc.kind, tc.outcome, o)
		}
	}
	long := Op{State: Sending}
	long.Refuse(strings.Repeat("あ", 300), now)
	if n := len([]rune(long.Result.Message)); n != MaxMessage {
		t.Errorf("message of %d characters", n)
	}
}

func TestStateSets(t *testing.T) {
	for s, want := range map[State][2]bool{Pending: {true, false}, Sending: {true, false}, Held: {true, false},
		Failed: {true, false}, Done: {false, true}, Discarded: {false, true}} {
		if s.Unfinished() != want[0] || s.Finished() != want[1] {
			t.Errorf("%s", s)
		}
	}
	if !SafeToResend(KindPush) || SafeToResend(KindCreatePR) {
		t.Error("SafeToResend")
	}
}
