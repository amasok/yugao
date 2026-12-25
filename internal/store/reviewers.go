package store

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// The names an agent proposed to ask to review (openspec/changes/archive/2026-12-05-request-reviewers
// design.md 6 章): changes.proposed_reviewers, a JSON list of strings. Anyone who can write
// the .git directory can write it, so what is read is checked again by the use case
// (review.FilterReviewers) and is never more than a proposal the user approves or not.

// readProposed reads the stored proposals: nil and unread when the value is larger than
// review.MaxProposedBytes or not a list of strings.
func readProposed(s string) (names []string, unread bool) {
	if s == "" {
		return nil, false
	}
	if len(s) > review.MaxProposedBytes {
		return nil, true
	}
	if err := termsafe.Unmarshal([]byte(s), &names); err != nil {
		return nil, true
	}
	return names, false
}

// ProposedReviewers are change id's proposals as stored (not checked yet: the use case
// checks them with review.FilterReviewers). unread: the stored value was not read (larger
// than review.MaxProposedBytes, or not a list of strings); none is used then.
func (t *ReadTx) ProposedReviewers(id review.ChangeID) (names []string, unread bool, err error) {
	return t.proposedReviewers(string(id))
}

// proposedReviewers is ProposedReviewers of the change id an outbox operation names.
func (t *ReadTx) proposedReviewers(id string) (names []string, unread bool, err error) {
	var s string
	if err := t.tx.QueryRowContext(t.ctx, `SELECT proposed_reviewers FROM changes WHERE id = ?`, id).Scan(&s); err != nil {
		return nil, false, notFound(err)
	}
	names, unread = readProposed(s)
	return names, unread, nil
}

// SetProposedReviewers replaces change id's proposals with names (checked by the caller:
// review.ParseReviewers' names, in lower case). An empty list takes them away.
func (t *Tx) SetProposedReviewers(id review.ChangeID, names []string, now time.Time) error {
	if names == nil {
		names = []string{}
	}
	b, err := json.Marshal(names)
	if err != nil {
		return err
	}
	if len(b) > review.MaxProposedBytes {
		return fmt.Errorf("store: the proposals are larger than %d bytes", review.MaxProposedBytes)
	}
	res, err := t.tx.ExecContext(t.ctx, `UPDATE changes SET proposed_reviewers = ?, updated_at = ? WHERE id = ?`, string(b), fmtTime(now), id)
	return affectedOne(res, err)
}

// UseProposals is useProposals for a review request that is no operation of its own (a
// layer's of a publish_stack).
func (t *Tx) UseProposals(id review.ChangeID, asked []string) error {
	return t.useProposals(string(id), asked)
}

// useProposals empties change id's proposals when asked, the names a review request that
// is now done asked, has one of them (design.md 2.2: a proposal is used once). Proposals
// that cannot be read are emptied too.
func (t *Tx) useProposals(id string, asked []string) error {
	names, unread, err := t.proposedReviewers(id)
	if err != nil {
		return err
	}
	used := unread
	for _, n := range names {
		if slices.Contains(asked, strings.ToLower(strings.TrimPrefix(strings.TrimSpace(n), "@"))) {
			used = true
			break
		}
	}
	if !used {
		return nil
	}
	_, err = t.tx.ExecContext(t.ctx, `UPDATE changes SET proposed_reviewers = '[]' WHERE id = ?`, id)
	return err
}
