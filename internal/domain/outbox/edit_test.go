package outbox

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

const (
	markA = "<!-- yugao:op=AAAAAAAAAAAAAAAAAAAAAA -->"
	markB = "<!-- yugao:op=BBBBBBBBBBBBBBBBBBBBBB -->"
)

func editPayload() EditPayload {
	return EditPayload{Owner: "Octo", Name: "Hello", Number: 7, PRNodeID: "PR_7", SetTitle: true, BeforeTitle: "前の題",
		AfterTitle: "後の題", SetBody: true, BeforeBody: "前\n\n" + markA, AfterBody: "後\n\n" + markA, ProposedBy: "agent:cli"}
}

// Every field of the payload and the viewer is in the fingerprint (13 fields).
func TestEditDigestHasEveryField(t *testing.T) {
	base := editPayload()
	d := EditDigest(base, "U_me")
	for name, change := range map[string]func(p *EditPayload){
		"owner":        func(p *EditPayload) { p.Owner = "other" },
		"name":         func(p *EditPayload) { p.Name = "other" },
		"number":       func(p *EditPayload) { p.Number = 8 },
		"pr_node_id":   func(p *EditPayload) { p.PRNodeID = "PR_8" },
		"set_title":    func(p *EditPayload) { p.SetTitle = false },
		"before_title": func(p *EditPayload) { p.BeforeTitle = "x" },
		"after_title":  func(p *EditPayload) { p.AfterTitle = "x" },
		"set_body":     func(p *EditPayload) { p.SetBody = false },
		"before_body":  func(p *EditPayload) { p.BeforeBody = "x" },
		"after_body":   func(p *EditPayload) { p.AfterBody = "x" },
		"proposed_by":  func(p *EditPayload) { p.ProposedBy = "user:tui" },
	} {
		p := base
		change(&p)
		if EditDigest(p, "U_me") == d {
			t.Errorf("%s is not in the fingerprint", name)
		}
	}
	if EditDigest(base, "U_other") == d {
		t.Error("the viewer is not in the fingerprint")
	}
	// The repository is compared in lower case; the kind is in it (not a merge's).
	p := base
	p.Owner, p.Name = "octo", "hello"
	if EditDigest(p, "U_me") != d {
		t.Error("the owner's case changes the fingerprint")
	}
	if len(d) != 64 || d == MergeDigest(MergePayload{Owner: "octo", Name: "hello", Number: 7, PRNodeID: "PR_7"}, "U_me") {
		t.Error("digest")
	}
}

func TestWithInherited(t *testing.T) {
	for _, tc := range []struct{ proposed, before, want string }{
		{"新しい本文  \n", "前\n\n" + markA, "新しい本文\n\n" + markA},
		{"新しい本文", "前", "新しい本文"},
		// Every marker of before in its order; the last at the end.
		{"本文", markA + "\n中\n" + markB + "\n", "本文\n\n" + markA + "\n\n" + markB},
		// The proposal's own markers (yugao's form or not) are not kept.
		{"本文\n" + markB + "\n<!--yugao:op=x-->", "前\n\n" + markA, "本文\n\n" + markA},
		// One taking out makes no other.
		{"<!<!-- yugao:op=x -->-- yugao:op=BBBBBBBBBBBBBBBBBBBBBB -->", "前\n\n" + markA, markA},
		{"", "前\n\n" + markA, markA},
		{"", "前", ""},
		// A marker of before not of yugao's form is not carried over.
		{"本文", "前\n<!-- YUGAO:op=AAAAAAAAAAAAAAAAAAAAAA -->", "本文"},
	} {
		got := WithInherited(tc.proposed, tc.before)
		if got != tc.want {
			t.Errorf("WithInherited(%q, %q) = %q, want %q", tc.proposed, tc.before, got, tc.want)
		}
	}
	if tok, ok := MarkerAtEnd(WithInherited("本文", "x "+markB+" y "+markA)); !ok || tok != strings.Repeat("A", 22) {
		t.Errorf("MarkerAtEnd = %q %v", tok, ok)
	}
}

func TestNewEditApproval(t *testing.T) {
	at := time.Date(2026, 12, 15, 1, 0, 0, 0, time.UTC)
	a := EditApproval{ChangeID: "chg_1", ApprovalID: "apv_1", ID: "op_1", By: actor.UserTUI, At: at,
		Viewer: Viewer{ID: "U_me", Login: "me"}, Edit: editPayload()}
	ops, err := NewEditApproval(a)
	if err != nil {
		t.Fatal(err)
	}
	o := ops[0]
	if len(ops) != 1 || o.ApprovalKind != ApprovalEdit || o.Kind != KindUpdatePR || o.Seq != 1 || o.State != Pending ||
		o.Edit == nil || *o.Edit != a.Edit || o.Digest != EditDigest(a.Edit, "U_me") || o.ApprovedBy != actor.UserTUI {
		t.Fatalf("%+v", o)
	}
	// The payload is signed (v2, with the approval's kind).
	m := string(SignedMessage(o))
	if !strings.Contains(m, `"edit_pr"`) || !strings.Contains(m, `"after_body"`) {
		t.Errorf("signed: %s", m)
	}
	p := o
	e := *o.Edit
	e.AfterBody += "x"
	p.Edit = &e
	if string(SignedMessage(p)) == m {
		t.Error("the payload is not signed")
	}
	a.By = actor.UserWeb
	if _, err := NewEditApproval(a); err != nil {
		t.Errorf("user:web: %v", err)
	}
	for _, by := range []actor.Actor{actor.AgentCLI, actor.AgentMCP("x"), "github:x"} {
		a.By = by
		if _, err := NewEditApproval(a); err == nil {
			t.Errorf("%s approved", by)
		}
	}
	a.By = actor.UserTUI
	for name, change := range map[string]func(p *EditPayload){
		"no owner":  func(p *EditPayload) { p.Owner = "" },
		"no number": func(p *EditPayload) { p.Number = 0 },
		"no node":   func(p *EditPayload) { p.PRNodeID = "" },
		"nothing set": func(p *EditPayload) {
			*p = EditPayload{Owner: "o", Name: "n", Number: 1, PRNodeID: "P", ProposedBy: "agent:cli"}
		},
		"title unset with text":  func(p *EditPayload) { p.SetTitle = false },
		"body unset with text":   func(p *EditPayload) { p.SetBody = false },
		"title not changed":      func(p *EditPayload) { p.AfterTitle = p.BeforeTitle },
		"body not changed":       func(p *EditPayload) { p.AfterBody = p.BeforeBody },
		"bad title":              func(p *EditPayload) { p.AfterTitle = "a\nb" },
		"body too long":          func(p *EditPayload) { p.AfterBody = strings.Repeat("a", MaxSentBody+1) },
		"body not UTF-8":         func(p *EditPayload) { p.AfterBody = "a\xff" },
		"no writer":              func(p *EditPayload) { p.ProposedBy = "" },
		"before body too long":   func(p *EditPayload) { p.BeforeBody = strings.Repeat("a", MaxSentBody+1) },
		"before body not UTF-8":  func(p *EditPayload) { p.BeforeBody = "a\xff" },
		"before title too long":  func(p *EditPayload) { p.BeforeTitle = strings.Repeat("a", 4*256+1) },
		"before title not UTF-8": func(p *EditPayload) { p.BeforeTitle = "a\xff" },
	} {
		b := a
		change(&b.Edit)
		if _, err := NewEditApproval(b); err == nil {
			t.Errorf("%s: approved", name)
		}
	}
	// The title alone, the body alone.
	b := a
	b.Edit.SetBody, b.Edit.BeforeBody, b.Edit.AfterBody = false, "", ""
	if _, err := NewEditApproval(b); err != nil {
		t.Errorf("title only: %v", err)
	}
	b = a
	b.Edit.SetTitle, b.Edit.BeforeTitle, b.Edit.AfterTitle = false, "", ""
	if _, err := NewEditApproval(b); err != nil {
		t.Errorf("body only: %v", err)
	}
	b.Edit.AfterBody = b.Edit.BeforeBody
	if _, err := NewEditApproval(b); !errors.Is(err, ErrEditUnchanged) {
		t.Errorf("unchanged: %v", err)
	}
}

func TestEditKindOf(t *testing.T) {
	for _, k := range []Kind{KindPush, KindCreatePR, KindRequest, KindReply, KindComment, KindResolve, KindMerge,
		KindSubmitReview, KindPendingReview, KindReviewThread, KindReviewBody, KindUpdatePR} {
		if got := KindOf(ApprovalEdit, k); got != (k == KindUpdatePR) {
			t.Errorf("KindOf(edit_pr, %s) = %v", k, got)
		}
		if k == KindUpdatePR {
			for _, a := range []ApprovalKind{"", ApprovalPublish, ApprovalRespond, ApprovalMerge, ApprovalReview} {
				if KindOf(a, k) {
					t.Errorf("KindOf(%s, update_pr)", a)
				}
			}
		}
	}
}

// The five ways of the read again (design.md 6.1 の 2).
func TestEditCheck(t *testing.T) {
	p := editPayload()
	at := time.Date(2026, 12, 15, 2, 0, 0, 0, time.UTC)
	before := FieldSeen{IsBefore: true}
	after := FieldSeen{IsAfter: true}
	other := FieldSeen{}
	ok := EditSeen{Found: true, NodeID: "PR_7", State: "OPEN", Title: before, Body: before, At: at}
	for name, tc := range map[string]struct {
		p       EditPayload
		s       EditSeen
		outcome Outcome
		decided bool
		msg     string
	}{
		"not found":      {p, EditSeen{}, Moved, true, tEditGone.In(i18n.Default())},
		"other node":     {p, func() EditSeen { s := ok; s.NodeID = "PR_8"; return s }(), Moved, true, tEditGone.In(i18n.Default())},
		"closed":         {p, func() EditSeen { s := ok; s.State = "CLOSED"; return s }(), Moved, true, tEditClosed.In(i18n.Default())},
		"merged":         {p, func() EditSeen { s := ok; s.State = "MERGED"; return s }(), Moved, true, tEditClosed.In(i18n.Default())},
		"all after":      {p, func() EditSeen { s := ok; s.Title, s.Body = after, after; return s }(), Sent, true, ""},
		"title moved":    {p, func() EditSeen { s := ok; s.Title = other; return s }(), Moved, true, tEditMovedTitle.In(i18n.Default())},
		"body moved":     {p, func() EditSeen { s := ok; s.Body = other; return s }(), Moved, true, tEditMovedBody.In(i18n.Default())},
		"both moved":     {p, func() EditSeen { s := ok; s.Title, s.Body = other, other; return s }(), Moved, true, tEditMovedBoth.In(i18n.Default())},
		"partly after":   {p, func() EditSeen { s := ok; s.Title = after; return s }(), Moved, true, tEditPartly.In(i18n.Default())},
		"after and gone": {p, func() EditSeen { s := ok; s.Title, s.Body = after, other; return s }(), Moved, true, tEditPartly.In(i18n.Default())},
		"all before":     {p, ok, 0, false, ""},
		// A field not set is not looked at.
		"title only, body other": {func() EditPayload { q := p; q.SetBody, q.BeforeBody, q.AfterBody = false, "", ""; return q }(),
			func() EditSeen { s := ok; s.Body = other; return s }(), 0, false, ""},
		"title only, after": {func() EditPayload { q := p; q.SetBody, q.BeforeBody, q.AfterBody = false, "", ""; return q }(),
			func() EditSeen { s := ok; s.Title, s.Body = after, other; return s }(), Sent, true, ""},
	} {
		r, decided := EditCheck(tc.p, tc.s, "")
		if decided != tc.decided || (decided && (r.Outcome != tc.outcome || r.Message != tc.msg)) {
			t.Errorf("%s: %+v %v", name, r, decided)
		}
		if name == "all after" && !r.Result.At.Equal(at) {
			t.Errorf("all after: at %v", r.Result.At)
		}
	}
	failed := &Report{Outcome: NotSent, Message: "offline"}
	if r, decided := EditCheck(p, EditSeen{Failed: failed}, ""); !decided || r != *failed {
		t.Errorf("failed read: %+v %v", r, decided)
	}
}

// GitHub changed the pull request's base (#367): the rewrite is thrown away, but only when
// it is not there already, and a pull request gone or closed is said as before.
func TestEditCheckBaseMoved(t *testing.T) {
	p := editPayload()
	before, after, other := FieldSeen{IsBefore: true}, FieldSeen{IsAfter: true}, FieldSeen{}
	on := func(title, body FieldSeen, state, base string) EditSeen {
		return EditSeen{Found: true, NodeID: "PR_7", State: state, Title: title, Body: body, BaseBranch: base}
	}
	for name, tc := range map[string]struct {
		s       EditSeen
		outcome Outcome
		decided bool
	}{
		"same base":                {on(before, before, "OPEN", "feat/lower"), 0, false},
		"base moved":               {on(before, before, "OPEN", "main"), BaseMoved, true},
		"base not read":            {on(before, before, "OPEN", ""), BaseMoved, true},
		"base moved, sent already": {on(after, after, "OPEN", "main"), Sent, true},
		"base moved, text moved":   {on(other, before, "OPEN", "main"), BaseMoved, true},
		"base moved, partly sent":  {on(after, before, "OPEN", "main"), BaseMoved, true},
		"base moved, closed":       {on(before, before, "CLOSED", "main"), Moved, true},
		"base moved, another node": {EditSeen{Found: true, NodeID: "PR_8", State: "OPEN", BaseBranch: "main"}, Moved, true},
	} {
		r, decided := EditCheck(p, tc.s, "feat/lower")
		if decided != tc.decided || (decided && r.Outcome != tc.outcome) {
			t.Errorf("%s: %+v %v", name, r, decided)
		}
		if r.Outcome == BaseMoved && r.Message != tBaseMoved.In(i18n.Default()) {
			t.Errorf("%s: message %q", name, r.Message)
		}
	}
}

func TestBaseCheck(t *testing.T) {
	if r, decided := BaseCheck("main", "main"); decided {
		t.Errorf("same base decided: %+v", r)
	}
	for _, gh := range []string{"release", "", "Main", "main "} {
		r, decided := BaseCheck("main", gh)
		if !decided || r.Outcome != BaseMoved || r.Message == "" {
			t.Errorf("%q: %+v %v", gh, r, decided)
		}
	}
	// It is never applied to one operation: the sender discards it with its approval.
	o := Op{State: Pending}
	if err := o.Apply(Report{Outcome: BaseMoved}, time.Unix(0, 0)); err != ErrNotApplied || o.State != Pending {
		t.Errorf("apply: %v, state %s", err, o.State)
	}
}

func TestTriedAndNote(t *testing.T) {
	if (Op{State: Pending}).Tried() {
		t.Error("a new operation counts as tried")
	}
	for name, o := range map[string]Op{
		"to verify":  {Verify: true},
		"counted":    {Attempts: 1},
		"first sent": {FirstSentAt: time.Unix(1, 0)},
	} {
		if !o.Tried() {
			t.Errorf("%s: not tried", name)
		}
	}
	o := Op{}
	o.Note(strings.Repeat("あ", MaxMessage+10))
	if n := len([]rune(o.Result.Message)); n > MaxMessage {
		t.Errorf("note of %d characters kept", n)
	}
}

func TestEditChangesIn(t *testing.T) {
	a := editPayload()
	if got := EditChangesIn(i18n.En, a, a); len(got) != 0 {
		t.Errorf("same: %v", got)
	}
	b := a
	b.PRNodeID, b.AfterTitle, b.BeforeBody, b.ProposedBy = "PR_8", "x", "y", "user:tui"
	if got := strings.Join(EditChangesIn(i18n.En, a, b), ","); got != "PR,title,body,proposal's writer" {
		t.Errorf("got %q", got)
	}
	b = a
	b.Owner = "OCTO"
	if got := EditChangesIn(i18n.En, a, b); len(got) != 0 {
		t.Errorf("case of the owner: %v", got)
	}
}
