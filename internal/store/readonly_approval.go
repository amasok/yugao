package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
)

// approvalColumns are the tables and columns ApprovalCandidates reads.
var approvalColumns = map[string][]string{
	"repo_meta": {"id", "owner", "name"},
	"changes": {"id", "role", "state", "turn", "head_oid", "title", "body", "created_by", "created_at", "head_branch",
		"base_branch", "lane"},
	"rounds":       {"change_id", "number", "handed_off_at", "closed_by"},
	"outbox":       {"change_id", "approval_id", "approval_kind", "seq", "state", "created_at"},
	"pr_snapshots": {"change_id", "state", "head_oid", "synced_at", "title", "body", "body_cut", "text_read"},
	"pr_edits":     {"change_id", "title", "body", "seen_title", "seen_body", "created_by", "updated_at"},
	"link_proposals": {"change_id", "repo", "pr_number", "head_branch", "base_branch", "proposed_by", "proposed_at",
		"approved_at"},
	"approval_groups": {"id", "reason", "created_by", "created_at", "discarded_at", "lane"},
	"approval_group_items": {"group_id", "n", "change_id", "kind", "head_oid", "label", "excluded_at", "approved_at",
		"approval_id"},
}

// ApprovalCandidates reads what the list of approvals needs of the store
// (openspec/changes/archive/2026-12-14-approval-list design.md 3 章), in one read transaction of at most
// CrossTimeout, checked as CrossSummary checks it (the version, no views or triggers, the
// tables and columns read): the live changes, one's own and other people's, the longest
// waiting first (the open round's hand-off, else when the change was made), at most max
// of them, and how many more there are; with each, the values its screens are judged on
// (approval show's store stage) and nothing else. No body is read whole (the first line
// stands in for an empty title, cut in the SQL), no thread, no comment. A change whose id
// is not of the form of one is ErrShape.
func (r *ReadOnly) ApprovalCandidates(ctx context.Context, max int) (review.ApprovalCandidates, error) {
	if max < 1 || max > review.MaxApprovalCandidates {
		max = review.MaxApprovalCandidates
	}
	ctx, cancel := r.o.withDeadline(ctx, CrossTimeout)
	defer cancel()
	out, err := r.approvalCandidates(ctx, max)
	if err != nil && ctx.Err() != nil {
		return review.ApprovalCandidates{}, ErrTimeout
	}
	var ve *VersionError
	if err != nil && !errors.As(err, &ve) && !errors.Is(err, ErrShape) {
		err = openErr(err)
	}
	if err != nil {
		return review.ApprovalCandidates{}, err
	}
	return out, nil
}

func (r *ReadOnly) approvalCandidates(ctx context.Context, max int) (review.ApprovalCandidates, error) {
	var out review.ApprovalCandidates
	tx, err := r.conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var v int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return out, err
	}
	if err := noViewsOrTriggers(ctx, tx); err != nil {
		return out, err
	}
	if v != len(migrations) {
		return out, &VersionError{Have: v, Want: len(migrations)}
	}
	for table, cols := range approvalColumns {
		if err := hasColumns(ctx, tx, table, cols); err != nil {
			return out, err
		}
	}
	err = tx.QueryRowContext(ctx, `SELECT `+txt("owner", "256")+`, `+txt("name", "256")+` FROM repo_meta WHERE id = 1`).
		Scan(&out.Owner, &out.Name)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}

	// The title, else the first line of the body: the body is cut before it is looked at.
	const body = `substr(CAST(c.body AS TEXT), 1, 1024)`
	title := `ifnull(substr(CASE WHEN ifnull(CAST(c.title AS TEXT), '') <> '' THEN CAST(c.title AS TEXT)
  ELSE substr(` + body + `, 1, CASE WHEN instr(` + body + `, char(10)) > 0 THEN instr(` + body + `, char(10)) - 1 ELSE 1024 END) END, 1, ?1), '')`
	rows, err := tx.QueryContext(ctx, `SELECT `+txt("c.id", "64")+`, `+txt("c.role", "16")+`, `+txt("c.state", "16")+`, `+txt("c.turn", "16")+`,
  `+txt("c.head_oid", "64")+`, `+title+`, `+txt("c.created_by", "256")+`, `+txt("c.created_at", "64")+`,
  ifnull((SELECT substr(CAST(r.handed_off_at AS TEXT), 1, 64) FROM rounds r
    WHERE r.change_id = c.id AND r.closed_by IS NULL ORDER BY r.number DESC LIMIT 1), '') AS handed,
  p.change_id IS NOT NULL, `+txt("p.state", "16")+`, `+txt("p.head_oid", "64")+`, `+txt("p.synced_at", "64")+`,
  `+txt("c.head_branch", "256")+`, `+txt("c.base_branch", "256")+`, `+txt("c.lane", "128")+`
FROM changes c LEFT JOIN pr_snapshots p ON p.change_id = c.id
WHERE c.role IN ('mine', 'theirs') AND c.state IN ('open', 'published')
ORDER BY CASE WHEN handed <> '' THEN handed ELSE `+txt("c.created_at", "64")+` END, c.id LIMIT ?2`, maxCrossText, max+1)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var c review.ApprovalCandidate
		var created, handed, synced, lane string
		if err := rows.Scan(&c.ID, &c.Role, &c.State, &c.Turn, &c.HeadOID, &c.Title, &c.CreatedBy, &created, &handed,
			&c.PRSynced, &c.PRState, &c.PRHeadOID, &synced, &c.HeadBranch, &c.BaseBranch, &lane); err != nil {
			rows.Close()
			return out, err
		}
		c.Lane = review.LaneOf(lane)
		if !review.ValidID(review.PrefixChange, c.ID) {
			rows.Close()
			return out, ErrShape
		}
		c.CreatedAt = parseTime(created)
		c.Title = cutRunes(c.Title, maxCrossText)
		if handed != "" {
			c.HandedOffAt = parseTime(handed)
		}
		if c.PRSynced {
			c.PRSyncedAt = parseTime(synced)
		}
		out.Changes = append(out.Changes, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	if len(out.Changes) > max {
		out.Changes = out.Changes[:max]
		var n int64
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM changes WHERE role IN ('mine', 'theirs') AND state IN ('open', 'published')`).
			Scan(&n); err != nil {
			return out, err
		}
		out.More = n - int64(max)
		if out.More < 0 {
			out.More = 0
		}
	}
	if err := approvalOps(ctx, tx, out.Changes); err != nil {
		return out, err
	}
	if err := approvalEdits(ctx, tx, out.Changes); err != nil {
		return out, err
	}
	if err := approvalLinks(ctx, tx, out.Changes); err != nil {
		return out, err
	}
	if err := approvalGroups(ctx, tx, &out); err != nil {
		return out, err
	}
	return out, nil
}

// listedGroup is a group the list reads (#213, openspec/changes/archive/2026-12-19-approval-groups
// design-ui.md 4.1): not discarded, with an item that waits (neither excluded nor
// approved) or that was approved and whose operations are not finished. Whether its items
// are gone (their change closed, their screen no more) is judged after, in Go.
const listedGroup = `g.discarded_at IS NULL AND EXISTS (SELECT 1 FROM approval_group_items i
  WHERE i.group_id = g.id AND i.excluded_at IS NULL AND (i.approved_at IS NULL
    OR i.kind <> 'link_pr' AND EXISTS (SELECT 1 FROM outbox o WHERE o.change_id = i.change_id
      AND o.approval_id = i.approval_id AND o.state IN ('pending', 'sending', 'held', 'failed'))))`

// approvalGroups reads the groups the list shows into out (at most review.MaxLiveGroups,
// the newest first, the rest counted), each with its items, their changes' head, state
// and role and the operations of the approval of each approved one counted. A row not of
// its form is left out (a group whose id is not one, an item whose number, change, kind
// or label is not of its form); the texts are cut in the SQL.
func approvalGroups(ctx context.Context, tx *sql.Tx, out *review.ApprovalCandidates) error {
	rows, err := tx.QueryContext(ctx, `SELECT `+txt("g.id", "64")+`, `+txt("g.reason", strconv.Itoa(review.MaxStoredReason))+`,
  `+txt("g.created_by", "256")+`, `+txt("g.created_at", "64")+`, `+txt("g.lane", "128")+`
FROM approval_groups g WHERE `+listedGroup+`
ORDER BY g.created_at DESC, g.id DESC LIMIT ?`, review.MaxLiveGroups+1)
	if err != nil {
		return err
	}
	at := map[string]int{}
	n := 0
	for rows.Next() {
		var g review.ApprovalGroupCandidate
		var created, lane string
		if err := rows.Scan(&g.ID, &g.Reason, &g.CreatedBy, &created, &lane); err != nil {
			rows.Close()
			return err
		}
		g.Lane = review.LaneOf(lane)
		n++
		// The writer is an agent's (design.md 3 章): a row past the CHECK naming the user or
		// anyone else is not a group.
		if n > review.MaxLiveGroups || !review.ValidGroupID(g.ID) || !actor.Actor(g.CreatedBy).IsAgent() {
			continue
		}
		g.Reason = cutRunes(g.Reason, review.MaxStoredReason)
		g.CreatedAt = parseTime(created)
		at[g.ID] = len(out.Groups)
		out.Groups = append(out.Groups, g)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if n > review.MaxLiveGroups {
		var all int64
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM approval_groups g WHERE `+listedGroup).Scan(&all); err != nil {
			return err
		}
		out.GroupsMore = max(all-int64(review.MaxLiveGroups), 0)
	}
	if len(out.Groups) == 0 {
		return nil
	}
	args := make([]any, 0, len(out.Groups))
	for _, g := range out.Groups {
		args = append(args, g.ID)
	}
	in := "(" + marks(len(args)) + ")"
	rows, err = tx.QueryContext(ctx, `WITH ops AS (
  SELECT o.change_id, o.approval_id, count(*) AS n, sum(o.state = 'done') AS d, sum(o.state = 'held') AS h,
    sum(o.state = 'failed') AS f, sum(o.state = 'discarded') AS x
  FROM outbox o WHERE o.approval_id IN (SELECT approval_id FROM approval_group_items
    WHERE group_id IN `+in+` AND approval_id IS NOT NULL)
  GROUP BY o.change_id, o.approval_id)
SELECT `+txt("i.group_id", "64")+`, ifnull(CAST(i.n AS INTEGER), 0), `+txt("i.change_id", "64")+`, `+txt("i.kind", "16")+`,
  `+txt("i.label", "128")+`, `+txt("i.head_oid", "64")+`, i.excluded_at IS NOT NULL, i.approved_at IS NOT NULL,
  `+txt("c.head_oid", "64")+`, `+txt("c.state", "16")+`, `+txt("c.role", "16")+`,
  ifnull(o.n, 0), ifnull(o.d, 0), ifnull(o.h, 0), ifnull(o.f, 0), ifnull(o.x, 0)
FROM approval_group_items i LEFT JOIN changes c ON c.id = i.change_id
  LEFT JOIN ops o ON o.change_id = i.change_id AND o.approval_id = i.approval_id
WHERE i.group_id IN `+in+` ORDER BY i.group_id, i.n`, append(args, args...)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var gid string
		var it review.ApprovalGroupItemCandidate
		var n int64
		if err := rows.Scan(&gid, &n, &it.ChangeID, &it.Kind, &it.Label, &it.HeadOID, &it.Excluded, &it.Approved,
			&it.ChangeHeadOID, &it.ChangeState, &it.ChangeRole, &it.Ops, &it.OpsDone, &it.OpsHeld, &it.OpsFailed,
			&it.OpsDiscarded); err != nil {
			return err
		}
		i, ok := at[gid]
		if !ok || n < 1 || n > review.MaxGroupItems || !review.ValidID(review.PrefixChange, it.ChangeID) ||
			!review.ValidGroupKind(it.Kind) || !review.ValidGroupLabel(it.Label) || len(out.Groups[i].Items) >= review.MaxGroupItems {
			continue
		}
		it.N = int(n)
		out.Groups[i].Items = append(out.Groups[i].Items, it)
	}
	return rows.Err()
}

// approvalLinks reads the link proposals of changes cs that are not approved
// (openspec/changes/archive/2026-12-15-link-own-pr design-ui.md 3 章): the values the store's stage of link_pr
// compares, each text cut in the SQL.
func approvalLinks(ctx context.Context, tx *sql.Tx, cs []review.ApprovalCandidate) error {
	if len(cs) == 0 {
		return nil
	}
	at := make(map[string]int, len(cs))
	args := make([]any, 0, len(cs))
	marks := make([]string, 0, len(cs))
	for i, c := range cs {
		at[c.ID] = i
		args = append(args, c.ID)
		marks = append(marks, "?")
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+txt("l.change_id", "64")+`, `+txt("l.repo", "256")+`, ifnull(CAST(l.pr_number AS INTEGER), 0),
  `+txt("l.head_branch", "256")+`, `+txt("l.base_branch", "256")+`, `+txt("l.proposed_by", "256")+`, `+txt("l.proposed_at", "64")+`
FROM link_proposals l WHERE l.approved_at IS NULL AND l.change_id IN (`+strings.Join(marks, ", ")+`)`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, repo, head, base, by, proposed string
		var number int64
		if err := rows.Scan(&id, &repo, &number, &head, &base, &by, &proposed); err != nil {
			return err
		}
		i, ok := at[id]
		if !ok {
			continue
		}
		c := &cs[i]
		c.HasLink, c.LinkRepo, c.LinkHead, c.LinkBase, c.LinkBy = true, repo, head, base, by
		if review.ValidPRNumber(int(min(max(number, 0), 1<<31-1))) {
			c.LinkNumber = int(number)
		}
		c.LinkAt = parseTime(proposed)
	}
	return rows.Err()
}

// approvalEdits reads the proposals of rewriting the pull requests of changes cs
// (openspec/changes/archive/2026-12-15-pr-edit design-ui.md 4 章): their writer and time, and whether a field
// one changes moved on the copy since, compared in Go (TextDigest) on one copy's title
// and body a candidate. A copy longer than the sync writes is not read: it counts as moved.
func approvalEdits(ctx context.Context, tx *sql.Tx, cs []review.ApprovalCandidate) error {
	if len(cs) == 0 {
		return nil
	}
	at := make(map[string]int, len(cs))
	args := make([]any, 0, len(cs))
	marks := make([]string, 0, len(cs))
	for i, c := range cs {
		at[c.ID] = i
		args = append(args, c.ID)
		marks = append(marks, "?")
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+txt("e.change_id", "64")+`, e.title IS NOT NULL, e.body IS NOT NULL,
  `+txt("e.seen_title", "64")+`, `+txt("e.seen_body", "64")+`, `+txt("e.created_by", "256")+`, `+txt("e.updated_at", "64")+`,
  p.change_id IS NOT NULL AND ifnull(p.text_read, 0) <> 0, ifnull(p.body_cut, 0) <> 0,
  CASE WHEN length(CAST(p.title AS BLOB)) <= `+strconv.Itoa(review.MaxSnapshotTitleBytes)+` THEN CAST(p.title AS TEXT) END,
  CASE WHEN length(CAST(p.body AS BLOB)) <= `+strconv.Itoa(review.MaxImportedBody)+` THEN CAST(p.body AS TEXT) END
FROM pr_edits e LEFT JOIN pr_snapshots p ON p.change_id = e.change_id
WHERE e.change_id IN (`+strings.Join(marks, ", ")+`)`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, seenTitle, seenBody, by, updated string
		var hasTitle, hasBody, read, cut bool
		var title, body sql.NullString
		if err := rows.Scan(&id, &hasTitle, &hasBody, &seenTitle, &seenBody, &by, &updated, &read, &cut, &title, &body); err != nil {
			return err
		}
		i, ok := at[id]
		if !ok || (!hasTitle && !hasBody) {
			continue
		}
		c := &cs[i]
		c.HasEdit, c.EditBy, c.EditAt = true, by, parseTime(updated)
		c.EditBodyCut = hasBody && cut
		e := review.PREdit{SeenTitle: seenTitle, SeenBody: seenBody}
		if hasTitle {
			e.Title = new(string)
		}
		if hasBody {
			e.Body = new(string)
		}
		snap := review.PRSnapshot{TextRead: read, Title: title.String, Body: body.String}
		c.EditStaleTitle, c.EditStaleBody = e.Stale(snap)
		// A copy not read (none, from before it was copied, or too long) is not the one the
		// proposal was made on.
		c.EditStaleTitle = c.EditStaleTitle || hasTitle && (!read || !title.Valid)
		c.EditStaleBody = c.EditStaleBody || hasBody && (!read || !body.Valid)
	}
	return rows.Err()
}

// approvalOps reads the operations of changes cs as approval show's readOps judges them,
// in two queries for all of them (not a few for each): of the latest approval, its kind,
// counts and states (at most review.MaxApprovalLatestOps); of every approval, how many
// operations are unfinished and whether one blocks (one sending, or a pending one first
// among the unfinished of its approval: outbox.Next).
func approvalOps(ctx context.Context, tx *sql.Tx, cs []review.ApprovalCandidate) error {
	if len(cs) == 0 {
		return nil
	}
	at := make(map[string]int, len(cs))
	args := make([]any, 0, len(cs)+1)
	marks := make([]string, 0, len(cs))
	for i, c := range cs {
		at[c.ID] = i
		args = append(args, c.ID)
		marks = append(marks, "?")
	}
	in := "(" + strings.Join(marks, ", ") + ")"
	rows, err := tx.QueryContext(ctx, `WITH l AS (
  SELECT change_id, approval_id, approval_kind FROM (
    SELECT change_id, approval_id, approval_kind,
      row_number() OVER (PARTITION BY change_id ORDER BY created_at DESC, approval_id DESC) AS rn
    FROM outbox WHERE change_id IN `+in+`) WHERE rn = 1)
SELECT `+txt("change_id", "64")+`, kind, st, np, nh, nf FROM (
  SELECT o.change_id, `+txt("l.approval_kind", "32")+` AS kind, `+txt("o.state", "16")+` AS st,
    row_number() OVER (PARTITION BY o.change_id ORDER BY o.seq) AS rn,
    sum(o.state IN ('pending', 'sending')) OVER (PARTITION BY o.change_id) AS np,
    sum(o.state = 'held') OVER (PARTITION BY o.change_id) AS nh,
    sum(o.state = 'failed') OVER (PARTITION BY o.change_id) AS nf
  FROM l JOIN outbox o ON o.change_id = l.change_id AND o.approval_id = l.approval_id)
WHERE rn <= ? ORDER BY change_id, rn`, append(args, review.MaxApprovalLatestOps)...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, kind, st string
		var np, nh, nf int64
		if err := rows.Scan(&id, &kind, &st, &np, &nh, &nf); err != nil {
			rows.Close()
			return err
		}
		i, ok := at[id]
		if !ok {
			continue
		}
		c := &cs[i]
		c.ApprovalKind, c.OpsPending, c.OpsHeld, c.OpsFailed = kind, np, nh, nf
		c.LatestStates = append(c.LatestStates, st)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	rows, err = tx.QueryContext(ctx, `SELECT `+txt("o.change_id", "64")+`,
  sum(o.state IN ('pending', 'sending', 'held', 'failed')),
  max(o.state = 'sending' OR (o.state = 'pending' AND NOT EXISTS (
    SELECT 1 FROM outbox p WHERE p.change_id = o.change_id AND p.approval_id = o.approval_id
      AND p.state NOT IN ('done', 'discarded') AND p.seq < o.seq))),
  sum(ifnull(o.approval_kind, '') = 'edit_pr' AND o.state IN ('pending', 'sending')),
  sum(ifnull(o.approval_kind, '') = 'edit_pr' AND o.state IN ('held', 'failed')),
  sum(ifnull(o.approval_kind, '') <> 'edit_pr' AND o.state IN ('pending', 'sending')),
  sum(ifnull(o.approval_kind, '') <> 'edit_pr' AND o.state IN ('held', 'failed'))
FROM outbox o WHERE o.change_id IN `+in+` AND o.state NOT IN ('done', 'discarded') GROUP BY o.change_id`, args[:len(cs)]...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var n, editWay, editStuck, otherWay, otherStuck int64
		var blocking bool
		if err := rows.Scan(&id, &n, &blocking, &editWay, &editStuck, &otherWay, &otherStuck); err != nil {
			return err
		}
		if i, ok := at[id]; ok {
			c := &cs[i]
			c.Unfinished, c.Blocking = n, blocking
			c.EditOnTheWay, c.EditStuck, c.OtherOnTheWay, c.OtherStuck = editWay, editStuck, otherWay, otherStuck
		}
	}
	return rows.Err()
}
