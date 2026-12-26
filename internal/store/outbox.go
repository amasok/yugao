package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// The outbox's rows (design.md 2 章). The payload and the result are JSON; what is read of
// them goes through termsafe.Unmarshal.

const opCols = `id, change_id, approval_id, approval_kind, seq, kind, target, payload, digest, approved_by, approved_at,
  viewer_id, viewer_login, state, verify, marker, attempts, first_sent_at, result, signature, created_at, updated_at`

// readApprovalKind is the approval kind of a row: one of the first stage, which had none,
// is publish_pr's. Only here is "" read so. SignedMessage gives the same bytes for both, so
// the signatures of those rows still check.
func readApprovalKind(s string) outbox.ApprovalKind {
	if s == "" {
		return outbox.ApprovalPublish
	}
	return outbox.ApprovalKind(s)
}

func scanOp(sc interface{ Scan(...any) error }) (outbox.Op, error) {
	var o outbox.Op
	var akind, kind, payload, by, approvedAt, state, createdAt, updatedAt string
	var target, marker, firstSent, result sql.NullString
	var verify int
	err := sc.Scan(&o.ID, &o.ChangeID, &o.ApprovalID, &akind, &o.Seq, &kind, &target, &payload, &o.Digest, &by, &approvedAt,
		&o.Viewer.ID, &o.Viewer.Login, &state, &verify, &marker, &o.Attempts, &firstSent, &result, &o.Signature, &createdAt, &updatedAt)
	if err != nil {
		return o, notFound(err)
	}
	o.ApprovalKind, o.Target = readApprovalKind(akind), target.String
	o.Kind, o.ApprovedBy, o.State, o.Verify, o.Marker = outbox.Kind(kind), actor.Actor(by), outbox.State(state), verify != 0, marker.String
	o.ApprovedAt, o.CreatedAt, o.UpdatedAt = parseTime(approvedAt), parseTime(createdAt), parseTime(updatedAt)
	if firstSent.Valid {
		o.FirstSentAt = parseTime(firstSent.String)
	}
	switch {
	case !outbox.KindOf(o.ApprovalKind, o.Kind):
		err = fmt.Errorf("store: an operation of kind %q in an approval of kind %q", kind, akind)
	case o.ApprovalKind == outbox.ApprovalRespond:
		o.Respond = &outbox.RespondPayload{}
		err = termsafe.Unmarshal([]byte(payload), o.Respond)
	case o.ApprovalKind == outbox.ApprovalMerge:
		o.Merge = &outbox.MergePayload{}
		err = termsafe.Unmarshal([]byte(payload), o.Merge)
	case o.ApprovalKind == outbox.ApprovalPublishStack:
		o.PublishStack = &outbox.PublishStackPayload{}
		err = termsafe.Unmarshal([]byte(payload), o.PublishStack)
	case o.ApprovalKind == outbox.ApprovalReview:
		o.Review = &outbox.ReviewPayload{}
		err = termsafe.Unmarshal([]byte(payload), o.Review)
	case o.ApprovalKind == outbox.ApprovalEdit:
		o.Edit = &outbox.EditPayload{}
		err = termsafe.Unmarshal([]byte(payload), o.Edit)
	case o.ApprovalKind == outbox.ApprovalArtifact:
		o.Artifact = &outbox.ArtifactPayload{}
		err = termsafe.Unmarshal([]byte(payload), o.Artifact)
	case o.Kind == outbox.KindRequest: // publish_pr's (KindOf allows no other)
		o.Request = &outbox.RequestPayload{}
		err = termsafe.Unmarshal([]byte(payload), o.Request)
	case o.Kind == outbox.KindPush:
		o.Push = &outbox.PushPayload{}
		err = termsafe.Unmarshal([]byte(payload), o.Push)
	case o.Kind == outbox.KindCreatePR:
		o.Create = &outbox.CreatePayload{}
		err = termsafe.Unmarshal([]byte(payload), o.Create)
	default:
		err = fmt.Errorf("store: an operation of kind %q", kind)
	}
	if err != nil {
		return o, fmt.Errorf("store: the payload of %s: %w", o.ID, err)
	}
	if result.Valid && result.String != "" {
		if err := termsafe.Unmarshal([]byte(result.String), &o.Result); err != nil {
			return o, fmt.Errorf("store: the result of %s: %w", o.ID, err)
		}
	}
	return o, nil
}

func opPayload(o outbox.Op) (string, error) {
	var v any
	switch {
	case o.ApprovalKind == "" || !outbox.KindOf(o.ApprovalKind, o.Kind):
		return "", fmt.Errorf("store: an operation of kind %q in an approval of kind %q", o.Kind, o.ApprovalKind)
	case o.ApprovalKind == outbox.ApprovalRespond && o.Respond != nil:
		v = o.Respond
	case o.ApprovalKind == outbox.ApprovalRespond:
		return "", fmt.Errorf("store: an operation to respond without its payload")
	case o.ApprovalKind == outbox.ApprovalMerge && o.Merge != nil:
		v = o.Merge
	case o.ApprovalKind == outbox.ApprovalMerge:
		return "", fmt.Errorf("store: an operation to merge without its payload")
	case o.ApprovalKind == outbox.ApprovalPublishStack && o.PublishStack != nil:
		v = o.PublishStack
	case o.ApprovalKind == outbox.ApprovalPublishStack:
		return "", fmt.Errorf("store: an operation to publish several layers without its payload")
	case o.ApprovalKind == outbox.ApprovalReview && o.Review != nil:
		v = o.Review
	case o.ApprovalKind == outbox.ApprovalReview:
		return "", fmt.Errorf("store: an operation to review without its payload")
	case o.ApprovalKind == outbox.ApprovalEdit && o.Edit != nil:
		v = o.Edit
	case o.ApprovalKind == outbox.ApprovalEdit:
		return "", fmt.Errorf("store: an operation to rewrite a pull request without its payload")
	case o.ApprovalKind == outbox.ApprovalArtifact && o.Artifact != nil:
		v = o.Artifact
	case o.ApprovalKind == outbox.ApprovalArtifact:
		return "", fmt.Errorf("store: an operation to put an artifact without its payload")
	case o.Kind == outbox.KindRequest && o.Request != nil:
		v = o.Request
	case o.Kind == outbox.KindPush && o.Push != nil:
		v = o.Push
	case o.Kind == outbox.KindCreatePR && o.Create != nil:
		v = o.Create
	default:
		return "", fmt.Errorf("store: an operation of kind %q without its payload", o.Kind)
	}
	b, err := json.Marshal(v)
	return string(b), err
}

func opResult(r outbox.Result) (any, error) {
	if r == (outbox.Result{}) {
		return nil, nil
	}
	b, err := json.Marshal(r)
	return string(b), err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// InsertOp adds an operation.
func (t *Tx) InsertOp(o outbox.Op) error {
	payload, err := opPayload(o)
	if err != nil {
		return err
	}
	result, err := opResult(o.Result)
	if err != nil {
		return err
	}
	_, err = t.tx.ExecContext(t.ctx, `INSERT INTO outbox (`+opCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		o.ID, o.ChangeID, o.ApprovalID, string(o.ApprovalKind), o.Seq, string(o.Kind), nullStr(o.Target), payload, o.Digest, string(o.ApprovedBy), fmtTime(o.ApprovedAt),
		o.Viewer.ID, o.Viewer.Login, string(o.State), boolInt(o.Verify), nullStr(o.Marker), o.Attempts, nullTime(o.FirstSentAt),
		result, o.Signature, fmtTime(o.CreatedAt), fmtTime(o.UpdatedAt))
	if err != nil || !outbox.OfLayers(o) {
		return err
	}
	for i, id := range outbox.ChangesOf(o) {
		if _, err := t.tx.ExecContext(t.ctx, `INSERT INTO outbox_layers (op_id, change_id, position) VALUES (?, ?, ?)`, o.ID, id, i+1); err != nil {
			return err
		}
	}
	return nil
}

// UpdateOp writes what sending moves: the state, verify, the tries, the time first sent
// and the result. The approval (payload, digest, viewer, marker) never changes.
//
// A review request that becomes done uses the agent's proposals up (openspec/changes/archive/2026-12-05-request-reviewers
// design.md 2.2): when it asks one of the change's proposed names, the proposals are
// emptied in the same transaction.
func (t *Tx) UpdateOp(o outbox.Op) error {
	result, err := opResult(o.Result)
	if err != nil {
		return err
	}
	var was outbox.Op // the stored request, read before it is written (its payload is the store's)
	if o.Kind == outbox.KindRequest && o.State == outbox.Done {
		if was, err = t.Op(o.ID); err != nil {
			return err
		}
	}
	res, err := t.tx.ExecContext(t.ctx, `UPDATE outbox SET state = ?, verify = ?, attempts = ?, first_sent_at = ?, result = ?, updated_at = ?
  WHERE id = ?`, string(o.State), boolInt(o.Verify), o.Attempts, nullTime(o.FirstSentAt), result, fmtTime(o.UpdatedAt), o.ID)
	if err := affectedOne(res, err); err != nil {
		return err
	}
	if outbox.OfLayers(o) { // (only one has a request_ref)
		if _, err := t.tx.ExecContext(t.ctx, `UPDATE outbox SET request_ref = ? WHERE id = ?`, nullStr(o.RequestRef), o.ID); err != nil {
			return err
		}
	}
	if was.ID != "" && was.State != outbox.Done {
		return t.useProposals(was.ChangeID, outbox.RequestNames(was))
	}
	return nil
}

// Op is the operation id.
func (t *ReadTx) Op(id string) (outbox.Op, error) {
	o, err := scanOp(t.tx.QueryRowContext(t.ctx, `SELECT `+opCols+` FROM outbox WHERE id = ?`, id))
	if err != nil {
		return o, err
	}
	return o, t.readLayers(&o)
}

func (t *ReadTx) ops(q string, args ...any) ([]outbox.Op, error) {
	out, err := t.scanOps(q, args...)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if err := t.readLayers(&out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (t *ReadTx) scanOps(q string, args ...any) ([]outbox.Op, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT `+opCols+` FROM outbox `+q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []outbox.Op
	for rows.Next() {
		o, err := scanOp(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// readLayers reads what only an operation of several changes has: GitHub's id of what was
// asked, and the rows of its changes.
func (t *ReadTx) readLayers(o *outbox.Op) error {
	if !outbox.OfLayers(*o) {
		return nil
	}
	var ref sql.NullString
	if err := t.tx.QueryRowContext(t.ctx, `SELECT request_ref FROM outbox WHERE id = ?`, o.ID).Scan(&ref); err != nil {
		return err
	}
	o.RequestRef = ref.String
	rows, err := t.tx.QueryContext(t.ctx, `SELECT change_id FROM outbox_layers WHERE op_id = ? ORDER BY position`, o.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		o.LayerChanges = append(o.LayerChanges, id)
	}
	return rows.Err()
}

// OpsOfChange are every operation of a change, in the order they were approved: its own,
// and those of other changes it is a layer of (openspec/changes/archive/2026-12-25-stacked-prs design-github.md
// 3.2), with the deletions of the other layers' branches after it: an approval is seen, sent
// and thrown away whole from each of its changes. A row of outbox_layers the operation's
// payload does not say is none: rows written from elsewhere bind no change to another's
// operation.
func (t *ReadTx) OpsOfChange(changeID review.ChangeID) ([]outbox.Op, error) {
	ops, err := t.ops(`WHERE change_id = ?1 OR id IN (SELECT op_id FROM outbox_layers WHERE change_id = ?1)
  OR kind = 'delete_branch' AND approval_id IN (SELECT o.approval_id FROM outbox_layers l JOIN outbox o ON o.id = l.op_id WHERE l.change_id = ?1)
  ORDER BY created_at, approval_id, seq`, string(changeID))
	of := map[string]bool{} // the approvals it is a layer of
	for _, o := range ops {
		if (o.Kind == outbox.KindMerge || o.Kind == outbox.KindPublishStack) && outbox.OfLayers(o) && outbox.LayersMatch(o) && slices.Contains(outbox.ChangesOf(o), string(changeID)) {
			of[o.ApprovalID] = true
		}
	}
	return slices.DeleteFunc(ops, func(o outbox.Op) bool { return o.ChangeID != string(changeID) && !of[o.ApprovalID] }), err
}

// OpsOfApproval are the operations of one approval, by seq.
func (t *ReadTx) OpsOfApproval(approvalID string) ([]outbox.Op, error) {
	return t.ops(`WHERE approval_id = ? ORDER BY seq`, approvalID)
}

// OpsInState are the operations in one of states, in the order they were approved.
func (t *ReadTx) OpsInState(states ...outbox.State) ([]outbox.Op, error) {
	if len(states) == 0 {
		return nil, nil
	}
	args := make([]any, len(states))
	for i, s := range states {
		args[i] = string(s)
	}
	return t.ops(`WHERE state IN (?`+strings.Repeat(", ?", len(states)-1)+`) ORDER BY created_at, approval_id, seq`, args...)
}

// OpStatesOfDone are the operations of every approval with an operation done and not
// settled (SettleRevokes), by approval and seq, with only their id, approval, approval
// kind, seq, kind and state read (no payload, nothing else): what a send looks at to
// revoke again what an operation done should have revoked (#231). The approvals settled
// are not read (#237).
func (t *ReadTx) OpStatesOfDone() ([]outbox.Op, error) {
	rows, err := t.tx.QueryContext(t.ctx, `SELECT id, approval_id, approval_kind, seq, kind, state FROM outbox
  WHERE approval_id IN (SELECT approval_id FROM outbox WHERE state = 'done' AND revoke_settled = 0)
  ORDER BY approval_id, seq`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []outbox.Op
	for rows.Next() {
		var o outbox.Op
		var akind, kind, state string
		if err := rows.Scan(&o.ID, &o.ApprovalID, &akind, &o.Seq, &kind, &state); err != nil {
			return nil, err
		}
		o.ApprovalKind, o.Kind, o.State = readApprovalKind(akind), outbox.Kind(kind), outbox.State(state)
		out = append(out, o)
	}
	return out, rows.Err()
}

// SettleRevokes marks approvals whose revocations a send saw made (#237): OpStatesOfDone
// does not read them again. Only an approval whose every operation is finished (done or
// discarded) is marked; one with an operation still to send is left as it is.
func (t *Tx) SettleRevokes(approvalIDs ...string) error {
	for _, id := range approvalIDs {
		if _, err := t.tx.ExecContext(t.ctx, `UPDATE outbox SET revoke_settled = 1 WHERE approval_id = ? AND revoke_settled = 0
  AND NOT EXISTS (SELECT 1 FROM outbox o WHERE o.approval_id = ? AND o.state NOT IN ('done','discarded'))`, id, id); err != nil {
			return err
		}
	}
	return nil
}

// SetPublished links a change to the pull request a create made and marks it published,
// in the transaction that records the create done (aggregates.md, the outbox's 6).
func (t *Tx) SetPublished(p review.PRCreated, now time.Time) error {
	res, err := t.tx.ExecContext(t.ctx, `UPDATE changes SET state = 'published', pr_number = ?, pr_node_id = ?, pr_url = ?, updated_at = ?
  WHERE id = ? AND state = 'open'`, p.Number, p.NodeID, p.URL, fmtTime(now), p.ChangeID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return review.ErrChangeClosed
	}
	return t.dropStackProposal(p.ChangeID)
}
