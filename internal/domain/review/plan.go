package review

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/i18n"
)

// A thread's plan and the proposals' versions (openspec/changes/archive/2026-12-22-review-layout
// design-thread.md 3・4・6 章). A plan is how a thread is to be fixed (where and how, or why
// not), never sent to GitHub: one a thread, put by an agent (or the user) and accepted by
// the user, which is the word "fix it this way". An agent may rewrite its plan while it
// waits; once accepted it may not. A proposal rewritten or thrown away keeps its text as a
// version (proposal_versions), so that the numbers go on after a discard.

// ProposalKind is which proposal of a thread: its reply draft or its plan.
type ProposalKind string

const (
	ProposalReply ProposalKind = "reply"
	ProposalPlan  ProposalKind = "plan"
)

// ValidProposalKind reports whether k is one of the kinds.
func ValidProposalKind(k ProposalKind) bool { return k == ProposalReply || k == ProposalPlan }

// PlanState is where a plan is.
type PlanState string

const (
	// PlanWaiting: an agent's plan the user has not accepted yet.
	PlanWaiting PlanState = "waiting"
	// PlanAccepted: accepted by the user (AcceptedAt), or the user's own.
	PlanAccepted PlanState = "accepted"
)

const (
	// MaxPlanBytes is the most a plan may be.
	MaxPlanBytes = 16384
	// MaxProposalVersions is how many versions before the current one a thread keeps of
	// each kind of proposal: past it, the oldest go.
	MaxProposalVersions = 20
)

// ThreadPlan is a row of thread_plans: a thread's plan.
type ThreadPlan struct {
	ThreadID  ThreadID
	ChangeID  ChangeID
	Body      string
	WrittenBy actor.Actor // who wrote it last (the user, once edited)
	Version   int         // the current version, from 1
	State     PlanState
	// RequestID is the request it answers ("" for none).
	RequestID            string
	CreatedAt, UpdatedAt time.Time
	// AcceptedAt and AcceptedBy are when and by whom it was accepted (zero while waiting).
	AcceptedAt time.Time
	AcceptedBy actor.Actor
	// Rewrite is the title and body it proposes, on a thread about them (nil: a plan of a
	// note alone). It is never written through: a changed one is another *Rewrite.
	Rewrite *Rewrite
}

// Waiting reports whether p waits for the user.
func (p ThreadPlan) Waiting() bool { return p.State == PlanWaiting }

// ProposalVersion is a row of proposal_versions: the text of a version of a proposal that
// was rewritten or thrown away.
type ProposalVersion struct {
	ThreadID  ThreadID
	Kind      ProposalKind
	Version   int
	Body      string
	WrittenBy actor.Actor
	CreatedAt time.Time
	// Rewrite is the title and body it proposed, without Base (nil: none).
	Rewrite *Rewrite
}

var (
	tPlanTooLong    = i18n.New("対応案が長すぎます (16 KiB まで)", "the plan is too long (at most 16 KiB)")
	tAcceptedPlan   = i18n.New("受け入れた案は書き換えられません", "an accepted plan cannot be rewritten")
	tPlanWaiting    = i18n.New("受け入れ待ちの対応案があります (受け入れるか捨ててから書きます)", "a plan waits to be accepted (accept or discard it first)")
	tNoPlan         = i18n.New("このスレッドに対応案はありません", "this thread has no plan")
	tProposalMoved  = i18n.New("案が書き直されました。読み直してから選んでください", "the proposal was rewritten: read it again before choosing")
	tPlanDecided    = i18n.New("この対応案はもう受け入れてあります。読み直してから捨ててください", "this plan was accepted already: read it again before throwing it away")
	tNoProposalText = i18n.New("body か plan のどちらかが要ります", "body or plan is needed")

	// ErrPlanTooLong is a plan past MaxPlanBytes.
	ErrPlanTooLong = i18n.Errorf(tPlanTooLong)
	// ErrAcceptedPlan is an agent's rewrite of a plan the user accepted (or wrote).
	ErrAcceptedPlan = i18n.Errorf(tAcceptedPlan)
	// ErrPlanWaiting is the user's plan written over an agent's plan waiting: the user
	// accepts (edited) or discards it, as the version read.
	ErrPlanWaiting = i18n.Errorf(tPlanWaiting)
	// ErrNoPlan is accepting or discarding the plan of a thread that has none.
	ErrNoPlan = i18n.Errorf(tNoPlan)
	// ErrProposalMoved is the user's choice on a proposal of another version than the one
	// read (the agent rewrote it since): nothing changes.
	ErrProposalMoved = i18n.Errorf(tProposalMoved)
	// ErrPlanDecided is throwing away, as one waiting, a plan accepted since the screen was
	// read: the user is asked first about an accepted one, so nothing changes.
	ErrPlanDecided = i18n.Errorf(tPlanDecided)
	// ErrNoProposalText is a draft_reply with neither a body nor a plan.
	ErrNoProposalText = i18n.Errorf(tNoProposalText)
)

// ValidatePlanBody checks a plan: 1 to MaxPlanBytes bytes of valid UTF-8, not only white
// space and characters not seen (blankText), and without NUL.
func ValidatePlanBody(s string) error {
	if len(s) > MaxPlanBytes {
		return ErrPlanTooLong
	}
	if !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
		return ErrNotUTF8
	}
	if blankText(s) {
		return ErrBodyEmpty
	}
	return nil
}

// NextVersion is the number of the next version of a proposal: one past the largest of
// the versions kept (kept) and the current one (cur; 0 for none).
func NextVersion(kept, cur int) int { return max(kept, cur) + 1 }

// WritePlan writes body as by's plan of thread t: cur is the plan there is (nil: none, a
// new one of version next is made). An agent's plan waits for the user; the user's is
// accepted as written. An agent may rewrite only its plan waiting (ErrAcceptedPlan): the
// text before is returned as the version to keep and the plan becomes version next; the
// same text again changes nothing (nil kept, p == *cur). The user may not write over an
// agent's plan waiting (ErrPlanWaiting: EditPlan takes it as the version read); over an
// accepted one the text is changed and the version stays.
func WritePlan(t Thread, cur *ThreadPlan, by actor.Actor, body string, next int, now time.Time) (ThreadPlan, *ProposalVersion, error) {
	if !by.IsUser() && !by.IsAgent() {
		return ThreadPlan{}, nil, actor.ErrUnknownActor
	}
	if t.About != nil {
		return ThreadPlan{}, nil, ErrRewriteOnly
	}
	if err := ValidatePlanBody(body); err != nil {
		return ThreadPlan{}, nil, err
	}
	if cur == nil {
		p := ThreadPlan{ThreadID: t.ID, ChangeID: t.ChangeID, Body: body, WrittenBy: by, Version: next, State: PlanWaiting,
			CreatedAt: now, UpdatedAt: now}
		if by.IsUser() {
			p.State, p.AcceptedAt, p.AcceptedBy = PlanAccepted, now, by
		}
		return p, nil, nil
	}
	p := *cur
	if by.IsUser() {
		if cur.Waiting() {
			return ThreadPlan{}, nil, ErrPlanWaiting
		}
		p.Body, p.WrittenBy, p.UpdatedAt = body, by, now
		return p, nil, nil
	}
	if !cur.Waiting() || cur.WrittenBy.IsUser() {
		return ThreadPlan{}, nil, ErrAcceptedPlan
	}
	if cur.Body == body {
		return p, nil, nil
	}
	kept := cur.versionOf()
	p.Body, p.WrittenBy, p.Version, p.UpdatedAt = body, by, next, now
	return p, &kept, nil
}

// versionOf is p's text as a version to keep.
func (p ThreadPlan) versionOf() ProposalVersion {
	v := ProposalVersion{ThreadID: p.ThreadID, Kind: ProposalPlan, Version: p.Version, Body: p.Body, WrittenBy: p.WrittenBy,
		CreatedAt: p.UpdatedAt}
	if p.Rewrite != nil {
		v.Rewrite = &Rewrite{Title: p.Rewrite.Title, Body: p.Rewrite.Body}
	}
	return v
}

// checkSeen is nil when p waits for the user and is of the version the user read.
func (p ThreadPlan) checkSeen(seen int) error {
	if !p.Waiting() {
		return ErrNotProposal
	}
	if p.Version != seen {
		return ErrProposalMoved
	}
	return nil
}

// AcceptPlan accepts plan p, of body seen and version seenVersion as the user read it, as it
// is (the user's a): ErrProposalMoved when the agent rewrote it since (another version),
// ErrProposalChanged when its text is another under the same version, and nothing changes.
// Its writer stays, and so does UpdatedAt, when its text was written: accepting it does not
// move it in the thread's flow (openspec/changes/local-canvas design-review.md 2.1).
func (p *ThreadPlan) AcceptPlan(by actor.Actor, seen string, seenVersion int, now time.Time) error {
	if err := p.checkSeen(seenVersion); err != nil {
		return err
	}
	if p.Rewrite != nil {
		return ErrNotPlainPlan
	}
	if p.Body != seen {
		return ErrProposalChanged
	}
	p.State, p.AcceptedAt, p.AcceptedBy = PlanAccepted, now, by
	return nil
}

// EditPlan writes body over plan p, of version seen, and so accepts it (the user's e): the
// writer becomes by and the version stays.
func (p *ThreadPlan) EditPlan(by actor.Actor, seen int, body string, now time.Time) error {
	if err := p.checkSeen(seen); err != nil {
		return err
	}
	if p.Rewrite != nil {
		return ErrNotPlainPlan
	}
	if err := ValidatePlanBody(body); err != nil {
		return err
	}
	p.Body, p.WrittenBy = body, by
	p.State, p.AcceptedAt, p.AcceptedBy, p.UpdatedAt = PlanAccepted, now, by, now
	return nil
}

// DiscardPlan checks that plan p, of version seen, may be thrown away (the user's x) and
// is the version to keep of it. An accepted plan may be thrown away too (the user's only:
// actor.OpDiscardPlan), so that the agent can put a new one, but only when the user was
// asked about it as accepted (accepted; else ErrPlanDecided: the screen still showed it
// waiting); the agent still never rewrites an accepted plan (WritePlan).
func (p ThreadPlan) DiscardPlan(seen int, accepted bool) (ProposalVersion, error) {
	if p.Version != seen {
		return ProposalVersion{}, ErrProposalMoved
	}
	if !p.Waiting() && p.Rewrite != nil {
		return ProposalVersion{}, ErrRewriteIn
	}
	if !p.Waiting() && !accepted {
		return ProposalVersion{}, ErrPlanDecided
	}
	return p.versionOf(), nil
}

// ReplyVersionOf is reply draft r's text as a version to keep (rewritten or thrown away).
func ReplyVersionOf(r GHReply) ProposalVersion {
	return ProposalVersion{ThreadID: r.ThreadID, Kind: ProposalReply, Version: max(r.Version, 1), Body: r.Body,
		WrittenBy: r.WrittenBy, CreatedAt: r.UpdatedAt}
}
