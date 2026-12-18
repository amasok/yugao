package readmodel

import (
	"encoding/json"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
)

// The promise of `yugao status --json` (openspec/changes/archive/2026-12-05-status-jsondesign.md 4 章): its
// keys and the sets of its values, fixed here. A change of CrossRepo or CrossRow that makes
// this fail breaks the promise: keep it, or raise StatusSchemaVersion and say so in
// docs/cli.md.

// statusKeys are the keys of a status, nested ones as parent.key.
var statusKeys = []string{
	"mode", "note", "read_at", "repos", "schema_version", "totals",
	"repos.bare", "repos.more", "repos.name", "repos.read_at", "repos.reason", "repos.rows", "repos.scope", "repos.status", "repos.version",
	"repos.rows.approval", "repos.rows.awaiting", "repos.rows.base", "repos.rows.change_id", "repos.rows.checks",
	"repos.rows.handed_off_at", "repos.rows.head", "repos.rows.mark", "repos.rows.ops_failed", "repos.rows.ops_held",
	"repos.rows.ops_pending", "repos.rows.pr_number", "repos.rows.pr_state", "repos.rows.repo", "repos.rows.review_decision",
	"repos.rows.prj", "repos.rows.asagao",
	"repos.rows.round", "repos.rows.state", "repos.rows.synced_at", "repos.rows.title", "repos.rows.turn",
	"repos.rows.unresolved", "repos.rows.updated_at",
	"repos.summary", "repos.summary.agent", "repos.summary.answered", "repos.summary.asks", "repos.summary.asks_you",
	"repos.summary.attention", "repos.summary.awaiting", "repos.summary.failed", "repos.summary.held", "repos.summary.mine",
	"repos.summary.new_push", "repos.summary.planned", "repos.summary.pr_closed", "repos.summary.sending", "repos.summary.state",
	"repos.summary.theirs_user", "repos.summary.user",
	"totals.agent", "totals.awaiting", "totals.changes", "totals.failed", "totals.held", "totals.more", "totals.needs_you",
	"totals.pr_closed", "totals.repos_unread", "totals.sending", "totals.user",
}

// statusValues are the sets of the values of a row's keys ("" where the key may be left
// out, "?" a value of none of them).
var statusValues = map[string][]string{
	"turn":            {"user", "agent", "?"},
	"state":           {"open", "published", "?"},
	"approval":        {"", "publish_pr", "respond_pr", "merge_pr", "review_pr", "?"},
	"pr_state":        {"", "OPEN", "CLOSED", "MERGED", "?"},
	"review_decision": {"", "APPROVED", "CHANGES_REQUESTED", "REVIEW_REQUIRED", "?"},
	"checks":          {"", "SUCCESS", "FAILURE", "ERROR", "PENDING", "EXPECTED", "?"},
	"mark":            {"failed", "held", "sending", "user", "agent", "pr_closed"},
}

func keysOf(prefix string, v any, out map[string]bool) {
	switch v := v.(type) {
	case map[string]any:
		for k, x := range v {
			p := k
			if prefix != "" {
				p = prefix + "." + k
			}
			out[p] = true
			keysOf(p, x, out)
		}
	case []any:
		for _, x := range v {
			keysOf(prefix, x, out)
		}
	}
}

// A status with every key there: its keys are the promised ones, no more, no fewer.
func TestStatusKeys(t *testing.T) {
	now := time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC)
	row := CrossRowOf("api", review.CrossChange{ID: "c1", Head: "feat/x", Base: "main", Title: "t", Turn: "user", State: "published",
		Round: 2, PRNumber: 41, UpdatedAt: now, Unresolved: 1, Awaiting: 2, ApprovalKind: "respond_pr", OpsHeld: 1,
		PRState: "OPEN", ReviewDecision: "APPROVED", Checks: "SUCCESS", SyncedAt: now, HandedOffAt: now,
		Refs: review.Refs{Prj: "prj-x", PrjBy: "user", Asagao: "desk:3f9a", AsagaoBy: "agent"}})
	st := StatusOf(StatusFolder, []CrossRepo{{Name: "api", Scope: "acme/api", Status: CrossOlder, Reason: "r", Version: 3, Bare: true, Rows: []CrossRow{row}, More: 1, ReadAt: now, Stale: true}}, now, "n")
	one := 1
	st.Repos[0].Summary = &RepoSummary{State: CrossOlder, Asks: &one, AsksYou: &one, Mine: &one, Planned: &one, Group: "you"}
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	keysOf("", v, got)
	var keys []string
	for k := range got {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := slices.Clone(statusKeys)
	sort.Strings(want)
	if !reflect.DeepEqual(keys, want) {
		t.Errorf("keys = %v\nwant %v", keys, want)
	}
	if st.SchemaVersion != 1 || strings.Contains(string(b), "stale") {
		t.Errorf("status = %s", b)
	}
}

// reviewsKeys are the keys of a status's reviews (openspec/changes/archive/2026-12-08-status-reviews design.md
// 4 章), nested ones as parent.key. They are a promise as statusKeys are.
var reviewsKeys = []string{
	"reviews",
	"reviews.counts", "reviews.direct_more", "reviews.direct_note", "reviews.direct_note_kind", "reviews.external", "reviews.mine",
	"reviews.mine_notes", "reviews.more", "reviews.more_repos", "reviews.notes", "reviews.prs", "reviews.read_at", "reviews.reason",
	"reviews.retry_after_sec", "reviews.state", "reviews.team_more", "reviews.team_note", "reviews.team_note_kind", "reviews.viewer_teams_known",
	"reviews.counts.direct", "reviews.counts.mine", "reviews.counts.none", "reviews.counts.team",
	"reviews.mine.base", "reviews.mine.draft", "reviews.mine.head", "reviews.mine.number", "reviews.mine.repo",
	"reviews.mine.title", "reviews.mine.updated_at", "reviews.mine.worktree", "reviews.mine.reviews", "reviews.mine.comments",
	"reviews.mine_notes.kind", "reviews.mine_notes.repo", "reviews.mine_notes.text",
	"reviews.notes.kind", "reviews.notes.repo", "reviews.notes.text",
	"reviews.prs.answered", "reviews.prs.ask", "reviews.prs.author", "reviews.prs.draft", "reviews.prs.number",
	"reviews.prs.repo", "reviews.prs.reviewing_change", "reviews.prs.team_unsure", "reviews.prs.teams",
	"reviews.prs.title", "reviews.prs.updated_at", "reviews.prs.viewer_teams",
}

// A status with reviews and every key of them there: the keys are the status's and the
// reviews' promised ones, no more, no fewer; the states and asks are of their sets.
func TestStatusReviewsKeys(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	others := Others{ReadAt: now, TeamsKnown: true, DirectNote: "d", TeamNote: "t", DirectMore: 1, TeamMore: 2, MoreRepos: 1,
		Notes:    []RepoNote{{Repo: "docs", Text: "PR を読めません"}},
		MineFork: map[string]int{"api": 1},
		Mine: []MinePR{{Repo: "api", Number: 98, Title: "m", Head: "feat/m", Base: "main", Draft: true,
			UpdatedAt: now, Worktree: ".worktrees/m"}},
		PRs: []OtherPR{{Repo: "api", Number: 52, Title: "t", Author: "alice", Draft: true, Ask: "team",
			Teams: []termsafe.Text{"acme/x"}, ViewerTeams: []termsafe.Text{"acme/x"}, TeamsKnown: true, TeamUnsure: true, UpdatedAt: now}}}
	r := ReviewsOf(others, []CrossRepo{{Name: "api", Status: CrossOK, Theirs: map[int]string{52: "c-1"}, TheirsAwaiting: map[int]int{52: 2}}})
	r.More = 1
	st := StatusOf(StatusFolder, nil, now, "")
	st.Reviews = &r
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	keysOf("", v, got)
	var keys []string
	for k := range got {
		if strings.HasPrefix(k, "reviews") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	want := slices.Clone(reviewsKeys)
	sort.Strings(want)
	if !reflect.DeepEqual(keys, want) {
		t.Errorf("keys = %v\nwant %v", keys, want)
	}

	states := []string{ReviewsOK, ReviewsWait, ReviewsUnavailable, ReviewsFailed}
	if !reflect.DeepEqual(states, []string{"ok", "wait", "unavailable", "failed"}) {
		t.Errorf("states = %v", states)
	}
	asks := []string{"direct", "team", "none"}
	for _, ask := range append(slices.Clone(asks), "", "boss", "direct\x1b") {
		r := ReviewsOf(Others{PRs: []OtherPR{{Repo: "a", Number: 1, Ask: ask}}}, nil)
		got := r.PRs[0].Ask
		if !slices.Contains(asks, got) || (slices.Contains(asks, ask) && got != ask) {
			t.Errorf("ask %q = %q", ask, got)
		}
	}
}

// The values of a row are of their sets: each one kept, any other "?".
func TestStatusValues(t *testing.T) {
	set := func(c *review.CrossChange, key, v string) {
		switch key {
		case "turn":
			c.Turn = v
		case "state":
			c.State = v
		case "approval":
			c.ApprovalKind = v
		case "pr_state":
			c.PRState = v
		case "review_decision":
			c.ReviewDecision = v
		case "checks":
			c.Checks = v
		}
	}
	get := func(r CrossRow, key string) string {
		return map[string]string{"turn": r.Turn, "state": r.State, "approval": r.Approval, "pr_state": r.PRState,
			"review_decision": r.ReviewDecision, "checks": r.Checks}[key]
	}
	for key, values := range statusValues {
		if key == "mark" {
			continue
		}
		for _, v := range append(slices.Clone(values), "boss", "open\x1b") {
			c := review.CrossChange{Turn: "user", State: "open"}
			set(&c, key, v)
			got := get(CrossRowOf("api", c), key)
			if !slices.Contains(values, got) || (slices.Contains(values, v) && got != v) {
				t.Errorf("%s %q = %q", key, v, got)
			}
			// A value an empty key does not take is "?".
			if v == "" && !slices.Contains(values, "") && got != "?" {
				t.Errorf("%s \"\" = %q", key, got)
			}
		}
	}
	var marks []string
	for m := range markOrder {
		marks = append(marks, m)
	}
	sort.Strings(marks)
	want := slices.Clone(statusValues["mark"])
	sort.Strings(want)
	if !reflect.DeepEqual(marks, want) {
		t.Errorf("marks = %v, want %v", marks, want)
	}
	statuses := []string{CrossOK, CrossMissing, CrossNoData, CrossUnreadable, CrossOlder, CrossNewer}
	if !reflect.DeepEqual(statuses, []string{"ok", "missing", "nodata", "unreadable", "older", "newer"}) {
		t.Errorf("statuses = %v", statuses)
	}
	if StatusRepo != "repo" || StatusFolder != "folder" {
		t.Error("modes")
	}
}

// A store with too many threads to count (DashMany) has no threads in a status: not
// counted, not 0.
func TestStatusThreadsNotCounted(t *testing.T) {
	t.Parallel()
	st := StatusOf(StatusRepo, []CrossRepo{
		{Name: "many", Status: CrossOK, DashMany: true, Rows: []CrossRow{{ChangeID: "chg_a"}}},
		{Name: "none", Status: CrossOK},
	}, time.Now(), "")
	if st.Repos[0].Threads != nil {
		t.Errorf("many: threads = %+v, want none", *st.Repos[0].Threads)
	}
	if st.Repos[1].Threads == nil {
		t.Errorf("none: no threads, want 0")
	}
	b, err := json.Marshal(st.Repos[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"threads"`) {
		t.Errorf("many: %s has threads", b)
	}
}

// The totals count the rows by their marks; needs_you is user, held and failed.
func TestStatusTotals(t *testing.T) {
	rows := []CrossRow{
		{Mark: MarkUser, Awaiting: 2}, {Mark: MarkHeld}, {Mark: MarkAgent}, {Mark: MarkFailed},
		{Mark: MarkSending}, {Mark: MarkPRClosed, Awaiting: 1},
	}
	st := StatusOf(StatusRepo, []CrossRepo{{Name: "a", Status: CrossOK, Rows: rows, More: 3}, {Name: "b", Status: CrossNoData}}, time.Now(), "")
	want := StatusTotals{Changes: 6, NeedsYou: 3, User: 1, Agent: 1, Sending: 1, Held: 1, Failed: 1, PRClosed: 1, Awaiting: 3, More: 3, ReposUnread: 1}
	if st.Totals != want {
		t.Errorf("totals = %+v\nwant %+v", st.Totals, want)
	}
	if st.Repos[1].Rows == nil {
		t.Error("rows of b are null, not []")
	}
	// Every time is UTC (design.md 4 章).
	tokyo := time.FixedZone("JST", 9*3600)
	st = StatusOf(StatusRepo, []CrossRepo{{Name: "a", Status: CrossOK, ReadAt: time.Now().In(tokyo)}}, time.Now().In(tokyo), "")
	if st.ReadAt.Location() != time.UTC || st.Repos[0].ReadAt.Location() != time.UTC {
		t.Errorf("read_at = %v, %v", st.ReadAt, st.Repos[0].ReadAt)
	}
}
