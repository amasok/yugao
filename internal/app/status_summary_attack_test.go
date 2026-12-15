package app

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on the status's summaries (cross-repo-first design.md 6, tasks 5): the counts of
// GitHub and of the planned branches are there only when they were read, and the filters
// do not move a repository's counts.

func summaryJSON(t *testing.T, s *readmodel.RepoSummary) map[string]any {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func noGitHubKeys(t *testing.T, what string, st readmodel.Status) {
	t.Helper()
	if len(st.Repos) == 0 {
		t.Fatalf("%s: no repos", what)
	}
	for _, r := range st.Repos {
		if r.Summary == nil {
			t.Fatalf("%s: %s has no summary", what, r.Name)
		}
		m := summaryJSON(t, r.Summary)
		for _, k := range []string{"asks", "asks_you", "mine", "planned"} {
			if _, ok := m[k]; ok {
				t.Errorf("%s: %s has %q: %v", what, r.Name, k, m)
			}
		}
		if _, ok := m["attention"]; !ok {
			t.Errorf("%s: %s has no attention", what, r.Name)
		}
	}
}

// Reviews asked for but not read (a wait, unavailable, a failure, a time out, no reader):
// no GitHub key, though one's own counts are still there.
func TestStatusSummaryReviewsNotRead(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		err  error
		wait bool
		none bool
	}{
		{name: "wait", err: &WaitError{RetryAfter: 2 * time.Second, Why: tJustRead}},
		{name: "unavailable", err: &unavailableError{why: "x"}},
		{name: "no repo", err: ErrNoReviewRepo},
		{name: "failed", err: errors.New("boom")},
		{name: "timed out", wait: true},
		{name: "no reader", none: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			folders, peeker, r, clock := summaryFixture(t)
			r.err = c.err
			if c.wait {
				r.wait = make(chan struct{})
				defer close(r.wait)
			}
			st := NewStatus(readmodel.StatusFolder, folders, peeker, clock)
			if !c.none {
				st = st.WithReviews(r)
			}
			st.reviewsMax = 30 * time.Millisecond
			got, err := st.ReadWith(context.Background(), StatusAsk{Reviews: true})
			if err != nil {
				t.Fatal(err)
			}
			if got.Reviews == nil || got.Reviews.State == readmodel.ReviewsOK {
				t.Fatalf("reviews %+v", got.Reviews)
			}
			noGitHubKeys(t, c.name, got)
			if api := summaryOf(t, got, "api"); api.User != 1 || api.Group != "you" {
				t.Errorf("api = %+v", api)
			}
			if c.wait {
				return // a second reading would meet the first, still waiting
			}
			// The same with a filter: the reviews not read, nothing of GitHub's counted.
			got, err = st.ReadWith(context.Background(), StatusAsk{Reviews: true, Repo: "api"})
			if err != nil {
				t.Fatal(err)
			}
			noGitHubKeys(t, c.name+" filtered", got)
		})
	}
}

// Without --reviews the reader is never asked for the summaries, with every filter.
func TestStatusSummaryNeverAsksGitHub(t *testing.T) {
	t.Parallel()
	folders, peeker, r, clock := summaryFixture(t)
	st := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r)
	for _, ask := range []StatusAsk{{}, {Repo: "api"}, {Author: "@me"}, {Author: "alice"}, {Author: "me"}} {
		got, err := st.ReadWith(context.Background(), ask)
		if err != nil {
			t.Fatalf("%+v: %v", ask, err)
		}
		for _, repo := range got.Repos {
			if repo.Summary == nil {
				t.Fatalf("%+v: %s no summary", ask, repo.Name)
			}
		}
		if len(got.Repos) > 0 {
			noGitHubKeys(t, "no reviews", got)
		}
	}
	if r.calls != 0 {
		t.Errorf("GitHub read %d times", r.calls)
	}
}

// What GitHub could not tell of a repository is not a zero: its note, the rows beyond the
// bound, the owner cut, or the viewer's search cut.
func TestStatusSummaryUnknownCounts(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		edit     func(o *readmodel.Others)
		asksNil  []string // repositories with asks unknown
		mineNil  []string
		wantMine bool // web's mine is known
	}{
		{name: "unreadable api", edit: func(o *readmodel.Others) {
			o.Notes = []readmodel.RepoNote{{Key: "api", Repo: "api", Kind: readmodel.NoteUnreadable}}
		}, asksNil: []string{"api"}, wantMine: true},
		{name: "more in web", edit: func(o *readmodel.Others) {
			o.Notes = []readmodel.RepoNote{{Key: "web", Repo: "web", Kind: readmodel.NoteMore}}
		}, asksNil: []string{"web"}, wantMine: true},
		{name: "owner cut", edit: func(o *readmodel.Others) {
			o.Notes = []readmodel.RepoNote{{Repo: "acme", Kind: readmodel.NoteOwnerCut}}
		}, asksNil: nil, wantMine: true},
		{name: "mine partial", edit: func(o *readmodel.Others) { o.MinePartial = true }, mineNil: []string{"api", "web"}},
		{name: "mine note", edit: func(o *readmodel.Others) { o.MineNote = "failed" }, mineNil: []string{"api", "web"}},
		{name: "not read repos", edit: func(o *readmodel.Others) { o.ReadRepos = map[string]bool{"x/y": true} }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			folders, peeker, r, clock := summaryFixture(t)
			folders.reg.Repos = []RegisteredRepo{{Name: "api", GitHub: "acme/api"}, {Name: "web", GitHub: "acme/web"}}
			c.edit(&r.o)
			got, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
				ReadWith(context.Background(), StatusAsk{Reviews: true})
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"api", "web"} {
				s := summaryOf(t, got, name)
				m := summaryJSON(t, s)
				notRead := c.name == "not read repos"
				asksUnknown := notRead || contains(c.asksNil, name)
				if c.name == "owner cut" {
					asksUnknown = true // acme owns both
				}
				if _, has := m["asks"]; has == asksUnknown {
					t.Errorf("%s asks: %v", name, m)
				}
				if _, has := m["asks_you"]; has == asksUnknown {
					t.Errorf("%s asks_you: %v", name, m)
				}
				mineUnknown := notRead || contains(c.mineNil, name)
				if _, has := m["mine"]; has == mineUnknown {
					t.Errorf("%s mine: %v", name, m)
				}
			}
		})
	}
}

// A repository whose store could not be read is a summary of its state, not of nothing.
func TestStatusSummaryUnreadableRepo(t *testing.T) {
	t.Parallel()
	clock := &fakeClock{now: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)}
	folders := &fakeFolders{reg: Registration{Repos: []RegisteredRepo{{Name: "api"}, {Name: "db"}}}}
	peeker := newStatusPeeker(map[string]readmodel.CrossRepo{"api": {Name: "api", Status: readmodel.CrossOK}})
	peeker.fail["db"] = store.ErrBusy
	got, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).ReadWith(context.Background(), StatusAsk{})
	if err != nil {
		t.Fatal(err)
	}
	db := summaryOf(t, got, "db")
	if db.State == readmodel.CrossOK || db.State == "" || db.Group != "state" {
		t.Errorf("db = %+v", db)
	}
	if api := summaryOf(t, got, "api"); api.Group != "nothing" || api.State != readmodel.CrossOK {
		t.Errorf("api = %+v", api)
	}
	noGitHubKeys(t, "unreadable", got)
}

// The planned counts are there only with --planned, and only when they were all read.
func TestStatusSummaryPlanned(t *testing.T) {
	t.Parallel()
	row := func(repo, branch string) readmodel.PlannedRow {
		return readmodel.PlannedRow{Repo: repo, Branch: termsafe.Text(branch), Worktree: "w"}
	}
	var many []readmodel.PlannedRow
	for i := range readmodel.MaxPlannedRows + 5 {
		many = append(many, row("api", "b"+strings.Repeat("x", i%7)+string(rune('a'+i%26))))
	}
	cases := []struct {
		name    string
		p       readmodel.StatusPlanned
		ask     bool
		hasKeys map[string]int // repository -> planned; absent: no key
	}{
		{name: "ok", ask: true, p: readmodel.StatusPlannedOf([]readmodel.PlannedRepo{{Name: "api", Rows: []readmodel.PlannedRow{row("api", "a"), row("api", "b")}}, {Name: "web"}}),
			hasKeys: map[string]int{"api": 2, "web": 0}},
		{name: "not asked", ask: false, p: readmodel.StatusPlannedOf([]readmodel.PlannedRepo{{Name: "api", Rows: []readmodel.PlannedRow{row("api", "a")}}})},
		{name: "unavailable", ask: true, p: readmodel.PlannedNotRead("no place")},
		{name: "beyond the bound", ask: true, p: readmodel.StatusPlannedOf([]readmodel.PlannedRepo{{Name: "api", Rows: many}})},
		{name: "a repository unreadable", ask: true, p: readmodel.StatusPlannedOf([]readmodel.PlannedRepo{
			{Name: "api", Rows: []readmodel.PlannedRow{row("api", "a")}, Text: "unreadable"}, {Name: "web", Rows: []readmodel.PlannedRow{row("web", "w1")}}}),
			hasKeys: map[string]int{"web": 1}},
		{name: "a repository cut", ask: true, p: readmodel.StatusPlannedOf([]readmodel.PlannedRepo{
			{Name: "api", Rows: []readmodel.PlannedRow{row("api", "a")}, More: 3}, {Name: "web", Rows: []readmodel.PlannedRow{row("web", "w1")}}}),
			hasKeys: map[string]int{"web": 1}},
		// Folders that did not check out are not planned branches: the count is known.
		{name: "excluded folders", ask: true, p: readmodel.StatusPlannedOf([]readmodel.PlannedRepo{
			{Name: "api", Rows: []readmodel.PlannedRow{row("api", "a")}, Excluded: 1, NoBranch: 2}, {Name: "web"}}),
			hasKeys: map[string]int{"api": 1, "web": 0}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			folders, peeker, _, clock := summaryFixture(t)
			called := 0
			st := NewStatus(readmodel.StatusFolder, folders, peeker, clock).
				WithPlanned(PlannedReaderFunc(func(context.Context) readmodel.StatusPlanned { called++; return c.p }))
			got, err := st.ReadWith(context.Background(), StatusAsk{Planned: c.ask})
			if err != nil {
				t.Fatal(err)
			}
			if !c.ask && called != 0 {
				t.Errorf("the planned branches read without --planned")
			}
			for _, name := range []string{"api", "web"} {
				m := summaryJSON(t, summaryOf(t, got, name))
				want, has := c.hasKeys[name]
				v, got := m["planned"]
				if got != has || (has && int(v.(float64)) != want) {
					t.Errorf("%s planned = %v (%v), want %d (%v)", name, v, got, want, has)
				}
			}
		})
	}
}

// Whatever the filter, a repository's summary is the same as unfiltered: --repo by name,
// by key, and for an owner/name registered twice.
func TestStatusSummaryFilterKeepsCounts(t *testing.T) {
	t.Parallel()
	clock := &fakeClock{now: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)}
	folders := &fakeFolders{reg: Registration{Repos: []RegisteredRepo{
		{Key: "/a/web", Name: "web", GitHub: "o/web"},
		{Key: "/b/web", Name: "web", GitHub: "o/web", Duplicate: true},
		{Key: "/a/api", Name: "api", GitHub: "o/api"},
	}}}
	peeker := newStatusPeeker(map[string]readmodel.CrossRepo{
		"/a/web": {Name: "web", Status: readmodel.CrossOK, Rows: []readmodel.CrossRow{{Key: "/a/web", Repo: "web", Head: "h", Mark: readmodel.MarkAgent}}},
		"/a/api": {Name: "api", Status: readmodel.CrossOK},
	})
	r := &stubReviews{o: readmodel.Others{ReadAt: clock.Now(), Viewer: "me",
		PRs: []readmodel.OtherPR{
			{Key: "/a/web", Repo: "web", Number: 1, Author: "alice", Ask: "direct"},
			{Key: "/a/web", Repo: "web", Number: 2, Author: "bob", Ask: "team"},
			{Key: "/a/api", Repo: "api", Number: 3, Author: "alice", Ask: "none"},
		},
		Mine: []readmodel.MinePR{{Key: "/a/web", Repo: "web", Number: 9, Head: "mine", Base: "main", UpdatedAt: clock.Now()}}}}
	st := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r)
	whole, err := st.ReadWith(context.Background(), StatusAsk{Reviews: true})
	if err != nil {
		t.Fatal(err)
	}
	byKey := func(s readmodel.Status) map[string]readmodel.RepoSummary {
		out := map[string]readmodel.RepoSummary{}
		for _, repo := range s.Repos {
			if repo.Summary == nil {
				t.Fatalf("%s: no summary", repo.RepoKey())
			}
			out[repo.RepoKey()] = *repo.Summary
		}
		return out
	}
	all := byKey(whole)
	if len(all) != 3 {
		t.Fatalf("repos %v", all)
	}
	// Mine is not known while a clone of the same owner/name could not be read (the
	// duplicate entry is unreadable): UnlinkedMine cannot tell which are in yugao.
	if w := all["/a/web"]; w.Asks == nil || w.AsksYou == nil || w.Mine != nil || *w.Asks != 2 || *w.AsksYou != 1 {
		t.Fatalf("web = %+v", w)
	}
	for _, key := range []string{"/a/web", "/b/web", "/a/api", "api"} {
		got, err := st.ReadWith(context.Background(), StatusAsk{Reviews: true, Repo: key})
		if err != nil {
			t.Fatalf("--repo %s: %v", key, err)
		}
		if len(got.Repos) != 1 {
			t.Fatalf("--repo %s: repos %d", key, len(got.Repos))
		}
		k := got.Repos[0].RepoKey()
		if g := byKey(got)[k]; !reflect.DeepEqual(g, all[k]) {
			t.Errorf("--repo %s:\nfiltered %+v\nwhole    %+v", key, g, all[k])
		}
	}
	// The name "web" is two registrations: refused, not guessed.
	if _, err := st.ReadWith(context.Background(), StatusAsk{Reviews: true, Repo: "web"}); !errors.Is(err, ErrStatusRepoAmbiguous) {
		t.Errorf("--repo web: %v", err)
	}
	// The viewer's own login is @me once the reviews were read, and not without them.
	me, err := st.ReadWith(context.Background(), StatusAsk{Reviews: true, Author: "@me"})
	if err != nil {
		t.Fatal(err)
	}
	login, err := st.ReadWith(context.Background(), StatusAsk{Reviews: true, Author: "me"})
	if err != nil {
		t.Fatal(err)
	}
	if a, b := byKey(me), byKey(login); !reflect.DeepEqual(a, b) {
		t.Errorf("@me %+v\nme %+v", a, b)
	}
	for k, s := range byKey(me) {
		if s.Asks == nil || *s.Asks != 0 || s.AsksYou == nil || *s.AsksYou != 0 {
			t.Errorf("--author @me %s asks %+v", k, s)
		}
	}
	noReviews, err := st.ReadWith(context.Background(), StatusAsk{Author: "me"})
	if err != nil {
		t.Fatal(err)
	}
	if len(noReviews.Repos) != 0 {
		t.Errorf("--author me without --reviews kept %d repos", len(noReviews.Repos))
	}
}

// Another's author: the repositories have no rows of the viewer's, and no summary is
// left over from the unfiltered counts.
func TestStatusSummaryAuthorOfAnother(t *testing.T) {
	t.Parallel()
	folders, peeker, r, clock := summaryFixture(t)
	st := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r)
	got, err := st.ReadWith(context.Background(), StatusAsk{Reviews: true, Author: "Alice"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Repos) != 0 {
		t.Errorf("repos %+v", got.Repos)
	}
}

// The summary has only counts and fixed words, whatever the names and titles read: a
// repository's name, a pull request's title and author never reach it.
func TestStatusSummaryHasNoNamesFromOutside(t *testing.T) {
	t.Parallel()
	evil := "\x1b]0;pwned\x07evil\u202e"
	clock := &fakeClock{now: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)}
	folders := &fakeFolders{reg: Registration{Repos: []RegisteredRepo{{Name: evil, GitHub: "o/evil"}}}}
	peeker := newStatusPeeker(map[string]readmodel.CrossRepo{evil: {Name: evil, Status: readmodel.CrossOK,
		Rows: []readmodel.CrossRow{{Repo: evil, Head: termsafe.Text(evil), Title: termsafe.Text(evil), Mark: readmodel.MarkUser}}}})
	r := &stubReviews{o: readmodel.Others{ReadAt: clock.Now(), Viewer: "me",
		PRs:  []readmodel.OtherPR{{Repo: evil, Number: 1, Title: termsafe.Text(evil), Author: termsafe.Text(evil), Ask: "direct"}},
		Mine: []readmodel.MinePR{{Repo: evil, Number: 2, Title: termsafe.Text(evil), Head: termsafe.Text(evil), Base: "main", UpdatedAt: clock.Now()}}}}
	got, err := NewStatus(readmodel.StatusFolder, folders, peeker, clock).WithReviews(r).
		ReadWith(context.Background(), StatusAsk{Reviews: true})
	if err != nil {
		t.Fatal(err)
	}
	s := summaryOf(t, got, evil)
	m := summaryJSON(t, s)
	allowed := []string{"agent", "answered", "asks", "asks_you", "attention", "awaiting", "failed", "held", "mine",
		"new_push", "planned", "pr_closed", "sending", "state", "theirs_user", "user"}
	var keys []string
	for k, v := range m {
		keys = append(keys, k)
		switch x := v.(type) {
		case float64:
		case string:
			if k != "state" && k != "attention" {
				t.Errorf("%s is a string: %q", k, x)
			}
		default:
			t.Errorf("%s = %T", k, v)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !contains(allowed, k) {
			t.Errorf("unexpected key %q", k)
		}
	}
	b, _ := json.Marshal(s)
	for _, bad := range []string{"evil", "pwned", "\\u001b", "\\u202e"} {
		if strings.Contains(string(b), bad) {
			t.Errorf("summary %s has %q", b, bad)
		}
	}
	if m["state"] != readmodel.CrossOK || m["attention"] != "you" {
		t.Errorf("summary %s", b)
	}
}
