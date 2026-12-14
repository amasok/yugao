package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/webauthn"
)

// Approving in the browser (openspec/changes/archive/2026-12-07-web-approval design.md 4 章, ADR 0112): the
// screens the browser shows are bound to their whole fingerprints (ApprovalDigests, the
// approval's own calculation); the passkey signs the SHA-256 of a ChallengeInput naming
// them; and ApproveVerified approves one screen only when that challenge is the one
// checked, the screen is in it, and the fingerprint made again in the approval's
// transaction is the one it names.

var (
	// ErrWebOnly: ApproveVerified is the browser's approval (user:web) only.
	ErrWebOnly = i18n.Errorf(tWebOnly)
	// ErrWebProof: the passkey's result does not prove this challenge.
	ErrWebProof = i18n.Errorf(tWebProof)
	// ErrNotInChallenge: the screen is not one the passkey's challenge names, or it was
	// approved with it already.
	ErrNotInChallenge = i18n.Errorf(tNotInChallenge)
	// ErrChangedSinceProof: what the screen approves changed after the passkey's check.
	ErrChangedSinceProof = i18n.Errorf(tChangedSinceProof, ErrChanged)
	// ErrNoWebCredentials: no passkey's file to check the sign count with.
	ErrNoWebCredentials = i18n.Errorf(tNoWebCredentials)
	// errChallengeInput: a ChallengeInput that is not well formed.
	errChallengeInput = i18n.Errorf(tChallengeInput)
)

const (
	// challengeVersion is the first value of a ChallengeInput's JSON.
	challengeVersion = "yugao-web-approval/v1"
	// MaxWebScreens is how many screens one passkey's check approves (design.md 4.2).
	MaxWebScreens = 20
)

// WithWebCredentials gives the passkeys registered for approving in the browser: their
// sign count is raised by NewWebProof.
func (p *Publish) WithWebCredentials(c WebCredentials) *Publish {
	p.webCreds = c
	return p
}

// ApproveInputOf is the approval to publish of screen pv with the TUI's first choices
// (spec pr-publish「確認の画面の初めの選択と見せ方」): its draft, its task's link unless
// left out to begin with, and its reviewers as picked to begin with. The browser approves
// these, never values of its own.
func ApproveInputOf(pv readmodel.PublishPreview) ApproveInput {
	link := pv.TaskLink
	if pv.TaskOff {
		link = ""
	}
	return ApproveInput{Change: pv.ChangeID, Repo: string(pv.Repo), Head: string(pv.Head), Base: string(pv.Base), PushURL: string(pv.PushURL),
		BaseOID: pv.BaseOID, HeadOID: pv.HeadOID, Title: string(pv.Title), Body: string(pv.Body), Draft: pv.Draft, ViewerID: pv.ViewerID,
		Viewer: string(pv.Viewer), RepoID: pv.RepoID, PushRuns: pv.PushRunsOf, TaskLink: link, Again: pv.Reapprove,
		Reviewers: slices.Clone(pv.Reviewers)}
}

// screenPlan is the approval of one confirmation screen: its kind (readmodel.Screen*),
// the change's id, the operation the writer must be allowed, and its plan.
type screenPlan struct {
	kind   string
	change string
	op     actor.Op
	plan   approvalPlan
}

// planOf checks preview (a readmodel.PublishPreview, RespondPreview, MergePreview or
// ReviewPreview, with the TUI's first choices) before the transaction.
func (p *Publish) planOf(ctx context.Context, preview any) (screenPlan, error) {
	switch pv := preview.(type) {
	case readmodel.PublishPreview:
		pl, err := p.planPublish(ctx, ApproveInputOf(pv))
		if err != nil {
			return screenPlan{}, err
		}
		return screenPlan{readmodel.ScreenPublish, string(pl.id), actor.OpApprove, pl}, nil
	case readmodel.RespondPreview:
		pl, err := p.planRespond(ctx, pv)
		if err != nil {
			return screenPlan{}, err
		}
		return screenPlan{readmodel.ScreenRespond, string(pl.id), actor.OpApproveRespond, pl}, nil
	case readmodel.MergePreview:
		pl, err := p.planMerge(ctx, pv)
		if err != nil {
			return screenPlan{}, err
		}
		return screenPlan{readmodel.ScreenMerge, string(pl.id), actor.OpApproveMerge, pl}, nil
	case readmodel.ReviewPreview:
		pl, err := p.planReview(ctx, pv)
		if err != nil {
			return screenPlan{}, err
		}
		return screenPlan{readmodel.ScreenReview, string(pl.id), actor.OpApproveReview, pl}, nil
	}
	return screenPlan{}, i18n.Errorf(tBadScreen, preview)
}

// opOf is the operation approving preview needs (before anything is read).
func opOf(preview any) (actor.Op, error) {
	switch preview.(type) {
	case readmodel.PublishPreview:
		return actor.OpApprove, nil
	case readmodel.RespondPreview:
		return actor.OpApproveRespond, nil
	case readmodel.MergePreview:
		return actor.OpApproveMerge, nil
	case readmodel.ReviewPreview:
		return actor.OpApproveReview, nil
	}
	return "", i18n.Errorf(tBadScreen, preview)
}

// ApprovalDigests is the whole fingerprint (readmodel.ApprovalFingerprint) of what
// approving preview would queue now, by the approval's own calculation, with the change's
// id and the screen's kind: what a screen in the browser is bound to (design.md 4.1). It
// fails as the approval would (ErrChanged when the screen's values are not the store's and
// git's now). Nothing is written.
func (p *Publish) ApprovalDigests(ctx context.Context, by actor.Actor, preview any) (ChallengeItem, error) {
	op, err := opOf(preview)
	if err != nil {
		return ChallengeItem{}, err
	}
	if err := actor.Check(by, op); err != nil {
		return ChallengeItem{}, err
	}
	sp, err := p.planOf(ctx, preview)
	if err != nil {
		return ChallengeItem{}, err
	}
	var fp string
	err = p.store.View(ctx, func(tx ReadTx) error {
		ops, _, err := sp.plan.build(ctx, tx, by)
		if err != nil {
			return err
		}
		fp = readmodel.ApprovalFingerprint(ops)
		return nil
	})
	if err != nil {
		return ChallengeItem{}, err
	}
	return ChallengeItem{Change: sp.change, Kind: sp.kind, Fingerprint: fp}, nil
}

// ChallengeItem is one screen a passkey's check approves: the change's id, the screen's
// kind (readmodel.Screen*) and its whole fingerprint.
type ChallengeItem struct {
	Change      string
	Kind        string
	Fingerprint string
}

// ChallengeInput is what the passkey's challenge is the SHA-256 of (design.md 4.2): the
// JSON array ["yugao-web-approval/v1", <32 random bytes, base64url>, <the repository,
// owner/name>, [[<change>, <kind>, <whole fingerprint>], …]], the items in the order of
// the change's id. Only NewChallengeInput makes one.
type ChallengeInput struct {
	nonce string
	repo  string
	items []ChallengeItem
}

var fingerprintRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

// NewChallengeInput is the challenge's input for items of repository repo (owner/name),
// with a new random value (from the use cases' source of randomness). It fails on no
// items, more than MaxWebScreens, two of one change, an unknown kind or a fingerprint that
// is not one.
func (p *Publish) NewChallengeInput(repo string, items []ChallengeItem) (ChallengeInput, error) {
	var b [32]byte
	if _, err := io.ReadFull(p.rand, b[:]); err != nil {
		return ChallengeInput{}, err
	}
	in := ChallengeInput{nonce: base64.RawURLEncoding.EncodeToString(b[:]), repo: repo, items: slices.Clone(items)}
	slices.SortFunc(in.items, func(a, b ChallengeItem) int { return strings.Compare(a.Change, b.Change) })
	if err := in.check(); err != nil {
		return ChallengeInput{}, err
	}
	return in, nil
}

// check reports whether in is well formed.
func (in ChallengeInput) check() error {
	if in.nonce == "" || in.repo == "" || len(in.items) == 0 || len(in.items) > MaxWebScreens {
		return errChallengeInput
	}
	for i, it := range in.items {
		if it.Change == "" || !fingerprintRE.MatchString(it.Fingerprint) ||
			!slices.Contains([]string{readmodel.ScreenPublish, readmodel.ScreenRespond, readmodel.ScreenMerge, readmodel.ScreenReview}, it.Kind) {
			return errChallengeInput
		}
		if i > 0 && in.items[i-1].Change >= it.Change { // one screen of a change (design.md 4.2)
			return errChallengeInput
		}
	}
	return nil
}

// Items are the screens in.
func (in ChallengeInput) Items() []ChallengeItem { return slices.Clone(in.items) }

// JSON is in as the JSON array the challenge is the SHA-256 of.
func (in ChallengeInput) JSON() ([]byte, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	rows := make([][]string, 0, len(in.items))
	for _, it := range in.items {
		rows = append(rows, []string{it.Change, it.Kind, it.Fingerprint})
	}
	return json.Marshal([]any{challengeVersion, in.nonce, in.repo, rows})
}

// Challenge is the passkey's challenge for in: the SHA-256 of its JSON.
func (in ChallengeInput) Challenge() ([]byte, error) {
	b, err := in.JSON()
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	return sum[:], nil
}

// WebProof is a passkey's check of a ChallengeInput (NewWebProof): each of its screens may
// be approved with it once (ApproveVerified).
type WebProof struct {
	input  ChallengeInput
	result webauthn.Result
	json   []byte

	mu   sync.Mutex
	used map[string]bool // by change
}

// NewWebProof binds result, an assertion webauthn.VerifyAssertion checked, to input, the
// challenge's input it was made for: the challenge signed must be input's. The key's sign
// count is saved first (WebCredentials.RaiseSignCount, under the file's lock): when that
// fails (the key was removed meanwhile, or another approval with the same count went
// first) there is no proof and nothing is approved.
func (p *Publish) NewWebProof(result webauthn.Result, input ChallengeInput) (*WebProof, error) {
	if !result.OK() {
		return nil, ErrWebProof
	}
	b, err := input.JSON()
	if err != nil {
		return nil, err
	}
	if sum := sha256.Sum256(b); !bytes.Equal(sum[:], result.Challenge()) {
		return nil, ErrWebProof
	}
	if p.webCreds == nil {
		return nil, ErrNoWebCredentials
	}
	// One proof a challenge: taken before the sign count, whatever comes of it.
	p.webMu.Lock()
	if p.webProved == nil {
		p.webProved = map[string]bool{}
	}
	ch := string(result.Challenge())
	again := p.webProved[ch]
	p.webProved[ch] = true
	p.webMu.Unlock()
	if again {
		return nil, ErrWebProof
	}
	if err := p.webCreds.RaiseSignCount(result.CredentialID(), result.SignCount()); err != nil {
		return nil, err
	}
	return &WebProof{input: input, result: result, json: b, used: map[string]bool{}}, nil
}

// take is the item of change and kind in the proof's challenge, used up: a second take of
// the change fails.
func (w *WebProof) take(change, kind string) (ChallengeItem, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, it := range w.input.items {
		if it.Change == change && it.Kind == kind && !w.used[change] {
			w.used[change] = true
			return it, nil
		}
	}
	return ChallengeItem{}, ErrNotInChallenge
}

// ApproveVerified approves preview (with the TUI's first choices, as ApprovalDigests made
// its fingerprint) for the browser's user, with proof (design.md 4.3). It approves only
// when (1) the SHA-256 of proof's ChallengeInput is the challenge the passkey signed,
// (2) the screen's change and kind are in it, and (3) the whole fingerprint made again in
// the approval's transaction, from the store and git as they are, is the one it names
// (ErrChangedSinceProof otherwise); the repository must be the one it names too. The
// operations are recorded approved by user:web, signed with the approval key as the TUI's
// are, and the passkey's result goes in web_approvals in the same transaction.
func (p *Publish) ApproveVerified(ctx context.Context, by actor.Actor, preview any, proof *WebProof) ([]outbox.Op, error) {
	op, err := opOf(preview)
	if err != nil {
		return nil, err
	}
	if err := actor.Check(by, op); err != nil {
		return nil, err
	}
	if by != actor.UserWeb {
		return nil, ErrWebOnly
	}
	if proof == nil || !proof.result.OK() {
		return nil, ErrWebProof
	}
	b, err := proof.input.JSON()
	if err != nil {
		return nil, err
	}
	if sum := sha256.Sum256(b); !bytes.Equal(b, proof.json) || !bytes.Equal(sum[:], proof.result.Challenge()) {
		return nil, ErrWebProof
	}
	sp, err := p.planOf(ctx, preview)
	if err != nil {
		return nil, err
	}
	item, err := proof.take(sp.change, sp.kind)
	if err != nil {
		return nil, err
	}
	enc := base64.RawURLEncoding.EncodeToString
	return p.core().queue(ctx, by, sp.plan, func(tx Tx, ops []outbox.Op) error {
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		if m.Repo() == "" || !strings.EqualFold(m.Repo(), proof.input.repo) {
			return ErrChangedSinceProof
		}
		if len(ops) == 0 || readmodel.ApprovalFingerprint(ops) != item.Fingerprint {
			return ErrChangedSinceProof
		}
		return tx.InsertWebApproval(outbox.WebApproval{ApprovalID: ops[0].ApprovalID, CredentialID: enc(proof.result.CredentialID()),
			ChallengeInput: enc(b), ClientDataJSON: enc(proof.result.ClientDataJSON()),
			AuthenticatorData: enc(proof.result.AuthenticatorData()), Signature: enc(proof.result.Signature()),
			CreatedAt: sp.plan.at()})
	})
}
