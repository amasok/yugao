package tui

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on the dashboard's filters and preview tabs (tui-redesign stage 8, 8.4).

func filterModel(t *testing.T, opt CrossOptions) *CrossModel {
	t.Helper()
	pub := xrow("api", "chg_pub000000000000000000001", "user")
	pub.State, pub.PRNumber, pub.Title = "published", 7, "Mine published"
	pub.ThreadStates = readmodel.ThreadStateCounts{New: 1}
	merged := xrow("api", "chg_mrg000000000000000000001", "user")
	merged.State, merged.PRNumber, merged.Title, merged.PRState = "published", 8, "Mine merged", "MERGED"
	open := xrow("api", "chg_open00000000000000000001", "user")
	open.Title = "Local work"
	api := okRepo("api", pub, merged, open)
	api.Closed = []readmodel.CrossRow{
		{Repo: "api", Key: "api", ChangeID: "chg_gone0000000000000000001", State: "closed", Title: "Gone local", Updated: reposNow},
		{Repo: "api", Key: "api", ChangeID: "chg_gonepr00000000000000001", State: "closed", PRNumber: 9, Title: "Gone with PR", Updated: reposNow},
	}
	api.Theirs = map[int]string{52: "chg_their0000000000000000001"}
	api.TheirsOpen = []readmodel.TheirsRow{{Number: 52, ChangeID: "chg_their0000000000000000001", Title: "Add rate limiter"}}
	c := readModel(t, opt, 140, 40, regOf("api", "web", "infra"), map[string]readmodel.CrossRepo{"api": api}, false)
	c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: []readmodel.OtherPR{
		{Key: "api", Repo: "api", Number: 52, Title: "Add rate limiter", Author: "alice", Ask: "direct", UpdatedAt: reposNow.Add(-2 * time.Hour)},
		{Key: "api", Repo: "api", Number: 60, Title: "Team thing", Author: "carol", Ask: "team", TeamsKnown: true,
			ViewerTeams: []termsafe.Text{termsafe.TextOf("acme/core")}, UpdatedAt: reposNow.Add(-3 * time.Hour)},
		{Key: "web", Repo: "web", Number: 318, Title: "Fix header layout", Author: "bob", Ask: "direct", UpdatedAt: reposNow.Add(-time.Hour)},
		{Key: "web", Repo: "web", Number: 70, Title: "Docs only", Author: "alice", Ask: "none", UpdatedAt: reposNow.Add(-4 * time.Hour)},
		{Key: "web", Repo: "web", Number: 80, Title: "WIP stuff", Author: "bob", Ask: "direct", Draft: true, UpdatedAt: reposNow.Add(-5 * time.Hour)},
	}}})
	if c.page != pageDash {
		t.Fatalf("page %v", c.page)
	}
	return c
}

func typeDash(c *CrossModel, s string) {
	for _, r := range s {
		c.Update(keyMsg(string(r)))
	}
}

func numbers(c *CrossModel) []int {
	var out []int
	for _, r := range c.dashRows() {
		out = append(out, r.Number)
	}
	slices.Sort(out)
	return out
}

func slash(c *CrossModel, s string) {
	rpress(c, "/")
	c.dash.input = ""
	typeDash(c, s)
	rpress(c, "enter")
}

func TestDashFilterSlashWords(t *testing.T) {
	t.Parallel()
	c := filterModel(t, reposOpts())
	if got := numbers(c); !reflect.DeepEqual(got, []int{52, 60, 70, 80, 318}) {
		t.Fatalf("unfiltered = %v", got)
	}
	cases := []struct {
		in   string
		want []int
	}{
		{"repo:web", []int{70, 80, 318}},
		{"repo:acme/web", []int{70, 80, 318}},
		{"repo:api,web", []int{52, 60, 70, 80, 318}},
		{"to:@me", []int{52, 80, 318}},
		{"to:@acme/core", []int{60}},
		{"to:all", []int{52, 60, 70, 80, 318}},
		{"author:bob", []int{80, 318}},
		{"author:bob,carol", []int{60, 80, 318}},
		{"author:@bob", []int{80, 318}},
		{"is:draft", []int{80}},
		{"repo:web is:draft", []int{80}},
		{"rate", []int{52}},
		{"#318", []int{318}},
		{"HEADER", []int{318}},
	}
	for _, tc := range cases {
		c := filterModel(t, reposOpts())
		slash(c, tc.in)
		if c.dash.typing {
			t.Errorf("%q: still typing, status %q", tc.in, c.status)
			continue
		}
		if got := numbers(c); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q = %v, want %v", tc.in, got, tc.want)
		}
	}
}

// Words not known are underlined, said in the status, and leave the condition as it was.
func TestDashFilterSlashUnknownWords(t *testing.T) {
	t.Parallel()
	for _, in := range []string{"repo:nope", "to:everyone", "author:!!", "is:bogus", "foo:bar", "repo:", "repo:web,nope", "is:"} {
		c := filterModel(t, reposOpts())
		slash(c, "repo:web")
		before := c.dash.filters[c.dash.sec].clone()
		rpress(c, "/")
		c.dash.input = ""
		typeDash(c, in)
		rpress(c, "enter")
		if !c.dash.typing || len(c.dash.bad) == 0 {
			t.Errorf("%q: typing=%v bad=%v: an unknown word was taken", in, c.dash.typing, c.dash.bad)
			continue
		}
		if !c.isErr || c.status == "" {
			t.Errorf("%q: no error status (%q)", in, c.status)
		}
		if got := c.dash.filters[c.dash.sec]; !reflect.DeepEqual(got, before) {
			t.Errorf("%q changed the condition: %+v, was %+v", in, got, before)
		}
		if raw := c.View().Content; !strings.Contains(raw, "\x1b[4m") && !strings.Contains(raw, "\x1b[4;") {
			t.Errorf("%q: no underline in the screen", in)
		}
		// Typing on clears the underline; esc leaves the condition.
		rpress(c, "esc")
		if c.dash.typing || !reflect.DeepEqual(c.dash.filters[c.dash.sec], before) {
			t.Errorf("%q: esc did not cancel", in)
		}
	}
}

// f and / make the same condition, said alike on the line on top.
func TestDashFilterPickEqualsSlash(t *testing.T) {
	t.Parallel()
	a := filterModel(t, reposOpts())
	slash(a, "repo:api to:@me author:alice")

	b := filterModel(t, reposOpts())
	rpress(b, "f")
	if b.dash.pick == nil {
		t.Fatal("f did not open the pick screen")
	}
	choose := func(col int, label string) {
		for b.dash.pick.col != col {
			rpress(b, "tab")
		}
		opts := b.pickOpts(b.dash.pick, col, b.pickBase())
		i := slices.IndexFunc(opts, func(o pickOpt) bool { return o.label == label || o.val == label })
		if i < 0 {
			t.Fatalf("no %q in column %d: %+v", label, col, opts)
		}
		for range i {
			rpress(b, "j")
		}
		rpress(b, "space")
		for range i {
			rpress(b, "k")
		}
	}
	choose(0, "api")
	choose(1, "@me")
	choose(2, "alice")
	rpress(b, "enter")
	if b.dash.pick != nil {
		t.Fatal("enter did not close")
	}
	fa, fb := a.dash.filters[a.dash.sec], b.dash.filters[b.dash.sec]
	if !reflect.DeepEqual(fa, fb) {
		t.Errorf("/ made %+v, f made %+v", fa, fb)
	}
	la, lb := crossScreen(a), crossScreen(b)
	want := "repo:api to:@me author:alice"
	if !strings.Contains(la, want) || !strings.Contains(lb, want) {
		t.Errorf("top line differs from %q:\n/ :%s\nf :%s", want, la, lb)
	}
	// "/" again starts from the words of the condition.
	rpress(b, "/")
	if !strings.HasPrefix(b.dash.input, want) {
		t.Errorf("/ opened on %q", b.dash.input)
	}
}

// The counts of a column are those with the other columns' conditions on; zeros are grey
// and below the others; esc keeps the old condition; x clears one column.
func TestDashFilterPickCounts(t *testing.T) {
	t.Parallel()
	c := filterModel(t, reposOpts())
	rpress(c, "f")
	p := c.dash.pick
	counts := func(col int) map[string]int {
		out := map[string]int{}
		for _, o := range c.pickOpts(p, col, c.pickBase()) {
			out[o.val] = o.n
		}
		return out
	}
	repos := counts(0)
	if repos["api"] != 2 || repos["web"] != 3 || repos["infra"] != 0 {
		t.Errorf("repos = %v", repos)
	}
	opts := c.pickOpts(p, 0, c.pickBase())
	if opts[len(opts)-1].val != "infra" {
		t.Errorf("a zero is not last: %+v", opts)
	}
	// to:@me (column 2) changes the repositories' counts; the author's by the repository.
	p.f.to = "@me"
	repos = counts(0)
	if repos["api"] != 1 || repos["web"] != 2 {
		t.Errorf("repos with to:@me = %v", repos)
	}
	p.f.repos = []string{"web"}
	au := counts(2)
	if au["bob"] != 2 || au["alice"] != 0 || au["carol"] != 0 || au[""] != 2 {
		t.Errorf("authors with repo:web to:@me = %v", au)
	}
	for _, o := range c.pickOpts(p, 2, c.pickBase())[1:] {
		if o.n == 0 && o.val == "bob" {
			t.Errorf("bob grey")
		}
	}
	// The nonzero ones come before the zeros.
	seenZero := false
	for _, o := range c.pickOpts(p, 2, c.pickBase())[1:] {
		if o.n == 0 {
			seenZero = true
		} else if seenZero {
			t.Errorf("a nonzero after a zero: %+v", o)
		}
	}
	// Teams are counted in the asked-of column.
	p.f = dashFilter{}
	if to := counts(1); to["@acme/core"] != 1 {
		t.Errorf("to = %v", to)
	}
	// esc leaves the condition untouched.
	p.f.repos = []string{"web"}
	rpress(c, "esc")
	if c.dash.pick != nil || !c.dash.filters[c.dash.sec].empty() {
		t.Errorf("esc: pick %v filter %+v", c.dash.pick, c.dash.filters[c.dash.sec])
	}
	// x clears the column; / searches inside it.
	rpress(c, "f", "space", "x")
	if len(c.dash.pick.f.repos) != 0 {
		t.Errorf("x left %v", c.dash.pick.f.repos)
	}
	rpress(c, "/")
	typeDash(c, "we")
	rpress(c, "enter")
	if o := c.pickOpts(c.dash.pick, 0, c.pickBase()); len(o) != 1 || o[0].val != "web" {
		t.Errorf("search we = %+v", o)
	}
}

func TestDashFilterPerSectionAndF(t *testing.T) {
	t.Parallel()
	c := filterModel(t, reposOpts())
	slash(c, "repo:web")
	if got := numbers(c); !reflect.DeepEqual(got, []int{70, 80, 318}) {
		t.Fatalf("section 1 = %v", got)
	}
	s := crossScreen(c)
	if !strings.Contains(s, "1 レビュー待ち 3") || !strings.Contains(s, "repo:web") {
		t.Errorf("tab count / top line:\n%s", s)
	}
	rpress(c, "2")
	if !c.dash.filters[readmodel.DashMine].empty() {
		t.Errorf("section 2 got section 1's condition")
	}
	if s := crossScreen(c); !strings.Contains(s, "2 自分の PR 1") || !strings.Contains(s, "1 レビュー待ち 3") {
		t.Errorf("counts:\n%s", s)
	}
	slash(c, "repo:api")
	rpress(c, "1")
	if f := c.dash.filters[readmodel.DashReview]; len(f.repos) != 1 || f.repos[0] != "web" {
		t.Errorf("section 1 changed: %+v", f)
	}
	rpress(c, "F")
	if !c.dash.filters[readmodel.DashReview].empty() || len(numbers(c)) != 5 {
		t.Errorf("F did not clear section 1")
	}
	if f := c.dash.filters[readmodel.DashMine]; len(f.repos) != 1 {
		t.Errorf("F cleared section 2 too: %+v", f)
	}
	if s := crossScreen(c); !strings.Contains(s, "1 レビュー待ち 5") {
		t.Errorf("count after F:\n%s", s)
	}
}

func TestDashFilterIsClosed(t *testing.T) {
	t.Parallel()
	c := filterModel(t, reposOpts())
	titles := func() string {
		var out []string
		for _, r := range c.dashRows() {
			out = append(out, r.Title.String())
		}
		slices.Sort(out)
		return strings.Join(out, "|")
	}
	rpress(c, "2")
	if got := titles(); got != "Mine published" {
		t.Errorf("section 2 without is:closed = %s", got)
	}
	slash(c, "is:closed")
	if got := titles(); got != "Gone with PR|Mine merged" {
		t.Errorf("section 2 with is:closed = %s", got)
	}
	rpress(c, "3")
	if got := titles(); got != "Local work" {
		t.Errorf("section 3 without is:closed = %s", got)
	}
	slash(c, "is:closed")
	if got := titles(); got != "Gone local" {
		t.Errorf("section 3 with is:closed = %s", got)
	}
	// F brings the open ones back.
	rpress(c, "F")
	if got := titles(); got != "Local work" {
		t.Errorf("section 3 after F = %s", got)
	}
}

func TestDashFilterStartInRepo(t *testing.T) {
	t.Parallel()
	opt := reposOpts()
	opt.StartRepo = "api"
	c := startModel(t, opt, 120, 30, regOf("api", "web"), nil)
	for _, s := range readmodel.DashSections {
		if f := c.dash.filters[s]; len(f.repos) != 1 || f.repos[0] != "api" {
			t.Errorf("section %d starts with %+v", s, f)
		}
	}
	if s := crossScreen(c); !strings.Contains(s, "repo:api") {
		t.Errorf("no repo:api on the top line:\n%s", s)
	}
	// It can be taken off in one section only.
	rpress(c, "F")
	if !c.dash.filters[c.dash.sec].empty() || len(c.dash.filters[readmodel.DashMine].repos) != 1 {
		t.Errorf("F is not per section")
	}
	// The registration gone: every repository's, in every section.
	c.Update(regMsg{reg: app.Registration{Repos: regOf("web")}})
	for _, s := range readmodel.DashSections {
		if f := c.dash.filters[s]; len(f.repos) != 0 {
			t.Errorf("section %d kept %+v after the registration went", s, f)
		}
	}
	// The status names the repository even when the section shown had been freed by F.
	if !strings.Contains(c.status, "api") {
		t.Errorf("status %q", c.status)
	}
}

func TestDashFilterTypedInputIsSafe(t *testing.T) {
	t.Parallel()
	c := filterModel(t, reposOpts())
	rpress(c, "/")
	c.dash.input = ""
	for _, s := range []string{"\x1b]0;pwn\x07", "x\x1b[31mred", "\u202etxt", "a\nb\tc"} {
		c.Update(tea.KeyPressMsg{Code: 'x', Text: s})
	}
	if strings.ContainsAny(c.dash.input, "\x1b\x07\n\t\u202e") {
		t.Errorf("input kept control characters: %q", c.dash.input)
	}
	if raw := c.View().Content; strings.Contains(raw, "\x1b]0;") || strings.Contains(raw, "\x1b[31m") {
		t.Errorf("a typed escape reached the screen")
	}
	rpress(c, "esc")
	rpress(c, "/")
	c.dash.input = ""
	for range 30 {
		typeDash(c, strings.Repeat("a", 20))
	}
	c.Update(tea.KeyPressMsg{Code: 'x', Text: strings.Repeat("b", 500)})
	if n := len([]rune(c.dash.input)); n > maxDashInput {
		t.Errorf("input is %d characters, max %d", n, maxDashInput)
	}
	// A long unknown word still renders within the screen width.
	rpress(c, "enter")
	for i, l := range strings.Split(crossScreen(c), "\n") {
		if w := len([]rune(l)); w > 140 {
			t.Errorf("line %d is %d wide", i, w)
		}
	}
	// A typed word is not a regexp or a path: odd words only narrow, they never fail.
	c = filterModel(t, reposOpts())
	slash(c, "(*[ ../../etc")
	if c.dash.typing {
		t.Errorf("words of a title were refused: %q", c.status)
	}
	if got := numbers(c); len(got) != 0 {
		t.Errorf("rows = %v", got)
	}
}

func TestDashPreviewTabs(t *testing.T) {
	t.Parallel()
	c := filterModel(t, reposOpts())
	rpress(c, "2")
	if !c.dashPreviewOn() {
		t.Fatal("preview is off")
	}
	if c.dash.tab != tabOverview {
		t.Fatalf("tab = %v", c.dash.tab)
	}
	var seen []tabKind
	for range tabCount * 2 {
		rpress(c, "g", "t")
		seen = append(seen, c.dash.tab)
	}
	for _, k := range seen {
		if !tabOpen(k) {
			t.Errorf("gt went to tab %v with no content", k)
		}
	}
	// A whole round returns to the start; gT goes back.
	rpress(c, "g", "T")
	if c.dash.tab != tabSpec && !tabOpen(c.dash.tab) {
		t.Errorf("gT = %v", c.dash.tab)
	}
	c.dash.tab = tabOverview
	rpress(c, "g", "T")
	// The agent tab is previewed too (stage 9b).
	if c.dash.tab != tabAgent {
		t.Errorf("gT from overview = %v, want agent", c.dash.tab)
	}
	// Not imported: the other tabs say so, enter opens the overview.
	c.dash.sec, c.dash.tab = readmodel.DashReview, tabComments
	rows := c.dashRows()
	for i, r := range rows {
		if r.Number == 318 {
			c.dash.sel[c.dash.sec] = rows[i].ID()
		}
	}
	if s := crossScreen(c); !strings.Contains(s, "開くと取り込みます") {
		t.Errorf("not-imported tab:\n%s", s)
	}
	c.opt.Enter = nil
	c.dashKey("enter")
	if c.enterTab != tabOverview {
		t.Errorf("enter on a not-imported PR set the tab to %v", c.enterTab)
	}
	// Imported (#52): enter opens on the tab shown.
	for _, r := range c.dashRows() {
		if r.Number == 52 {
			c.dash.sel[c.dash.sec] = r.ID()
		}
	}
	c.dash.tab = tabDiff
	c.dashKey("enter")
	if c.enterTab != tabDiff {
		t.Errorf("enter on an imported PR: enterTab = %v, want diff", c.enterTab)
	}
	// Preview hidden: the review opens on its overview.
	c = filterModel(t, reposOpts())
	for _, r := range c.dashRows() {
		if r.Number == 52 {
			c.dash.sel[c.dash.sec] = r.ID()
		}
	}
	c.dash.tab = tabDiff
	rpress(c, "p")
	c.dashKey("enter")
	if c.dashPreviewOn() || c.enterTab != tabOverview {
		t.Errorf("preview off: enterTab = %v", c.enterTab)
	}
}

// g reads GitHub again as before, and the t or T after it changes the tab.
func TestDashPreviewGStillReads(t *testing.T) {
	t.Parallel()
	c := filterModel(t, reposOpts())
	if cmd := c.dashKey("g"); cmd == nil {
		t.Errorf("g did not read GitHub")
	}
	c.dashKey("t")
	if c.dash.tab == tabOverview {
		t.Errorf("gt did not change the tab")
	}
}
