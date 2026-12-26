package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/webauthn"
)

// Approving in the browser (openspec/changes/archive/2026-12-07-web-approval design.md 4 章, ADR 0112,
// and the challenge v2 of openspec/changes/archive/2026-12-15-web-anywhere design.md 7 章, ADR 0114): the
// screens the browser shows are bound to their whole fingerprints (ApprovalDigests, the
// approval's own calculation); the passkey signs the SHA-256 of a ChallengeInput naming
// them, a part for each repository; and ApproveVerified approves one screen only when that
// challenge is the one checked, the screen is in its repository's part, and the
// fingerprint made again in the approval's transaction is the one it names.

var (
	// ErrWebApproveNeedsProof is why the approvals of the TUI (ApproveMerge, ApproveLayers, ...)
	// refuse user:web (actor.OpApproveInTUI).
	ErrWebApproveNeedsProof = actor.ErrWebApproveNeedsProof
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
	// challengeVersion is the first value of the whole's JSON (T).
	challengeVersion = "yugao-web-approval/v2"
	// challengePartVersion is the first value of a part's JSON (P_s).
	challengePartVersion = "yugao-web-approval-part/v2"
	// challengeRecordVersion is the first value of what web_approvals keeps (design.md 7.3).
	challengeRecordVersion = "yugao-web-approval-record/v2"
	// MaxWebScreens is how many screens one passkey's check approves, all the
	// repositories' together (design.md 7.1).
	MaxWebScreens = 20
)

// WithScope is the repository (its registration's owner/name) the cross-repo `yugao web`
// opened these use cases for (design.md 3 章の 6): ApproveVerified approves only with its
// part of a challenge, and only when the store's repo_meta names it. Unset (the `yugao
// web` of one repository) the store's repo_meta is the scope.
func (p *Publish) WithScope(scope string) *Publish {
	p.scope = scope
	return p
}

// ApproveInputOf is the approval to publish of screen pv with the screen's values: its
// draft, its task's link unless left out, and its reviewers as picked. The browser's
// screen is the TUI's first choices with the user's picks put on them (ApplyWebPicks,
// #168 design-web.md 2.3); the browser approves these, never values sent with the approval.
func ApproveInputOf(pv readmodel.PublishPreview) ApproveInput {
	link := pv.TaskLink
	if pv.TaskOff {
		link = ""
	}
	in := ApproveInput{Change: pv.ChangeID, Repo: string(pv.Repo), Head: string(pv.Head), Base: string(pv.Base), PushURL: string(pv.PushURL),
		BaseOID: pv.BaseOID, HeadOID: pv.HeadOID, Title: string(pv.Title), Body: string(pv.Body), Draft: pv.Draft, ViewerID: pv.ViewerID,
		Viewer: string(pv.Viewer), RepoID: pv.RepoID, PushRuns: pv.PushRunsOf, TaskLink: link, Again: pv.Reapprove,
		Reviewers: slices.Clone(pv.Reviewers)}
	if s := pv.Stack; s != nil {
		if len(s.Layers) == 1 && !(s.Stack && s.CanStack) {
			// The last of an approval that stopped, put in no stack: a publish_pr.
			l := s.Layers[0]
			l.Stack = nil
			last := ApproveInputOf(l)
			last.lastLayer = true
			return last
		}
		for _, l := range s.Layers {
			l.Stack = nil
			in.Layers = append(in.Layers, ApproveInputOf(l))
		}
		if len(in.Layers) == 0 {
			in.Layers = []ApproveInput{{}} // no layer to approve: refused (planLayers), never as one alone
		}
		if in.Stack = s.Stack && s.CanStack; in.Stack {
			in.AddTo, in.With = s.AddTo, slices.Clone(s.With)
		}
	}
	return in
}

// planOf checks preview (any screen but link_pr's, which has no outbox plan, with the
// screen's values: the TUI's first choices and the browser's picks put on them) before
// the transaction. Whether the writer may approve it is asked before (opOf).
func (p *Publish) planOf(ctx context.Context, preview readmodel.Screen, in planIn) (approvalPlan, error) {
	k, err := kindOfScreen(preview)
	if err != nil {
		return nil, err
	}
	flow, ok := p.screenFlow(k.name)
	if !ok || flow.plan == nil {
		return nil, i18n.Errorf(tBadScreen, preview)
	}
	return flow.plan(ctx, preview, in)
}

// ApprovalDigests is the whole fingerprint (readmodel.ApprovalFingerprint) of what
// approving preview would queue now, by the approval's own calculation, with the change's
// id and the screen's kind: what a screen in the browser is bound to (design.md 4.1). It
// fails as the approval would (ErrChanged when the screen's values are not the store's and
// git's now). Nothing is written.
func (p *Publish) ApprovalDigests(ctx context.Context, by actor.Actor, preview readmodel.Screen) (ChallengeItem, error) {
	op, err := opOf(preview, approvedIn{web: true})
	if err != nil {
		return ChallengeItem{}, err
	}
	if err := actor.Check(by, op); err != nil {
		return ChallengeItem{}, err
	}
	// link_pr has no outbox plan (design.md 5.4): its store stage checked again, and the
	// fingerprint of GitHub as read when the screen was made (the approval reads it again).
	if pv, ok := preview.(readmodel.LinkPreview); ok {
		if p.sync == nil {
			return ChallengeItem{}, ErrLinkNoReader
		}
		if err := p.sync.linkStillOpens(ctx, by, pv); err != nil {
			return ChallengeItem{}, err
		}
		return ChallengeItem{Change: pv.ChangeID, Kind: readmodel.ScreenLink, Fingerprint: pv.Fingerprint}, nil
	}
	// align_base has none either (#367): the same.
	if pv, ok := preview.(readmodel.AlignBasePreview); ok {
		if p.sync == nil {
			return ChallengeItem{}, ErrLinkNoReader
		}
		if err := p.sync.alignStillOpens(ctx, by, pv); err != nil {
			return ChallengeItem{}, err
		}
		return ChallengeItem{Change: pv.ChangeID, Kind: readmodel.ScreenAlignBase, Fingerprint: pv.Fingerprint}, nil
	}
	plan, err := p.planOf(ctx, preview, planIn{now: p.now()})
	if err != nil {
		return ChallengeItem{}, err
	}
	var fp string
	err = p.store.View(ctx, func(tx ReadTx) error {
		ops, _, err := plan.build(ctx, tx, by)
		if err != nil {
			return err
		}
		fp = readmodel.ApprovalFingerprint(ops)
		return nil
	})
	if err != nil {
		return ChallengeItem{}, err
	}
	id, kind := provenScreen(plan)
	return ChallengeItem{Change: id, Kind: kind, Fingerprint: fp}, nil
}

// provenScreen is the change and the kind a passkey's challenge names plan by:
// the operation's change, but for the merge of a stack the one its screen was opened on
// (the operation is the topmost layer's that goes in, which the user's pick moves; the
// fingerprint has every layer).
func provenScreen(plan approvalPlan) (change, kind string) {
	id, kind := plan.screen()
	if m, ok := plan.(*mergePlan); ok && m.pv.Stack != nil {
		return m.pv.ChangeID, kind
	}
	return string(id), kind
}

// ChallengeItem is one screen a passkey's check approves: the change's id, the screen's
// kind (readmodel.Screen*) and its whole fingerprint.
type ChallengeItem struct {
	Change      string
	Kind        string
	Fingerprint string
}

// challengePart is one repository's part of a ChallengeInput (P_s, design.md 7.1).
type challengePart struct {
	nonce string // 32 random bytes, base64url
	scope string // the repository (owner/name)
	items []ChallengeItem
}

// json is the part's JSON: ["yugao-web-approval-part/v2", <nonce>, <scope>,
// [[<change>, <kind>, <whole fingerprint>], …]] (the items in the order of the change's id).
func (pt challengePart) json() ([]byte, error) {
	rows := make([][]string, 0, len(pt.items))
	for _, it := range pt.items {
		rows = append(rows, []string{it.Change, it.Kind, it.Fingerprint})
	}
	return json.Marshal([]any{challengePartVersion, pt.nonce, pt.scope, rows})
}

// ChallengeInput is what the passkey's challenge is the SHA-256 of (design.md 7.1): the
// whole T, the JSON array ["yugao-web-approval/v2", <32 random bytes, base64url>,
// [<SHA-256 of a part's JSON, hex>, …]] (in the order of the hex), over a part P_s for each
// repository. The whole names no repository: only the parts' hashes. Only
// WebProver.NewChallengeInput makes one.
type ChallengeInput struct {
	nonce string
	parts []challengePart // in the order of their scope
}

var fingerprintRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

// check reports whether in is well formed: a part at least, each of a scope no other part's
// is the same as without case, of one screen a change in the change's order, MaxWebScreens
// screens at most in all, of kinds the browser may approve (webKind) and whole fingerprints.
func (in ChallengeInput) check() error {
	if in.nonce == "" || len(in.parts) == 0 {
		return errChallengeInput
	}
	n := 0
	seen := map[string]bool{}
	for _, pt := range in.parts {
		// The scopes compared as GitHub compares owner/name (without case), here without
		// workspace: the parts of acme/API and acme/api are one repository's.
		key := strings.ToLower(pt.scope)
		if pt.nonce == "" || pt.scope == "" || len(pt.items) == 0 || seen[key] {
			return errChallengeInput
		}
		seen[key] = true
		for i, it := range pt.items {
			if it.Change == "" || !fingerprintRE.MatchString(it.Fingerprint) || !webKind(it.Kind) {
				return errChallengeInput
			}
			if i > 0 && pt.items[i-1].Change >= it.Change { // one screen of a change (design.md 4.2)
				return errChallengeInput
			}
		}
		n += len(pt.items)
	}
	if n > MaxWebScreens {
		return errChallengeInput
	}
	return nil
}

// Scopes are the repositories in has a part of, in their order.
func (in ChallengeInput) Scopes() []string {
	out := make([]string, 0, len(in.parts))
	for _, pt := range in.parts {
		out = append(out, pt.scope)
	}
	return out
}

// Items are the screens of scope's part (its scope compared without case).
func (in ChallengeInput) Items(scope string) []ChallengeItem {
	if pt, ok := in.part(scope); ok {
		return slices.Clone(pt.items)
	}
	return nil
}

// part is scope's part (compared without case: check keeps two from being the same so).
func (in ChallengeInput) part(scope string) (challengePart, bool) {
	for _, pt := range in.parts {
		if strings.EqualFold(pt.scope, scope) {
			return pt, true
		}
	}
	return challengePart{}, false
}

// Part is the JSON of scope's part P_s (false when in has none of it, or is not well
// formed).
func (in ChallengeInput) Part(scope string) ([]byte, bool) {
	if in.check() != nil {
		return nil, false
	}
	pt, ok := in.part(scope)
	if !ok {
		return nil, false
	}
	b, err := pt.json()
	return b, err == nil
}

// JSON is the whole T: the JSON array the challenge is the SHA-256 of.
func (in ChallengeInput) JSON() ([]byte, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	sums := make([]string, 0, len(in.parts))
	for _, pt := range in.parts {
		b, err := pt.json()
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(b)
		sums = append(sums, hex.EncodeToString(sum[:]))
	}
	slices.Sort(sums)
	return json.Marshal([]any{challengeVersion, in.nonce, sums})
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

// WebProof is a passkey's check of a ChallengeInput (WebProver.NewWebProof): each of its
// screens may be approved with it once (ApproveVerified).
type WebProof struct {
	input  ChallengeInput
	result webauthn.Result
	json   []byte  // the whole T
	seen   WebSeen // what the page that approves was given whole (seen_proof.go)

	mu   sync.Mutex
	used map[[2]string]bool // by (scope without case, change)
}

// take is the item of change and kind in scope's part of the proof's challenge, used up
// with the part's JSON: a second take of (scope, change) fails. One the page was not given
// whole is ErrNotSeen: every approval in the browser takes its item here, those that queue
// nothing too.
func (w *WebProof) take(scope, change, kind string) (ChallengeItem, []byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	pt, ok := w.input.part(scope)
	if !ok {
		return ChallengeItem{}, nil, ErrNotInChallenge
	}
	key := [2]string{strings.ToLower(pt.scope), change}
	for _, it := range pt.items {
		if it.Change == change && it.Kind == kind && !w.used[key] {
			if !w.seen.has(pt.scope, it) {
				return ChallengeItem{}, nil, ErrNotSeen
			}
			b, err := pt.json()
			if err != nil {
				return ChallengeItem{}, nil, err
			}
			w.used[key] = true
			return it, b, nil
		}
	}
	return ChallengeItem{}, nil, ErrNotInChallenge
}

// partIn reports whether part's SHA-256 is one the whole T lists.
func partIn(whole, part []byte) bool {
	var t []json.RawMessage
	if err := json.Unmarshal(whole, &t); err != nil || len(t) != 3 {
		return false
	}
	var sums []string
	if err := json.Unmarshal(t[2], &sums); err != nil {
		return false
	}
	sum := sha256.Sum256(part)
	return slices.Contains(sums, hex.EncodeToString(sum[:]))
}

// ApproveVerified approves preview (with the screen's values, as ApprovalDigests made
// its fingerprint) for the browser's user, with proof (design.md 7.2). It approves only
// when (1) the part P_s of this repository's scope (WithScope's, else the store's
// repo_meta) is in proof's challenge, its SHA-256 is one the whole T lists, and the
// SHA-256 of T is the challenge the passkey signed; (2) in the approval's transaction the
// store's repo_meta names the scope; and (3) the whole fingerprint made again there, from
// the store and git as they are, is the one P_s names for the screen's change and kind
// (ErrChangedSinceProof otherwise). The operations are recorded approved by user:web,
// signed with the approval key as the TUI's are, and the passkey's result goes in
// web_approvals in the same transaction, with T and P_s (design.md 7.3). A screen the page
// that approves was not given whole (proof's WebSeen) is ErrNotSeen.
func (p *Publish) ApproveVerified(ctx context.Context, by actor.Actor, preview readmodel.Screen, proof *WebProof) ([]outbox.Op, error) {
	op, err := opOf(preview, approvedIn{web: true})
	if err != nil {
		return nil, err
	}
	if err := actor.Check(by, op); err != nil {
		return nil, err
	}
	whole, scope, err := p.webProof(ctx, by, proof)
	if err != nil {
		return nil, err
	}
	if pv, ok := preview.(readmodel.LinkPreview); ok {
		return nil, p.approveLinkVerified(ctx, by, pv, proof, whole, scope)
	}
	if pv, ok := preview.(readmodel.AlignBasePreview); ok {
		return nil, p.approveAlignVerified(ctx, by, pv, proof, whole, scope)
	}
	plan, err := p.planOf(ctx, preview, planIn{now: p.now()})
	if err != nil {
		return nil, err
	}
	change, kind := provenScreen(plan)
	item, rec, err := webTake(proof, whole, scope, change, kind)
	if err != nil {
		return nil, err
	}
	return p.core().queue(ctx, by, plan, proof.given(scope), webCheck(proof, scope, item, rec, plan.at()))
}

// webProof checks by and proof for an approval in the browser: by is user:web, and proof
// proves its challenge (the SHA-256 of T is what the passkey signed). It gives T and the
// scope of this repository (WithScope's, else the store's repo_meta).
func (p *Publish) webProof(ctx context.Context, by actor.Actor, proof *WebProof) ([]byte, string, error) {
	if by != actor.UserWeb {
		return nil, "", ErrWebOnly
	}
	if proof == nil || !proof.result.OK() {
		return nil, "", ErrWebProof
	}
	whole, err := proof.input.JSON()
	if err != nil {
		return nil, "", err
	}
	if sum := sha256.Sum256(whole); !bytes.Equal(whole, proof.json) || !bytes.Equal(sum[:], proof.result.Challenge()) {
		return nil, "", ErrWebProof
	}
	scope := p.scope
	if scope == "" {
		if err := p.store.View(ctx, func(tx ReadTx) error {
			m, _, err := tx.RepoMeta()
			scope = m.Repo()
			return err
		}); err != nil {
			return nil, "", err
		}
		if scope == "" {
			return nil, "", ErrChangedSinceProof
		}
	}
	return whole, scope, nil
}

// webTake takes the item of change and kind from scope's part of proof's challenge (once),
// the part checked to be one T lists: the item, and the record web_approvals keeps of T
// and the part (base64url of its JSON).
func webTake(proof *WebProof, whole []byte, scope, change, kind string) (ChallengeItem, string, error) {
	item, part, err := proof.take(scope, change, kind)
	if err != nil {
		return ChallengeItem{}, "", err
	}
	if !partIn(whole, part) {
		return ChallengeItem{}, "", ErrWebProof
	}
	enc := base64.RawURLEncoding.EncodeToString
	record, err := json.Marshal([]string{challengeRecordVersion, enc(whole), enc(part)})
	if err != nil {
		return ChallengeItem{}, "", err
	}
	return item, enc(record), nil
}

// webCheck is the check, in an approval's transaction, of a screen approved with proof:
// the store's repo_meta names scope, and the whole fingerprint of the operations built is
// item's (ErrChangedSinceProof otherwise); the passkey's result goes in web_approvals with
// rec (webTake's) at at.
func webCheck(proof *WebProof, scope string, item ChallengeItem, rec string, at time.Time) func(Tx, []outbox.Op) error {
	enc := base64.RawURLEncoding.EncodeToString
	return func(tx Tx, ops []outbox.Op) error {
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		if m.Repo() == "" || !strings.EqualFold(m.Repo(), scope) {
			return ErrChangedSinceProof
		}
		if len(ops) == 0 || readmodel.ApprovalFingerprint(ops) != item.Fingerprint {
			return ErrChangedSinceProof
		}
		return tx.InsertWebApproval(outbox.WebApproval{ApprovalID: ops[0].ApprovalID, CredentialID: enc(proof.result.CredentialID()),
			ChallengeInput: rec, ClientDataJSON: enc(proof.result.ClientDataJSON()),
			AuthenticatorData: enc(proof.result.AuthenticatorData()), Signature: enc(proof.result.Signature()),
			CreatedAt: at})
	}
}
