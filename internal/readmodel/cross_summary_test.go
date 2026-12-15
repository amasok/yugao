package readmodel

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/domain/review"
)

// Screen 1's counts and order (openspec/changes/archive/2026-12-15-cross-repo-first design.md 2.1, tasks 1.2
// and 1.3).

func names(ss []RepoSummary) string {
	var out []string
	for _, s := range ss {
		out = append(out, s.Name)
	}
	return strings.Join(out, ",")
}

func byName(t *testing.T, ss []RepoSummary, name string) RepoSummary {
	t.Helper()
	for _, s := range ss {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no %s in %s", name, names(ss))
	return RepoSummary{}
}

func okRepo(name string, marks ...string) CrossRepo {
	r := CrossRepo{Name: name, Key: "/k/" + name, Status: CrossOK, GitHub: "acme/" + name}
	for _, m := range marks {
		r.Rows = append(r.Rows, CrossRow{Repo: name, Key: r.Key, Mark: m})
	}
	return r
}

func TestSummarizeReposGroups(t *testing.T) {
	t.Parallel()
	failed := okRepo("a-failed", MarkUser, MarkFailed)
	closed := okRepo("b-closed", MarkPRClosed)
	nodata := CrossRepo{Name: "c-nodata", Key: "/k/c-nodata", Status: CrossNoData, GitHub: "acme/c-nodata"}
	loading := CrossRepo{Name: "d-loading", Key: "/k/d-loading"}
	nothing := okRepo("e-nothing")
	agent := okRepo("f-agent", MarkAgent)
	nothing2 := okRepo("a-nothing")
	others := &Others{PRs: []OtherPR{{Key: nodata.Key, Repo: nodata.Name, Number: 3, Ask: "direct"}}}
	got := SummarizeRepos([]CrossRepo{nothing, loading, agent, nodata, closed, failed, nothing2}, others, nil, nil)
	if want := "a-failed,b-closed,c-nodata,f-agent,d-loading,a-nothing,e-nothing"; names(got) != want {
		t.Errorf("order = %s, want %s", names(got), want)
	}
	for name, want := range map[string]int{"a-failed": AttentionAct, "b-closed": AttentionYou, "c-nodata": AttentionYou,
		"f-agent": AttentionLater, "d-loading": AttentionState, "e-nothing": AttentionNothing} {
		if s := byName(t, got, name); s.Attention != want {
			t.Errorf("%s attention = %d, want %d (%+v)", name, s.Attention, want, s)
		}
	}
	if s := byName(t, got, "d-loading"); s.State != RepoLoading {
		t.Errorf("loading state = %q", s.State)
	}
	if s := byName(t, got, "a-failed"); s.Failed != 1 || s.User != 1 {
		t.Errorf("a-failed = %+v", s)
	}
}

func TestSummarizeReposAsks(t *testing.T) {
	t.Parallel()
	api := okRepo("api")
	web := okRepo("web")
	cut := okRepo("cut")
	cut.GitHub = "other/cut"
	more := okRepo("more")
	others := &Others{
		PRs: []OtherPR{
			{Key: api.Key, Number: 1, Ask: "direct"},
			{Key: api.Key, Number: 1, Ask: "team"}, // the same PR: once, asked of the user
			{Key: api.Key, Number: 2, Ask: "team"},
			{Key: api.Key, Number: 3, Ask: "none"},
			{Key: web.Key, Number: 4, Ask: "team"},
			{Key: more.Key, Number: 5, Ask: "direct"},
		},
		Notes: []RepoNote{
			{Key: more.Key, Repo: "more", Kind: NoteMore},
			{Repo: "Other", Kind: NoteOwnerCut},
		},
	}
	got := SummarizeRepos([]CrossRepo{api, web, cut, more}, others, nil, nil)
	a := byName(t, got, "api")
	if a.Asks == nil || *a.Asks != 2 || a.AsksYou == nil || *a.AsksYou != 1 || a.Attention != AttentionYou {
		t.Errorf("api = %+v", a)
	}
	w := byName(t, got, "web")
	if w.Asks == nil || *w.Asks != 1 || *w.AsksYou != 0 || w.Attention != AttentionLater {
		t.Errorf("web = %+v", w)
	}
	for _, name := range []string{"cut", "more"} {
		if s := byName(t, got, name); s.Asks != nil || s.AsksYou != nil {
			t.Errorf("%s asks = %v, want unknown", name, s.Asks)
		}
	}
	unread := okRepo("unread")
	got = SummarizeRepos([]CrossRepo{unread}, &Others{Notes: []RepoNote{{Key: unread.Key, Kind: NoteUnreadable}}}, nil, nil)
	if got[0].Asks != nil {
		t.Errorf("an unreadable repository's asks = %v", *got[0].Asks)
	}
	// Before GitHub is read: unknown, not 0.
	got = SummarizeRepos([]CrossRepo{api}, nil, nil, nil)
	if got[0].Asks != nil || got[0].Mine != nil || got[0].Planned != nil {
		t.Errorf("before reading = %+v", got[0])
	}
	// Read with nothing asked: 0, not unknown.
	got = SummarizeRepos([]CrossRepo{api}, &Others{}, nil, &StatusPlanned{State: PlannedOK})
	if got[0].Asks == nil || *got[0].Asks != 0 || got[0].Mine == nil || got[0].Planned == nil || got[0].Attention != AttentionNothing {
		t.Errorf("read with none = %+v", got[0])
	}
}

func TestSummarizeReposTheirsMinePlanned(t *testing.T) {
	t.Parallel()
	r := okRepo("api")
	r.TheirsOpen = []TheirsRow{{Number: 1, Turn: "agent"}, {Number: 2, Turn: "user"}}
	r.TheirsFetch = map[int]bool{1: true}
	r.TheirsAwaiting = map[int]int{1: 2, 2: 1}
	r.Rows = []CrossRow{{Mark: MarkAgent, Awaiting: 3}}
	mine := []MinePR{{Key: r.Key, Number: 9}, {Key: "/k/else", Number: 8}}
	planned := &StatusPlanned{State: PlannedOK, Rows: []PlannedRow{{Key: r.Key}, {Key: r.Key}}}
	s := SummarizeRepos([]CrossRepo{r}, &Others{}, mine, planned)[0]
	if s.TheirsUser != 1 || s.NewPush != 1 || s.Answered != 3 || s.Awaiting != 3 || *s.Mine != 1 || *s.Planned != 2 || s.Attention != AttentionYou {
		t.Errorf("summary = %+v", s)
	}
	only := okRepo("plan")
	s = SummarizeRepos([]CrossRepo{only}, nil, nil, &StatusPlanned{State: PlannedOK, Rows: []PlannedRow{{Key: only.Key}}})[0]
	if s.Attention != AttentionLater {
		t.Errorf("planned only = %+v", s)
	}
	// The mine search failed: unknown.
	s = SummarizeRepos([]CrossRepo{r}, &Others{MineNote: "x"}, mine, nil)[0]
	if s.Mine != nil {
		t.Errorf("mine after a failed search = %d", *s.Mine)
	}
}

func TestTheirsOpenOf(t *testing.T) {
	t.Parallel()
	id := func(tail string) string { return "chg_01M942345S9R3877DVM4VNZB" + tail }
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	ts := []review.CrossTheirs{
		{Number: 1, ID: id("T1"), Title: "Fix\x1b[31m‮parser\n", Turn: "user", Head: a, PRState: review.PROpen, PRHead: b},
		{Number: 2, ID: id("T2"), Title: strings.Repeat("x", 400), Turn: "agent", Head: a, PRState: review.PROpen, PRHead: a}, // same head
		{Number: 3, ID: id("T3"), Turn: "bogus", Head: a, PRState: review.PROpen, PRHead: "zz"},                               // invalid head
		{Number: 4, ID: id("T4"), Head: a, PRState: review.PRClosed, PRHead: b},                                               // closed
		{Number: 1, ID: id("T5"), Head: a, PRState: review.PROpen, PRHead: b},                                                 // the same number again
		{Number: 0, ID: id("T6")}, {Number: 1 << 40, ID: id("T7")}, {Number: 8, ID: "bad id"}, // not shown
	}
	rows, fetch := TheirsOpenOf(ts)
	if len(rows) != 4 {
		t.Fatalf("rows = %+v", rows)
	}
	if len(fetch) != 1 || !fetch[1] {
		t.Errorf("fetch = %v, want only #1", fetch)
	}
	title := rows[0].Title.String()
	if strings.ContainsAny(title, "\x1b‮") {
		t.Errorf("title not made safe: %q", title)
	}
	if n := utf8.RuneCountInString(rows[1].Title.String()); n > 256 {
		t.Errorf("title of %d characters", n)
	}
	if rows[2].Turn != "?" {
		t.Errorf("turn = %q", rows[2].Turn)
	}
	many := make([]review.CrossTheirs, 0, review.MaxOpenTheirs+5)
	for i := range review.MaxOpenTheirs + 5 {
		many = append(many, review.CrossTheirs{Number: int64(i + 1), ID: id("T1")})
	}
	if rows, _ := TheirsOpenOf(many); len(rows) != review.MaxOpenTheirs {
		t.Errorf("rows beyond the bound: %d", len(rows))
	}
}
