package outbox

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// Attacks on the approval of a pull request's rewrite (#166, a.5〜a.7).

func markAtEnd(s string) bool { _, ok := MarkerAtEnd(s); return ok }

// Whatever a proposal brings, the body sent has only the markers GitHub's before had, in
// their order, as yugao writes them.
func TestWithInheritedForgeryAttack(t *testing.T) {
	t.Parallel()
	forged := []string{
		markB,
		"<!--yugao:op=BBBBBBBBBBBBBBBBBBBBBB-->",
		"<!-- YUGAO:OP=BBBBBBBBBBBBBBBBBBBBBB -->",
		"<!-- yugao:op=<!-- yugao:op=1 -->BBBBBBBBBBBBBBBBBBBBBB -->",
		"<!-- yu<!--yugao:op=1-->gao:op=BBBBBBBBBBBBBBBBBBBBBB -->",
		"x\n\n" + markB + "\n\n" + markA,
	}
	for _, f := range forged {
		for _, before := range []string{"", "text", "text\n\n" + markA, markA + "\n\n" + markA, "a " + markA + " b " + markA} {
			got := WithInherited(f, before)
			want := review.OwnMarkers(before)
			have := review.OwnMarkers(got)
			if strings.Join(have, ",") != strings.Join(want, ",") {
				t.Errorf("WithInherited(%q, %q) = %q: markers %v, want %v", f, before, got, have, want)
			}
			if strings.Contains(strings.ToLower(got), "bbbbbbbbbbbbbbbbbbbbbb") && !strings.Contains(before, "BBBBBBBBBBBBBBBBBBBBBB") {
				// The token itself may stay as plain text, but not as a marker.
				if review.StripMarkers(review.StripOwnMarkers(got)) != review.StripOwnMarkers(got) {
					t.Errorf("a marker-like left in %q", got)
				}
			}
			if len(want) > 0 && !markAtEnd(got) {
				t.Errorf("the last marker is not at the end: %q", got)
			}
			if len(want) == 0 && got != review.CanonBody(f) {
				t.Errorf("no marker to inherit: %q", got)
			}
		}
	}
	// Taking away: a proposal of an empty body keeps the marker of before.
	if got := WithInherited("", "old\n\n"+markA); got != markA {
		t.Errorf("empty proposal: %q", got)
	}
	if got := WithInherited("", "old"); got != "" {
		t.Errorf("empty on empty: %q", got)
	}
	// A body trailing in white space does not put it between its text and the marker twice.
	if got := WithInherited("x  \n\n", markA); got != "x\n\n"+markA {
		t.Errorf("trailing: %q", got)
	}
}

// Every pair of (approval kind, kind): only edit_pr takes update_pr, and only it.
func TestKindOfEditMatrixAttack(t *testing.T) {
	t.Parallel()
	approvals := []ApprovalKind{ApprovalPublish, ApprovalRespond, ApprovalMerge, ApprovalReview, ApprovalEdit, "", "bogus"}
	kinds := []Kind{KindPush, KindCreatePR, KindReply, KindComment, KindResolve, KindRequest, KindMerge, KindPendingReview,
		KindReviewBody, KindUpdatePR, "", "bogus"}
	for _, a := range approvals {
		for _, k := range kinds {
			got := KindOf(a, k)
			if a == ApprovalEdit {
				if want := k == KindUpdatePR; got != want {
					t.Errorf("KindOf(edit_pr, %q) = %v", k, got)
				}
				continue
			}
			if k == KindUpdatePR && got {
				t.Errorf("KindOf(%q, update_pr) taken", a)
			}
		}
	}
}

// NewEditApproval: only the user approves, whatever its payload says.
func TestNewEditApprovalWriterAttack(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 15, 1, 0, 0, 0, time.UTC)
	for _, by := range []actor.Actor{actor.AgentCLI, actor.Actor("agent:mcp:x"), actor.Actor("agent:mcp:user:tui"), actor.Actor("user:tui "),
		actor.Actor("user:"), actor.Actor("")} {
		a := EditApproval{ChangeID: "chg_1", ApprovalID: "apv_1", ID: "op_1", By: by, At: at, Viewer: Viewer{ID: "U", Login: "me"}, Edit: editPayload()}
		if ops, err := NewEditApproval(a); err == nil {
			// Only an actor the table calls a user may pass.
			if !by.IsUser() {
				t.Errorf("%q approved: %+v", by, ops)
			}
		}
	}
}

// CheckEdit at its bounds and the shapes that are not a rewrite.
func TestCheckEditBoundsAttack(t *testing.T) {
	t.Parallel()
	ok := func(f func(p *EditPayload)) error {
		p := editPayload()
		f(&p)
		return CheckEdit(p)
	}
	for name, f := range map[string]func(p *EditPayload){
		"title of 256":     func(p *EditPayload) { p.AfterTitle = strings.Repeat("題", 256) },
		"body of 65,536":   func(p *EditPayload) { p.AfterBody = strings.Repeat("a", MaxSentBody) },
		"proposed by 200":  func(p *EditPayload) { p.ProposedBy = strings.Repeat("a", 200) },
		"only the title":   func(p *EditPayload) { p.SetBody, p.BeforeBody, p.AfterBody = false, "", "" },
		"only the body":    func(p *EditPayload) { p.SetTitle, p.BeforeTitle, p.AfterTitle = false, "", "" },
		"an empty body":    func(p *EditPayload) { p.AfterBody = "" },
		"before is empty":  func(p *EditPayload) { p.BeforeBody = "" },
		"before of 65,536": func(p *EditPayload) { p.BeforeBody = strings.Repeat("a", MaxSentBody) },
	} {
		if err := ok(f); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, f := range map[string]func(p *EditPayload){
		"title of 257":          func(p *EditPayload) { p.AfterTitle = strings.Repeat("題", 257) },
		"empty title":           func(p *EditPayload) { p.AfterTitle = "" },
		"title with a newline":  func(p *EditPayload) { p.AfterTitle = "a\nb" },
		"body of 65,537":        func(p *EditPayload) { p.AfterBody = strings.Repeat("a", MaxSentBody+1) },
		"before of 65,537":      func(p *EditPayload) { p.BeforeBody = strings.Repeat("a", MaxSentBody+1) },
		"before body not UTF-8": func(p *EditPayload) { p.BeforeBody = "a\xff" },
		"before title too long": func(p *EditPayload) { p.BeforeTitle = strings.Repeat("a", review.MaxSnapshotTitleBytes+1) },
		"body not UTF-8":        func(p *EditPayload) { p.AfterBody = "a\xff" },
		"proposed by 201":       func(p *EditPayload) { p.ProposedBy = strings.Repeat("a", 201) },
		"no proposer":           func(p *EditPayload) { p.ProposedBy = "" },
		"node id empty":         func(p *EditPayload) { p.PRNodeID = "" },
		"number 0":              func(p *EditPayload) { p.Number = 0 },
		"number -1":             func(p *EditPayload) { p.Number = -1 },
		"no owner":              func(p *EditPayload) { p.Owner = "" },
		"no name":               func(p *EditPayload) { p.Name = "" },
		"title kept but before": func(p *EditPayload) { p.SetTitle, p.AfterTitle = false, "x" },
		"body kept but before":  func(p *EditPayload) { p.SetBody, p.BeforeBody = false, "x"; p.AfterBody = "" },
	} {
		if err := ok(f); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
	for name, f := range map[string]func(p *EditPayload){
		"nothing set": func(p *EditPayload) {
			*p = EditPayload{Owner: "o", Name: "n", Number: 1, PRNodeID: "P", ProposedBy: "a"}
		},
		"same title":    func(p *EditPayload) { p.AfterTitle = p.BeforeTitle },
		"same body":     func(p *EditPayload) { p.AfterBody = p.BeforeBody },
		"both the same": func(p *EditPayload) { p.AfterTitle, p.AfterBody = p.BeforeTitle, p.BeforeBody },
		"the same, title": func(p *EditPayload) {
			p.SetBody, p.BeforeBody, p.AfterBody = false, "", ""
			p.AfterTitle = p.BeforeTitle
		},
	} {
		if err := ok(f); !errors.Is(err, ErrEditUnchanged) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The fingerprint tells apart payloads that run together as plain text, and ignores only the
// case of the repository.
func TestEditDigestAmbiguityAttack(t *testing.T) {
	t.Parallel()
	a := editPayload()
	b := a
	// The same characters moved over the border of two fields.
	a.BeforeTitle, a.AfterTitle = "ab", "c"
	b.BeforeTitle, b.AfterTitle = "a", "bc"
	if EditDigest(a, "U") == EditDigest(b, "U") {
		t.Error("a border moved")
	}
	a, b = editPayload(), editPayload()
	b.Owner, b.Name = strings.ToUpper(a.Owner), strings.ToUpper(a.Name)
	if EditDigest(a, "U") != EditDigest(b, "U") {
		t.Error("the case of the repository is part of it")
	}
	b = a
	b.AfterBody += "\r"
	if EditDigest(a, "U") == EditDigest(b, "U") {
		t.Error("a \\r is not part of it")
	}
	b = a
	b.SetTitle = !b.SetTitle
	if EditDigest(a, "U") == EditDigest(b, "U") {
		t.Error("set_title is not part of it")
	}
	if EditDigest(a, "U1") == EditDigest(a, "U2") || EditDigest(a, "U") == EditDigest(a, "u") {
		t.Error("the viewer is not part of it")
	}
}

// EditCheck: every combination of what the read again says.
func TestEditCheckMatrixAttack(t *testing.T) {
	t.Parallel()
	both := editPayload()
	title := editPayload()
	title.SetBody, title.BeforeBody, title.AfterBody = false, "", ""
	body := editPayload()
	body.SetTitle, body.BeforeTitle, body.AfterTitle = false, "", ""
	at := time.Date(2026, 12, 15, 1, 0, 0, 0, time.UTC)
	seen := func(state string, t, b FieldSeen) EditSeen {
		return EditSeen{Found: true, NodeID: "PR_7", State: state, Title: t, Body: b, At: at}
	}
	bef, aft, oth := FieldSeen{IsBefore: true}, FieldSeen{IsAfter: true}, FieldSeen{}
	for _, c := range []struct {
		name    string
		p       EditPayload
		s       EditSeen
		decided bool
		out     Outcome
	}{
		{"both before", both, seen("OPEN", bef, bef), false, Sent},
		{"both after", both, seen("OPEN", aft, aft), true, Sent},
		{"title after, body before", both, seen("OPEN", aft, bef), true, Moved},
		{"title before, body after", both, seen("OPEN", bef, aft), true, Moved},
		{"title after, body other", both, seen("OPEN", aft, oth), true, Moved},
		{"title other", both, seen("OPEN", oth, bef), true, Moved},
		{"both other", both, seen("OPEN", oth, oth), true, Moved},
		{"title only, before", title, seen("OPEN", bef, oth), false, Sent},
		{"title only, after, the body is whatever", title, seen("OPEN", aft, oth), true, Sent},
		{"title only, other", title, seen("OPEN", oth, bef), true, Moved},
		{"body only, before", body, seen("OPEN", oth, bef), false, Sent},
		{"body only, after", body, seen("OPEN", oth, aft), true, Sent},
		{"body only, other", body, seen("OPEN", bef, oth), true, Moved},
		{"closed", both, seen("CLOSED", bef, bef), true, Moved},
		{"merged", both, seen("MERGED", aft, aft), true, Moved},
		{"no state", both, seen("", bef, bef), true, Moved},
		{"lower case open", both, seen("open", bef, bef), true, Moved},
		{"another node", both, EditSeen{Found: true, NodeID: "PR_8", State: "OPEN", Title: bef, Body: bef}, true, Moved},
		{"gone", both, EditSeen{State: "OPEN", NodeID: "PR_7", Title: bef, Body: bef}, true, Moved},
		{"before and after at once (title the same both ways)", title, seen("OPEN", FieldSeen{IsBefore: true, IsAfter: true}, oth), true, Sent},
	} {
		r, decided := EditCheck(c.p, c.s, "")
		if decided != c.decided || (decided && r.Outcome != c.out) {
			t.Errorf("%s: decided %v, %v (%s)", c.name, decided, r.Outcome, r.Message)
		}
		if decided && r.Outcome == Moved && r.Message == "" {
			t.Errorf("%s: held without a reason", c.name)
		}
		if decided && r.Outcome == Sent && !r.Result.At.Equal(at) {
			t.Errorf("%s: sent without the time", c.name)
		}
	}
	// A failed read is its report, even when the rest says it is done.
	rep := Report{Outcome: Retryable, Message: "net"}
	s := seen("OPEN", aft, aft)
	s.Failed = &rep
	if r, decided := EditCheck(both, s, ""); !decided || r.Outcome != Retryable || r.Message != "net" {
		t.Errorf("failed: %+v %v", r, decided)
	}
}

// What differs is told, field by field; nothing differs for the same payload.
func TestEditChangesInAttack(t *testing.T) {
	t.Parallel()
	a := editPayload()
	if got := EditChangesIn(i18n.Ja, a, a); len(got) != 0 {
		t.Errorf("the same: %v", got)
	}
	for name, f := range map[string]func(p *EditPayload){
		"number":    func(p *EditPayload) { p.Number++ },
		"node":      func(p *EditPayload) { p.PRNodeID = "PR_9" },
		"owner":     func(p *EditPayload) { p.Owner = "other" },
		"title set": func(p *EditPayload) { p.SetTitle = false },
		"after":     func(p *EditPayload) { p.AfterBody += "x" },
		"before":    func(p *EditPayload) { p.BeforeBody += "x" },
		"proposer":  func(p *EditPayload) { p.ProposedBy = "user:tui" },
	} {
		b := a
		f(&b)
		if got := EditChangesIn(i18n.Ja, a, b); len(got) == 0 {
			t.Errorf("%s: nothing told", name)
		}
	}
	b := a
	b.Owner = strings.ToUpper(a.Owner)
	if got := EditChangesIn(i18n.Ja, a, b); len(got) != 0 {
		t.Errorf("a case: %v", got)
	}
}
