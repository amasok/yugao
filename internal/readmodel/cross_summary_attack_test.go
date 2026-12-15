package readmodel

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

func attentionOfRepo(t *testing.T, r CrossRepo, others *Others, mine []MinePR, planned *StatusPlanned) int {
	t.Helper()
	return SummarizeRepos([]CrossRepo{r}, others, mine, planned)[0].Attention
}

// Each boundary of the attention groups, one signal at a time.
func TestAttackSummarizeReposGroupBoundaries(t *testing.T) {
	t.Parallel()
	type tc struct {
		name   string
		repo   CrossRepo
		others *Others
		mine   []MinePR
		plan   *StatusPlanned
		want   int
	}
	with := func(r CrossRepo, f func(*CrossRepo)) CrossRepo { f(&r); return r }
	ok := okRepo("r")
	loading := CrossRepo{Name: "r", Key: "/k/r", GitHub: "acme/r"}
	asked := func(ask string) *Others {
		return &Others{PRs: []OtherPR{{Key: "/k/r", Number: 1, Ask: ask}}}
	}
	cases := []tc{
		{"one failure", okRepo("r", MarkFailed), nil, nil, nil, AttentionAct},
		{"held", okRepo("r", MarkHeld), nil, nil, nil, AttentionAct},
		{"sending", okRepo("r", MarkSending), nil, nil, nil, AttentionAct},
		{"failure beats user", okRepo("r", MarkUser, MarkFailed, MarkPRClosed), asked("direct"), nil, nil, AttentionAct},
		{"user turn", okRepo("r", MarkUser), nil, nil, nil, AttentionYou},
		{"closed pr", okRepo("r", MarkPRClosed), nil, nil, nil, AttentionYou},
		{"awaiting reply", okRepo("r", MarkAgent).withAwaiting(1), nil, nil, nil, AttentionYou},
		{"theirs user turn", with(ok, func(r *CrossRepo) { r.TheirsOpen = []TheirsRow{{Number: 1, Turn: "user"}} }), nil, nil, nil, AttentionYou},
		{"theirs agent turn only", with(ok, func(r *CrossRepo) { r.TheirsOpen = []TheirsRow{{Number: 1, Turn: "agent"}} }), nil, nil, nil, AttentionNothing},
		{"theirs unknown turn only", with(ok, func(r *CrossRepo) { r.TheirsOpen = []TheirsRow{{Number: 1, Turn: "?"}} }), nil, nil, nil, AttentionNothing},
		{"answered", with(ok, func(r *CrossRepo) {
			r.TheirsOpen = []TheirsRow{{Number: 1, Turn: "agent"}}
			r.TheirsAwaiting = map[int]int{1: 1}
		}), nil, nil, nil, AttentionYou},
		{"answer for a pr not open is not counted", with(ok, func(r *CrossRepo) { r.TheirsAwaiting = map[int]int{9: 4} }), nil, nil, nil, AttentionNothing},
		{"new push", with(ok, func(r *CrossRepo) {
			r.TheirsOpen = []TheirsRow{{Number: 1, Turn: "agent"}}
			r.TheirsFetch = map[int]bool{1: true}
		}), nil, nil, nil, AttentionYou},
		{"new push for a pr not shown", with(ok, func(r *CrossRepo) { r.TheirsFetch = map[int]bool{1: true} }), nil, nil, nil, AttentionNothing},
		{"asked of you", ok, asked("direct"), nil, nil, AttentionYou},
		{"asked of a team", ok, asked("team"), nil, nil, AttentionLater},
		{"not asked", ok, asked("none"), nil, nil, AttentionNothing},
		{"agent turn", okRepo("r", MarkAgent), nil, nil, nil, AttentionLater},
		{"mine pr", ok, &Others{}, []MinePR{{Key: "/k/r", Number: 3}}, nil, AttentionLater},
		{"mine pr of another repo", ok, &Others{}, []MinePR{{Key: "/k/x", Number: 3}}, nil, AttentionNothing},
		{"planned", ok, nil, nil, &StatusPlanned{State: PlannedOK, Rows: []PlannedRow{{Key: "/k/r"}}}, AttentionLater},
		{"planned not ok is unknown", ok, nil, nil, &StatusPlanned{State: "other", Rows: []PlannedRow{{Key: "/k/r"}}}, AttentionNothing},
		{"no data", with(ok, func(r *CrossRepo) { r.Status = CrossNoData }), nil, nil, nil, AttentionState},
		{"no data but asked", with(ok, func(r *CrossRepo) { r.Status = CrossNoData }), asked("direct"), nil, nil, AttentionYou},
		{"no data but asked of a team", with(ok, func(r *CrossRepo) { r.Status = CrossNoData }), asked("team"), nil, nil, AttentionLater},
		{"missing", with(ok, func(r *CrossRepo) { r.Status = CrossMissing }), nil, nil, nil, AttentionState},
		{"loading", loading, nil, nil, nil, AttentionState},
		{"loading with GitHub read and nothing asked", loading, &Others{}, nil, nil, AttentionState},
		{"nothing", ok, &Others{}, nil, nil, AttentionNothing},
	}
	for _, c := range cases {
		if got := attentionOfRepo(t, c.repo, c.others, c.mine, c.plan); got != c.want {
			t.Errorf("%s: attention = %d, want %d", c.name, got, c.want)
		}
	}
}

// withAwaiting sets the first row's Awaiting.
func (r CrossRepo) withAwaiting(n int) CrossRepo {
	rows := append([]CrossRow(nil), r.Rows...)
	rows[0].Awaiting = n
	r.Rows = rows
	return r
}

// A repository GitHub could not be read for is never counted as having no asks, whatever
// the other notes say, and a note for one repository does not hide another's asks.
func TestAttackSummarizeReposUnknownIsNotZero(t *testing.T) {
	t.Parallel()
	a, b := okRepo("a"), okRepo("b")
	o := &Others{Notes: []RepoNote{
		{Key: a.Key, Kind: NoteUnreadable},
		{Key: "/k/zzz", Kind: NoteMore},
		{Repo: "OTHER", Kind: NoteOwnerCut},
	}}
	got := SummarizeRepos([]CrossRepo{a, b}, o, nil, nil)
	if s := byName(t, got, "a"); s.Asks != nil || s.AsksYou != nil {
		t.Errorf("a = %+v", s)
	}
	if s := byName(t, got, "b"); s.Asks == nil || *s.Asks != 0 || s.AsksYou == nil || *s.AsksYou != 0 {
		t.Errorf("b should be a known 0: %+v", s)
	}
	// An owner cut is matched without case, by the owner only.
	c := okRepo("c")
	c.GitHub = "Other/c"
	d := okRepo("d")
	d.GitHub = "Others/d" // prefix of the owner is not the owner
	e := okRepo("e")
	e.GitHub = "" // not a GitHub repository: not covered by an owner cut
	got = SummarizeRepos([]CrossRepo{c, d, e}, o, nil, nil)
	if byName(t, got, "c").Asks != nil {
		t.Error("c (owner cut) should be unknown")
	}
	if byName(t, got, "d").Asks == nil {
		t.Error("d is of another owner; its asks are known")
	}
	if byName(t, got, "e").Asks == nil {
		t.Error("e has no GitHub name; it is not cut")
	}
}

// Same group: by name, and a tie in name by key; the input order does not matter.
func TestAttackSummarizeReposOrderIsDeterministic(t *testing.T) {
	t.Parallel()
	mk := func(name, key string) CrossRepo {
		r := okRepo(name)
		r.Key = key
		return r
	}
	rs := []CrossRepo{mk("b", "/2"), mk("a", "/9"), mk("a", "/1"), mk("B", "/3"), okRepo("c", MarkAgent)}
	want := ""
	for i := range 5 {
		in := append([]CrossRepo(nil), rs...)
		// rotate
		in = append(in[i:], in[:i]...)
		got := SummarizeRepos(in, nil, nil, nil)
		var keys []string
		for _, s := range got {
			keys = append(keys, s.Name+s.Key)
		}
		g := strings.Join(keys, " ")
		if want == "" {
			want = g
		}
		if g != want {
			t.Errorf("order changed with the input: %s vs %s", g, want)
		}
	}
	// The agent-turn repository (group 3) comes first; then group 5 by name (byte order), ties by key.
	if want != "c/k/c B/3 a/1 a/9 b/2" {
		t.Errorf("order = %s", want)
	}
}

// Counts are bounded (a store can say anything) and never negative.
func TestAttackSummarizeReposCountsBounded(t *testing.T) {
	t.Parallel()
	r := okRepo("r")
	r.Rows = []CrossRow{{Mark: MarkUser, Awaiting: 1 << 40}, {Mark: MarkUser, Awaiting: -5}, {Awaiting: MaxCount + 1}}
	r.TheirsOpen = []TheirsRow{{Number: 1, Turn: "agent"}}
	r.TheirsAwaiting = map[int]int{1: 1 << 40}
	s := SummarizeRepos([]CrossRepo{r}, nil, nil, nil)[0]
	if s.Awaiting != MaxCount+1 || s.Answered != MaxCount+1 {
		t.Errorf("awaiting %d answered %d, want the cap %d", s.Awaiting, s.Answered, MaxCount+1)
	}
	r.Rows = []CrossRow{{Mark: MarkUser, Awaiting: -5}}
	r.TheirsAwaiting = map[int]int{1: -9}
	s = SummarizeRepos([]CrossRepo{r}, nil, nil, nil)[0]
	if s.Awaiting != 0 || s.Answered != 0 {
		t.Errorf("negative counts leaked: %+v", s)
	}
}

// An unknown mark counts for nothing; no repository, no summary.
func TestAttackSummarizeReposEmptyAndUnknownMarks(t *testing.T) {
	t.Parallel()
	if got := SummarizeRepos(nil, &Others{}, nil, nil); len(got) != 0 {
		t.Errorf("got %+v", got)
	}
	r := okRepo("r", "bogus", "")
	if s := SummarizeRepos([]CrossRepo{r}, nil, nil, nil)[0]; s.Attention != AttentionNothing {
		t.Errorf("unknown marks = %+v", s)
	}
}

// A pull request asked in two rows (direct and team, either order) counts once and is the user's.
func TestAttackSummarizeReposAskOrderIndependent(t *testing.T) {
	t.Parallel()
	r := okRepo("r")
	for _, order := range [][]string{{"direct", "team"}, {"team", "direct"}, {"team", "team"}} {
		var prs []OtherPR
		for _, a := range order {
			prs = append(prs, OtherPR{Key: r.Key, Number: 5, Ask: a})
		}
		s := SummarizeRepos([]CrossRepo{r}, &Others{PRs: prs}, nil, nil)[0]
		you := 0
		if order[0] == "direct" || order[1] == "direct" {
			you = 1
		}
		if *s.Asks != 1 || *s.AsksYou != you {
			t.Errorf("%v: asks %d you %d", order, *s.Asks, *s.AsksYou)
		}
	}
}

// What a sandbox could write: ids with controls, bad numbers, titles of control characters.
func TestAttackTheirsOpenOfHostile(t *testing.T) {
	t.Parallel()
	good := "chg_01M942345S9R3877DVM4VNZBA1"
	a := strings.Repeat("a", 40)
	rows, fetch := TheirsOpenOf([]review.CrossTheirs{
		{Number: 1, ID: good + "\x1b[2J", Title: "x"},     // an id with a control: not valid
		{Number: 1, ID: good, Title: "\x1b\x07\x00‮\n\t"}, // nothing left of the title
		{Number: 1, ID: "chg_01M942345S9R3877DVM4VNZBA2", Title: "dup"},
		{Number: -3, ID: good},
		{Number: 1<<31 - 1, ID: "chg_01M942345S9R3877DVM4VNZBA3", Title: strings.Repeat("あ", 5000), Turn: "agent\x1b", Head: a, PRState: review.PROpen, PRHead: strings.ToUpper(a)},
		{Number: 1 << 31, ID: "chg_01M942345S9R3877DVM4VNZBA4"},
	})
	if len(rows) != 2 || rows[0].Number != 1 || rows[0].ChangeID != good || strings.ContainsAny(rows[0].Title.String(), "\x1b\x07\x00‮") {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].ChangeID == "" || strings.ContainsAny(rows[0].ChangeID, "\x1b") {
		t.Errorf("id = %q", rows[0].ChangeID)
	}
	if rows[1].Number != 1<<31-1 || rows[1].Turn != "?" || len([]rune(rows[1].Title.String())) > 256 {
		t.Errorf("row 1 = number %d turn %q title %d", rows[1].Number, rows[1].Turn, len([]rune(rows[1].Title.String())))
	}
	if len(fetch) != 0 {
		t.Errorf("an upper-case head is not a valid oid: %v", fetch)
	}
	if rows, fetch := TheirsOpenOf(nil); rows != nil || fetch != nil {
		t.Errorf("nothing: %v %v", rows, fetch)
	}
}

// FetchNeeded: only an open pull request, a valid oid and a different head.
func TestAttackFetchNeeded(t *testing.T) {
	t.Parallel()
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	sha256 := strings.Repeat("c", 64)
	for _, c := range []struct {
		state, pr, head string
		want            bool
	}{
		{review.PROpen, b, a, true},
		{review.PROpen, a, a, false},
		{review.PROpen, "", a, false},
		{review.PROpen, "xyz", a, false},
		{review.PROpen, b + "\n", a, false},
		{review.PROpen, sha256, a, true},
		{review.PROpen, b, "", true},
		{review.PRClosed, b, a, false},
		{"", b, a, false},
		{"open", b, a, false},
	} {
		if got := review.FetchNeeded(c.state, c.pr, c.head); got != c.want {
			t.Errorf("FetchNeeded(%q, %q, %q) = %v", c.state, c.pr, c.head, got)
		}
	}
}
