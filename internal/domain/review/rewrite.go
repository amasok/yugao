package review

import (
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// The plans of the threads on a pull request's title and body (#253,
// openspec/changes/archive/2026-12-23-body-threads design.md 4 章): a plan with the whole title and body it
// proposes. Accepting one rewrites them at once, so only what the user was shown may be
// accepted, and only on the very texts it was made on.

// Rewrite is the title and the body a plan proposes, whole. A nil field is left as it is.
type Rewrite struct {
	Title, Body *string
	// Base is TextsDigest of the texts it was made on ("" in a version kept).
	Base string
}

// same reports whether r and o propose the same on the same texts.
func (r Rewrite) same(o Rewrite) bool {
	return r.Base == o.Base && sameText(r.Title, o.Title) && sameText(r.Body, o.Body)
}

func sameText(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// RewriteSeen is a proposed rewrite as the user's screen showed it.
type RewriteSeen struct {
	Version int
	Note    string
	Rewrite Rewrite
}

var (
	tRewriteOnly = i18n.New("題・本文のスレッドには、説明だけの対応案は置けません。new_title か new_body に全文を、base に読んだ指紋を添えてください (話すだけなら post_message)",
		"a thread about the title or the body takes no plan of a note alone: give the whole text in new_title or new_body, and base as read (to talk only, post_message)")
	tRewriteElsewhere = i18n.New("題・本文の書き換え案は、題か本文のスレッドにだけ置けます",
		"a rewrite of the title or body goes only on a thread about them")
	tRewriteResolved = i18n.New("このスレッドは解決済みなので、書き換え案は置けません。ユーザーが続きを書くと開き直ります",
		"this thread is resolved, so no rewrite can be put on it; it opens again when the user writes in it")
	tRewriteSame   = i18n.New("題も本文も今と変わっていません", "neither the title nor the body changes")
	tRewriteIn     = i18n.New("受け入れた書き換え案は、もう題・本文に入っています。直すのは e です", "an accepted rewrite is in the title and body already; e edits them")
	tNotPlainPlan  = i18n.New("これは題・本文の書き換え案です。読み直してから選んでください", "this is a rewrite of the title or body: read it again before choosing")
	tNoRewriteText = i18n.New("new_title か new_body のどちらかが要ります", "new_title or new_body is needed")

	// ErrRewriteOnly is a plan without a rewrite on a thread about the title or the body.
	ErrRewriteOnly = i18n.Errorf(tRewriteOnly)
	// ErrRewriteElsewhere is a rewrite on any other thread.
	ErrRewriteElsewhere = i18n.Errorf(tRewriteElsewhere)
	// ErrRewriteResolved is a rewrite put on a thread the user is done with.
	ErrRewriteResolved = i18n.Errorf(tRewriteResolved)
	// ErrRewriteSame is a rewrite that changes neither text.
	ErrRewriteSame = i18n.Errorf(tRewriteSame)
	// ErrRewriteIn is throwing away a rewrite accepted already.
	ErrRewriteIn = i18n.Errorf(tRewriteIn)
	// ErrNotPlainPlan is accepting as a plan of a note what also rewrites the title or body.
	ErrNotPlainPlan = i18n.Errorf(tNotPlainPlan)
	// ErrNoRewriteText is a rewrite with neither text given.
	ErrNoRewriteText = i18n.Errorf(tNoRewriteText)
)

// CheckRewrite is title and body (nil: not given) as they may be written: the title checked
// as it is, the body NormalizeNL'd and CanonBody'd, then checked. safe is termsafe.Safe:
// what it refuses is ErrEditUnsafe.
func CheckRewrite(title, body *string, safe func(string) bool) (t, b *string, err error) {
	if title != nil {
		s := *title
		if err := ValidateTitle(s); err != nil {
			return nil, nil, err
		}
		if safe == nil || !safe(s) {
			return nil, nil, ErrEditUnsafe
		}
		t = &s
	}
	if body != nil {
		s, canon := CanonBodyOK(NormalizeNL(*body))
		if err := ValidateDescription(s); err != nil {
			return nil, nil, err
		}
		if !canon || safe == nil || !safe(s) {
			return nil, nil, ErrEditUnsafe
		}
		b = &s
	}
	return t, b, nil
}

// changeOf is the rewrite of now to title and body: a text the same as now's is left out
// before it is checked (GitHub's own may be one yugao would not write), the others are
// checked (CheckRewrite). ErrRewriteSame when nothing is left.
func changeOf(title, body *string, now BodyTexts, safe func(string) bool) (Rewrite, error) {
	if title != nil && *title == now.Title {
		title = nil
	}
	if body != nil && CanonBody(NormalizeNL(*body)) == CanonBody(NormalizeNL(now.Body)) {
		body = nil
	}
	if title == nil && body == nil {
		return Rewrite{}, ErrRewriteSame
	}
	t, b, err := CheckRewrite(title, body, safe)
	if err != nil {
		return Rewrite{}, err
	}
	return Rewrite{Title: t, Body: b, Base: TextsDigest(now)}, nil
}

// WriteRewrite writes rw, with note telling what it changes, as the agent by's plan of
// thread t, about the title or the body, whose texts are now: cur is the plan there is (nil:
// none) and next the number of a new version. It waits for the user. Made on other texts
// than now's it is ErrBodyMoved. The same as cur waiting changes nothing (nil kept, p ==
// *cur). Unlike a plan of a note (WritePlan), an accepted one may be followed by another
// while the thread is open: what was accepted is in the texts already. The version before
// is returned to be kept.
func WriteRewrite(t Thread, cur *ThreadPlan, by actor.Actor, note string, rw Rewrite, now BodyTexts, next int, at time.Time,
	safe func(string) bool) (ThreadPlan, *ProposalVersion, error) {
	switch {
	case !by.IsAgent():
		return ThreadPlan{}, nil, actor.ErrAgentOnly
	case t.About == nil:
		return ThreadPlan{}, nil, ErrRewriteElsewhere
	case t.State == ThreadResolved:
		return ThreadPlan{}, nil, ErrRewriteResolved
	}
	if err := ValidatePlanBody(note); err != nil {
		return ThreadPlan{}, nil, err
	}
	if rw.Base != TextsDigest(now) {
		return ThreadPlan{}, nil, ErrBodyMoved
	}
	made, err := changeOf(rw.Title, rw.Body, now, safe)
	if err != nil {
		return ThreadPlan{}, nil, err
	}
	p := ThreadPlan{ThreadID: t.ID, ChangeID: t.ChangeID, CreatedAt: at}
	var kept *ProposalVersion
	if cur != nil {
		if cur.Waiting() && cur.Body == note && cur.Rewrite != nil && cur.Rewrite.same(made) {
			return *cur, nil, nil
		}
		v := cur.versionOf()
		kept, p.CreatedAt = &v, cur.CreatedAt
	}
	p.Body, p.Rewrite, p.WrittenBy, p.Version, p.State, p.UpdatedAt = note, &made, by, next, PlanWaiting, at
	return p, kept, nil
}

// checkRewriteSeen is nil when p is a rewrite waiting for the user, is what seen shows, and
// both are made on the texts now.
func (p ThreadPlan) checkRewriteSeen(seen RewriteSeen, now BodyTexts) error {
	if err := p.checkSeen(seen.Version); err != nil {
		return err
	}
	if p.Rewrite == nil || p.Body != seen.Note || !p.Rewrite.same(seen.Rewrite) {
		return ErrProposalChanged
	}
	if p.Rewrite.Base != TextsDigest(now) {
		return ErrBodyMoved
	}
	return nil
}

// AcceptRewrite accepts the rewrite p as it is, as the user was shown it (seen), on the
// texts now (the user's a): another version is ErrProposalMoved, other text under the same
// version ErrProposalChanged, other texts now than it was made on ErrBodyMoved. The texts
// are checked again, and one that would not be written as shown is refused. The caller
// writes p.Rewrite's texts.
func (p *ThreadPlan) AcceptRewrite(by actor.Actor, seen RewriteSeen, now BodyTexts, at time.Time, safe func(string) bool) error {
	if err := p.checkRewriteSeen(seen, now); err != nil {
		return err
	}
	made, err := changeOf(p.Rewrite.Title, p.Rewrite.Body, now, safe)
	if err != nil {
		return err
	}
	if !made.same(*p.Rewrite) {
		return ErrEditUnsafe
	}
	p.State, p.AcceptedAt, p.AcceptedBy = PlanAccepted, at, by
	return nil
}

// EditRewrite accepts the rewrite p, shown as seen, with title and body as the user edited
// them (the user's e), under the same checks as AcceptRewrite. The user's text is version
// next, so that both it and the agent's, returned to be kept, have a number of their own.
func (p *ThreadPlan) EditRewrite(by actor.Actor, seen RewriteSeen, title, body string, now BodyTexts, next int, at time.Time,
	safe func(string) bool) (ProposalVersion, error) {
	if err := p.checkRewriteSeen(seen, now); err != nil {
		return ProposalVersion{}, err
	}
	made, err := changeOf(&title, &body, now, safe)
	if err != nil {
		return ProposalVersion{}, err
	}
	kept := p.versionOf()
	p.Rewrite, p.WrittenBy, p.Version = &made, by, next
	p.State, p.AcceptedAt, p.AcceptedBy, p.UpdatedAt = PlanAccepted, at, by, at
	return kept, nil
}
