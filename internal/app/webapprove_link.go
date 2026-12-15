package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The browser's approval of link_pr (#169, openspec/changes/archive/2026-12-15-link-own-pr design.md 5.4): no
// operation goes in the outbox; the link is signed by link_pr's core (Sync.approveLink) on
// the fingerprint the passkey's challenge names, and the passkey's result goes in
// web_approvals (kind link_pr) in the same transaction.

// approveLinkVerified is ApproveVerified of the screen link_pr pv, its proof's whole T and
// the scope already checked: the item of pv's change and link_pr in the scope's part is
// taken, and the core compares GitHub read again with that item's fingerprint (not pv's).
func (p *Publish) approveLinkVerified(ctx context.Context, by actor.Actor, pv readmodel.LinkPreview, proof *WebProof,
	whole []byte, scope string) error {
	if p.sync == nil {
		return ErrLinkNoReader
	}
	if _, err := review.ParseChangeID(pv.ChangeID); err != nil {
		return ErrNotInChallenge
	}
	item, part, err := proof.take(scope, pv.ChangeID, readmodel.ScreenLink)
	if err != nil {
		return err
	}
	if !partIn(whole, part) {
		return ErrWebProof
	}
	enc := base64.RawURLEncoding.EncodeToString
	rec, err := json.Marshal([]string{challengeRecordVersion, enc(whole), enc(part)})
	if err != nil {
		return err
	}
	err = p.sync.approveLink(ctx, by, pv, item.Fingerprint, func(tx Tx, approvalID string, at time.Time) error {
		m, _, err := tx.RepoMeta()
		if err != nil {
			return err
		}
		if m.Repo() == "" || !strings.EqualFold(m.Repo(), scope) {
			return ErrChangedSinceProof
		}
		return tx.InsertWebApproval(outbox.WebApproval{ApprovalID: approvalID, Kind: outbox.WebKindLinkPR,
			Fingerprint: item.Fingerprint, CredentialID: enc(proof.result.CredentialID()), ChallengeInput: enc(rec),
			ClientDataJSON: enc(proof.result.ClientDataJSON()), AuthenticatorData: enc(proof.result.AuthenticatorData()),
			Signature: enc(proof.result.Signature()), CreatedAt: at})
	})
	// What the core found changed is what changed since the passkey's check.
	if errors.Is(err, ErrChanged) && !errors.Is(err, ErrChangedSinceProof) {
		return ErrChangedSinceProof
	}
	return err
}

// SyncLinked syncs the change change names right after the browser approved its link_pr
// (design.md 5.4): by is user:web, and only a published change linked by an approved
// proposal is synced (the browser's syncs are its approvals' only). A sync that fails after
// the link was made is a *LinkedSyncError: the approval stands.
func (p *Publish) SyncLinked(ctx context.Context, by actor.Actor, change string) (readmodel.SyncResult, error) {
	if by != actor.UserWeb {
		return readmodel.SyncResult{}, ErrWebOnly
	}
	if p.sync == nil {
		return readmodel.SyncResult{}, ErrLinkNoReader
	}
	id, err := storedChange(change)
	if err != nil {
		return readmodel.SyncResult{}, err
	}
	return p.sync.syncLinked(ctx, by, id)
}
