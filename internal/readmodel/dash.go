package readmodel

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// The dashboard's rows (openspec/changes/archive/2026-12-17-tui-redesign design-dashboard.md 2 章): each of
// sections 1 to 3 made of what the cross-repo view reads already, the stores
// (CrossRepo) and GitHub's search of the pull requests (Others), with nothing read
// anew. Their counts are the stores' only (review.DashCount): no git, no GitHub.

// DashSection is a section of the dashboard.
type DashSection int

const (
	DashReview DashSection = 1 // レビュー待ち: other people's pull requests asked of you, and those under review
	DashMine   DashSection = 2 // 自分の PR: your open pull requests, in yugao or not
	DashLocal  DashSection = 3 // ローカルの変更: your changes before a pull request, and the planned branches
	// 承認待ち: what the agents were asked and what they brought back, and the approvals
	// sending or stuck (design-agent.md 4 章).
	DashApprovals DashSection = 4
)

// DashSections are the sections of DashRows, in their order.
var DashSections = []DashSection{DashReview, DashMine, DashLocal, DashApprovals}

// DashKind is what a row of the dashboard is made of (what enter does on it).
type DashKind string

const (
	DashOther DashKind = "other" // another person's pull request of GitHub's search (Other)
	// DashTheirs is another person's pull request under review (Theirs): in section 1 one
	// that the search has not, in section 4 one whose review waits for approval.
	DashTheirs  DashKind = "theirs"
	DashChange  DashKind = "change"  // one of your changes (Change)
	DashMinePR  DashKind = "mine"    // one of your pull requests yugao has no change of (Mine)
	DashPlanned DashKind = "planned" // a planned branch (Plan)
	DashRequest DashKind = "request" // a request to the agents (Request), section 4
	// DashApproval is one of your changes whose approval is being sent, held or failed, or
	// with a rewrite of the PR proposed (Change), section 4: approval list's row.
	DashApproval DashKind = "approval"
	// DashResult is a result of a request (Request and Result), shown under the request's
	// row of section 4 (design-agent.md 4 章): a proposal tied to it, or one thrown away.
	DashResult DashKind = "result"
	// DashGroup is an agent's group of approvals (#213, approval-groups design-ui.md 1.1),
	// section 4: its band, after the requests and before the approvals (Group).
	DashGroup DashKind = "group"
	// DashGroupItem is an item of a group, shown under the group's band (Group and
	// GroupItem; ChangeID its change). Neither of the group's rows takes the preview's a, e
	// and x.
	DashGroupItem DashKind = "group_item"
	// DashLeft is what the cleanup after a merge left (Merged; #258, openspec/changes/
	// archive/2026-12-23-pr-followup design-merge.md 5.3), section 2: one row a change, after the others.
	DashLeft DashKind = "left"
	// DashStackRef is a layer of a stack that has no row in the section (dash_stack.go,
	// openspec/changes/archive/2026-12-25-stacked-prs design.md 2.4), sections 1 to 3: a faint row among the
	// stack's, counted nowhere (Stack seen from it, Ref the row it stands for).
	DashStackRef DashKind = "stack_ref"
)

// DashResultItem is a result of a request to the agents: an agent's draft tied to it, or
// the text of one the user threw away (from the conversation).
type DashResultItem struct {
	// ID names it among the request's results: its thread, or "m" and the message's id
	// for one thrown away.
	ID     string
	Thread string
	// Kind is the draft's (DraftItem.Kind), "" for one thrown away.
	Kind string
	// Rewrite: a plan that rewrites the pull request's title or body (#253). Body is its note
	// alone, so it is never accepted from the row.
	Rewrite bool
	Path    termsafe.Text
	Line    int
	// Author and Said are the thread's first comment's writer and text ("" none).
	Author, Said termsafe.Text
	Body         termsafe.Text
	// State is waiting (for the user to accept), accepted, edited (the user's now) or
	// discarded.
	State string
	// OID is a fix's (Kind "fix") commit yugao checked; Path is then its worktree and Body
	// the agent's own word on it.
	OID string
}

// requestShownFor is how long an ended request (done, failed, withdrawn) stays in section
// 4 with nothing waiting in it.
const requestShownFor = 24 * time.Hour

// DashRow is a row of the dashboard. The texts are those of the rows it is made of,
// made safe there (termsafe).
type DashRow struct {
	Section DashSection
	Kind    DashKind
	Key     string // the registration's key
	Repo    string // the registered name
	Number  int    // the pull request's (0: none)
	Title   termsafe.Text
	Author  termsafe.Text // a login ("" when not known)
	Head    termsafe.Text // the branch, of a change or a planned branch
	Updated time.Time
	Checks  string // CrossRow.Checks: "", SUCCESS, FAILURE, ERROR, PENDING, EXPECTED or "?"
	Turn    string // a change's: user, agent or "?" ("" for none)
	GHDraft bool   // a draft pull request on GitHub
	// Closed: a closed change, or one whose pull request was closed or merged; shown only
	// with is:closed (design-dashboard.md 2 章).
	Closed bool
	// Merged is how a change merged was, of its row (Closed, and shown for a day all the
	// same: MergedRow.Recent) and of what its cleanup left (DashLeft); nil else.
	Merged *MergedRow

	// ChangeID is yugao's change of the row ("" when there is none yet: まだ取り込んでいない).
	ChangeID string
	// The counts of the change, of its store only (none when ChangeID is "").
	States            ThreadStateCounts
	Drafts, Proposals int
	// Many: the store has too many threads to count (多数).
	Many bool
	// Unread and AwaitingSince are the change's conversation's marks (ConvMarksOf; none
	// when ChangeID is ""): the row's ✉N and ⏳ (openspec/changes/archive/2026-12-22-agent-watch
	// design-status.md 11.3).
	Unread        int
	AwaitingSince *time.Time
	// LocalTalk is the talk with the agent of one of your changes (sections 2 and 3; only 3
	// shows it).
	LocalTalk
	// Lane is the lane section 4 narrows the row by (#221, approval-lane design.md 5.1,
	// review.ItemLane): an approval's the change's, a group's band the group's, a group's
	// item the group's while it waits in it (else the change's), a request's the change's
	// (shown, never narrowed by). "" for none, and in sections 1 to 3.
	Lane review.Lane

	// The row it is made of: one of them, by Kind.
	Other   *OtherPR
	Theirs  *TheirsRow
	Change  *CrossRow
	Mine    *MinePR
	Plan    *PlannedRow
	Request *CrossRequest
	// Result is a request's result (DashResult, its Request the request's).
	Result *DashResultItem
	// Group is the group of approvals of a row DashGroup or DashGroupItem, GroupItem the
	// item of the latter.
	Group     *ListedGroup
	GroupItem *GroupItemView
	// GroupItems are a group's band's item rows (DashGroupItem), put under it in order.
	GroupItems []DashRow
	// Review are the marks of another person's change's review (DashOther, DashTheirs, and
	// the item of a group that sends one and still waits; openspec/changes/archive/2026-12-23-approval-marks
	// design.md 2・3.1 章): nil when there is no change, or its marks were not read.
	Review *ReviewMark
	// Stack is the stack the row is a layer of, seen from it (sections 1 to 3; nil when it
	// is in none): a change's, or that of a pull request not taken in.
	Stack *Stack
	// Ref is the row a faint one (DashStackRef) stands for, of another section or of
	// another stack (nil when no section has one): what enter opens.
	Ref *DashRow
}

// IsGroup reports whether r is a row of an agent's group of approvals (its band or an
// item).
func (r DashRow) IsGroup() bool { return r.Kind == DashGroup || r.Kind == DashGroupItem }

// ID names the row among the dashboard's: the same row read again has the same ID.
func (r DashRow) ID() string {
	switch r.Kind {
	case DashResult:
		if r.Request != nil && r.Result != nil {
			return fmt.Sprintf("%s\x00%s\x00%s\x00%s", r.Kind, r.Key, r.Request.ID, r.Result.ID)
		}
	case DashGroup:
		if r.Group != nil {
			return fmt.Sprintf("%s\x00%s\x00%s", r.Kind, r.Key, r.Group.Summary.ID)
		}
	case DashGroupItem:
		if r.Group != nil && r.GroupItem != nil {
			return fmt.Sprintf("%s\x00%s\x00%s\x00%d", r.Kind, r.Key, r.Group.Summary.ID, r.GroupItem.N)
		}
	case DashRequest:
		if r.Request != nil {
			return fmt.Sprintf("%s\x00%s\x00%s", r.Kind, r.Key, r.Request.ID)
		}
	case DashChange, DashTheirs, DashApproval, DashLeft:
		return fmt.Sprintf("%s\x00%s\x00%s", r.Kind, r.Key, r.ChangeID)
	case DashPlanned:
		if r.Plan != nil {
			return fmt.Sprintf("%s\x00%s\x00%s", r.Kind, r.Key, r.Plan.OpenDir())
		}
	case DashStackRef:
		if r.Stack != nil {
			return fmt.Sprintf("%s\x00%s\x00%s\x00%d", r.Kind, r.Key, r.Stack.Chain(), r.Stack.Position)
		}
	}
	return fmt.Sprintf("%s\x00%s\x00%d", r.Kind, r.Key, r.Number)
}

// Imported reports whether yugao has a change of the row (its counts are the store's).
func (r DashRow) Imported() bool { return r.ChangeID != "" }

// DashRows are the rows of the dashboard's sections 1 to 3 (by DashSections, in no
// particular order: SortDash puts them in order) made of the stores as last read (repos),
// GitHub's search of the pull requests (others, nil when not read), your pull requests
// yugao has no change of (mine, UnlinkedMine's) and the planned branches (planned).
//
//   - 1 レビュー待ち: others' PRs, once each (a pull request asked of you and of a team is
//     one row), with the open change of its store when there is one; then the open changes
//     of other people's pull requests the search has not (under review).
//   - 2 自分の PR: your published changes, then mine.
//   - 3 ローカルの変更: your open changes (no pull request yet), then planned.
func DashRows(repos []CrossRepo, others *Others, mine []MinePR, planned []PlannedRow) map[DashSection][]DashRow {
	out := map[DashSection][]DashRow{}
	byKey := make(map[string]*CrossRepo, len(repos))
	for i := range repos {
		byKey[repos[i].RepoKey()] = &repos[i]
	}
	theirsOf := func(cr *CrossRepo, n int) *TheirsRow {
		for i := range cr.TheirsOpen {
			if cr.TheirsOpen[i].Number == n {
				return &cr.TheirsOpen[i]
			}
		}
		return nil
	}
	listed := map[string]bool{}
	if others != nil {
		for i := range others.PRs {
			p := others.PRs[i]
			k := p.RepoKey()
			id := fmt.Sprintf("%s\x00%d", k, p.Number)
			if listed[id] {
				continue
			}
			listed[id] = true
			r := DashRow{Section: DashReview, Kind: DashOther, Key: k, Repo: p.Repo, Number: p.Number, Title: p.Title,
				Author: p.Author, Updated: p.UpdatedAt, GHDraft: p.Draft, Other: &p}
			if cr := byKey[k]; cr != nil {
				if t := theirsOf(cr, p.Number); t != nil {
					r.ChangeID, r.Turn = t.ChangeID, t.Turn
					r.States, r.Drafts, r.Proposals, r.Many = t.ThreadStates, t.Drafts, t.Proposals, cr.DashMany
					r.Unread, r.AwaitingSince = t.Unread, t.AwaitingSince
					r.Review = cr.reviewOf(t.ChangeID)
				}
			}
			out[DashReview] = append(out[DashReview], r)
		}
	}
	for i := range repos {
		cr := &repos[i]
		k := cr.RepoKey()
		for j := range cr.TheirsOpen {
			t := cr.TheirsOpen[j]
			if listed[fmt.Sprintf("%s\x00%d", k, t.Number)] {
				continue
			}
			out[DashReview] = append(out[DashReview], dashTheirsRow(cr, k, &t))
		}
		add := func(c CrossRow, closed bool) {
			sec := DashLocal
			if c.State == "published" || (closed && c.PRNumber > 0) {
				// Section 2 is your pull requests: one closed or merged, or of a closed
				// change, is there with is:closed only.
				sec = DashMine
			}
			author := termsafe.Text("")
			if others != nil && sec == DashMine {
				author = termsafe.VisibleText(ViewerLogin(others.Viewer))
			}
			out[sec] = append(out[sec], DashRow{Section: sec, Kind: DashChange, Key: k, Repo: cr.Name, Number: c.PRNumber,
				Title: c.Title, Author: author, Head: c.Head, Updated: c.Updated, Checks: c.Checks, Turn: c.Turn,
				ChangeID: c.ChangeID, States: c.ThreadStates, Drafts: c.Drafts, Proposals: c.Proposals, Many: cr.DashMany,
				Closed: closed, Unread: c.Unread, AwaitingSince: c.AwaitingSince, LocalTalk: c.LocalTalk, Change: &c})
		}
		for _, c := range cr.Rows {
			add(c, c.State == "published" && c.PRState != "" && c.PRState != review.PROpen)
		}
		merged := map[string]bool{}
		for j := range cr.Merged {
			m := &cr.Merged[j]
			merged[m.ChangeID] = true
			c := m.CrossRow
			c.Updated = m.MergedAt
			add(c, true)
			// (in section 2 even with a number that does not read: it was a pull request)
			rows := out[DashMine]
			if c.PRNumber <= 0 || len(rows) == 0 {
				continue
			}
			rows[len(rows)-1].Merged = m
			if m.left() {
				l := rows[len(rows)-1]
				l.Kind = DashLeft
				out[DashMine] = append(rows, l)
			}
		}
		for _, c := range cr.Closed {
			if !merged[c.ChangeID] {
				add(c, true)
			}
		}
		for j := range cr.Requests {
			q := cr.Requests[j]
			if !q.Open() && q.Waiting == 0 &&
				(q.State == string(review.RequestCanceled) || cr.ReadAt.Sub(q.UpdatedAt) >= requestShownFor) {
				continue
			}
			out[DashApprovals] = append(out[DashApprovals], DashRow{Section: DashApprovals, Kind: DashRequest, Key: k,
				Repo: cr.Name, Number: q.PR, Title: q.Title, Updated: q.UpdatedAt, ChangeID: q.ChangeID,
				Proposals: q.Waiting, Request: &q, Lane: changeLane(cr, q.ChangeID)})
		}
		grouped := map[string]bool{}
		for j := range cr.Groups {
			g := &cr.Groups[j]
			out[DashApprovals] = append(out[DashApprovals], dashGroupRow(cr, k, g, grouped))
		}
		for _, c := range cr.Rows {
			// The rows of approval list (openspec/changes/archive/2026-12-14-approval-list
			// design.md 4 章): your turn, held, failed. A change waiting in a group is shown
			// under the group's band only (design-ui.md 1.1); but a row is the change's, not
			// a screen's, so one held or failed (another screen of it, maybe) stays.
			// An artifact to put is a wait of its own, in no group (#387): its change is here for
			// it too, once.
			if (!NeedsYou(c.Mark) || (grouped[c.ChangeID] && c.Mark != MarkHeld && c.Mark != MarkFailed)) && !c.Artifacts.NeedYou() {
				continue
			}
			out[DashApprovals] = append(out[DashApprovals], DashRow{Section: DashApprovals, Kind: DashApproval, Key: k,
				Repo: cr.Name, Number: c.PRNumber, Title: c.Title, Head: c.Head, Updated: c.Updated, Checks: c.Checks,
				Turn: c.Turn, ChangeID: c.ChangeID, States: c.ThreadStates, Drafts: c.Drafts, Proposals: c.Proposals,
				Many: cr.DashMany, Change: &c, Lane: review.ItemLane("", false, c.Lane)})
		}
		for j := range cr.TheirsOpen {
			// The reviews of approval list with something prepared, or held or failed
			// (openspec/changes/archive/2026-12-23-approval-marks design.md 1 章), the same under a group.
			t := cr.TheirsOpen[j]
			m := cr.reviewOf(t.ChangeID)
			if m == nil || !m.waits() || (grouped[t.ChangeID] && !m.stuck()) {
				continue
			}
			r := dashTheirsRow(cr, k, &t)
			r.Section, r.Lane, r.Author, r.Head = DashApprovals, review.ItemLane("", false, t.Lane), authorOf(others, k, t.Number), m.Head
			out[DashApprovals] = append(out[DashApprovals], r)
		}
	}
	for i := range mine {
		p := mine[i]
		author := termsafe.Text("")
		if others != nil {
			author = termsafe.VisibleText(ViewerLogin(others.Viewer))
		}
		out[DashMine] = append(out[DashMine], DashRow{Section: DashMine, Kind: DashMinePR, Key: p.RepoKey(), Repo: p.Repo,
			Number: p.Number, Title: p.Title, Author: author, Head: p.Head, Updated: p.UpdatedAt, GHDraft: p.Draft, Mine: &p})
	}
	for i := range planned {
		p := planned[i]
		out[DashLocal] = append(out[DashLocal], DashRow{Section: DashLocal, Kind: DashPlanned, Key: p.RepoKey(), Repo: p.Repo,
			Title: p.Branch, Head: p.Branch, Plan: &p})
	}
	// The stacks the rows are layers of, each stack's rows one after another.
	dashStacks(out, byKey, others)
	for _, sec := range dashStackSections {
		GroupDashStacks(out[sec])
	}
	return out
}

// dashTheirsRow is the open change t of another person's pull request, of repository cr (of
// key k), as a row of section 1.
func dashTheirsRow(cr *CrossRepo, k string, t *TheirsRow) DashRow {
	return DashRow{Section: DashReview, Kind: DashTheirs, Key: k, Repo: cr.Name,
		Number: t.Number, Title: t.Title, Updated: t.Updated, ChangeID: t.ChangeID, Turn: t.Turn,
		States: t.ThreadStates, Drafts: t.Drafts, Proposals: t.Proposals, Many: cr.DashMany, Unread: t.Unread,
		AwaitingSince: t.AwaitingSince, Theirs: t, Review: cr.reviewOf(t.ChangeID)}
}

// reviewOf are the marks of change id's review, nil when they were not read.
func (r *CrossRepo) reviewOf(id string) *ReviewMark {
	if m, ok := r.Reviews[id]; ok {
		return &m
	}
	return nil
}

// authorOf is the author of pull request n of the repository of key k as GitHub's search
// has it ("" when it has not).
func authorOf(others *Others, k string, n int) termsafe.Text {
	if others != nil {
		for i := range others.PRs {
			if p := &others.PRs[i]; p.Number == n && p.RepoKey() == k {
				return p.Author
			}
		}
	}
	return ""
}

// SortDash puts the rows of section sec in their order (design-dashboard.md 2 章): 1 the
// newest update first, 2 the most threads waiting for your reply first, 3 the newest
// update first (local-canvas design-dash.md 2.3; a planned branch has none, and is last);
// alt (the key s) swaps the update's order and the replies' (for 3, your turn first). Rows
// alike keep the order of their IDs.
func SortDash(rows []DashRow, sec DashSection, alt bool) {
	byUpdate := func(a, b DashRow) int { return b.Updated.Compare(a.Updated) }
	byReplies := func(a, b DashRow) int {
		return cmp.Or(cmp.Compare(b.States.Unreplied, a.States.Unreplied), cmp.Compare(b.States.New, a.States.New))
	}
	byTurn := func(a, b DashRow) int { return cmp.Compare(turnRank(a), turnRank(b)) }
	byKind := func(a, b DashRow) int { return cmp.Compare(approvalRank(a), approvalRank(b)) }
	// The changes merged go after the open ones, and what their cleanups left last.
	byMerged := func(a, b DashRow) int { return cmp.Compare(mergedRank(a), mergedRank(b)) }
	var keys []func(a, b DashRow) int
	switch {
	case sec == DashApprovals && !alt:
		keys = []func(a, b DashRow) int{byKind, byUpdate}
	case sec == DashApprovals:
		keys = []func(a, b DashRow) int{byUpdate}
	case sec == DashReview && !alt, sec == DashMine && alt, sec == DashLocal && !alt:
		keys = []func(a, b DashRow) int{byUpdate}
	case sec == DashLocal:
		keys = []func(a, b DashRow) int{byTurn, byUpdate}
	default:
		keys = []func(a, b DashRow) int{byReplies, byUpdate}
	}
	if sec == DashMine {
		keys = slices.Insert(keys, 0, byMerged)
	}
	slices.SortStableFunc(rows, func(a, b DashRow) int {
		for _, k := range keys {
			if c := k(a, b); c != 0 {
				return c
			}
		}
		return cmp.Compare(a.ID(), b.ID())
	})
	// A stack goes where its row of the highest place is, its layers together, the upper
	// one first (openspec/changes/archive/2026-12-25-stacked-prs design-tui.md 2 章).
	GroupDashStacks(rows)
}

// dashGroupRow is group g of repository cr (of key k) as its band's row, its items' rows
// with it; the changes of the items waiting in it (waiting or blocked, as the list judges
// them) go in grouped.
func dashGroupRow(cr *CrossRepo, k string, g *ListedGroup, grouped map[string]bool) DashRow {
	glane := review.LaneOf(g.Lane)
	row := DashRow{Section: DashApprovals, Kind: DashGroup, Key: k, Repo: cr.Name, Updated: g.Summary.CreatedAt,
		Title: g.Summary.ReasonLine, Group: g, Lane: glane}
	for i := range g.Items {
		it := &g.Items[i]
		ir := DashRow{Section: DashApprovals, Kind: DashGroupItem, Key: k, Repo: cr.Name, Updated: g.Summary.CreatedAt,
			ChangeID: it.ChangeID, Group: g, GroupItem: it}
		waiting := false
		switch review.GroupItemState(it.State) {
		case review.GroupWaiting, review.GroupBlocked:
			waiting = true
		}
		ir.Lane = review.ItemLane(glane, waiting, changeLane(cr, it.ChangeID))
		for _, c := range cr.Rows {
			if c.ChangeID == it.ChangeID {
				ir.Number, ir.Title, ir.Turn, ir.Change = c.PRNumber, c.Title, c.Turn, &c
				break
			}
		}
		if ir.Change == nil {
			for _, t := range cr.TheirsOpen {
				if t.ChangeID == it.ChangeID {
					ir.Number, ir.Title, ir.Turn, ir.Theirs = t.Number, t.Title, t.Turn, &t
					break
				}
			}
		}
		if it.Kind == ScreenReview && ir.Theirs != nil && (waiting || it.State == string(review.GroupChanged)) {
			// (one excluded or sent shows no marks: openspec/changes/archive/2026-12-23-approval-marks design.md 2.3)
			ir.Review = cr.reviewOf(it.ChangeID)
		}
		if waiting {
			grouped[it.ChangeID] = true
		}
		row.GroupItems = append(row.GroupItems, ir)
	}
	return row
}

// changeLane is the lane of change id of repository cr, as last read ("" when it is not
// among its rows).
func changeLane(cr *CrossRepo, id string) review.Lane {
	if id == "" {
		return ""
	}
	for _, c := range cr.Rows {
		if c.ChangeID == id {
			return c.Lane
		}
	}
	for _, t := range cr.TheirsOpen {
		if t.ChangeID == id {
			return t.Lane
		}
	}
	for _, c := range cr.Closed {
		if c.ChangeID == id {
			return c.Lane
		}
	}
	return ""
}

// mergedRank is a row's place in section 2: the open ones, those closed, what is left.
func mergedRank(r DashRow) int {
	switch {
	case r.Kind == DashLeft:
		return 2
	case r.Closed:
		return 1
	}
	return 0
}

// approvalRank is a row's place in section 4: a request open, one with proposals waiting,
// one ended, the groups of approvals (the newest first), then the approvals.
func approvalRank(r DashRow) int {
	q := r.Request
	switch {
	case r.Kind == DashGroup || r.Kind == DashGroupItem:
		return 3
	case q == nil:
		return 4
	case q.Open():
		return 0
	case q.Waiting > 0:
		return 1
	}
	return 2
}

// turnRank is a row's place by whose turn it is: yours, the agent's, then the rest.
func turnRank(r DashRow) int {
	switch r.Turn {
	case "user":
		return 0
	case "agent":
		return 1
	}
	return 2
}
