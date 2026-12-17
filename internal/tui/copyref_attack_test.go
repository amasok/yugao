package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on y and Y (external-tools design-tui.md 3 章, tasks.md 5.4): the places that
// take y as yes or as a letter, the strings that are never copied, and Options.Scope.

// The screen to send (respond and review), on top of the review screen: y approves, it
// does not copy, and Y never copies either.
func TestCopyAttackSendAllViewYApproves(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"resp", "rev"} {
		for _, k := range []string{"y", "Y"} {
			p := &fakeSender{}
			m, c := viewModel(t, func(o *Options) { o.Publish, o.Scope = p, "acme/api" })
			m.ov.PRNumber = 12
			if name == "resp" {
				m.update(respPrepMsg{id: c.ov.ID, pv: respPV(c.ov.ID)})
			} else {
				m.update(reviewPrepMsg{id: c.ov.ID, pv: reviewPV()})
			}
			if !onTop[*sendAllView](m) {
				t.Fatalf("%s: no screen to send", name)
			}
			cmd := keyCmd(m, k)
			if got, ok := clipOf(t, cmd); ok {
				t.Errorf("%s %s: copied %q", name, k, got)
			}
			if strings.Contains(m.status, "写しました") || strings.Contains(m.status, "acme/api#12") {
				t.Errorf("%s %s: status %q", name, k, m.status)
			}
			if k == "y" && cmd == nil {
				t.Errorf("%s y: did not approve", name)
			}
		}
	}
}

// The dashboard's f (the filter's picker) and its search take y as a letter.
func TestCopyAttackDashFilterPick(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"y", "Y"} {
		c := dashCopyModel(t)
		rpress(c, "1", "f")
		if c.dash.pick == nil {
			t.Fatal("f opened no picker")
		}
		if got, ok := clipOf(t, dashPressCmd(c, k)); ok {
			t.Errorf("picker %s: copied %q", k, got)
		}
		if strings.Contains(c.status, "写しました") {
			t.Errorf("picker %s: status %q", k, c.status)
		}
		// Its search box too ("/" in the picker).
		rpress(c, "/")
		if got, ok := clipOf(t, dashPressCmd(c, k)); ok {
			t.Errorf("picker search %s: copied %q", k, got)
		}
		if strings.Contains(c.status, "写しました") {
			t.Errorf("picker search %s: status %q", k, c.status)
		}
	}
}

// The input of e on the preview's agent tab takes y and Y as letters.
func TestCopyAttackPeekTyping(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"y", "Y"} {
		c, _, _ := peekDash(t, 120, 40)
		c.dash.tab = tabAgent
		peekPress(c, "k", "j", "e")
		if !c.peekTyping() {
			t.Fatal("e opened no input")
		}
		_, cmd := c.Update(keyMsg(k))
		if got, ok := clipOf(t, cmd); ok {
			t.Errorf("%s copied %q while typing", k, got)
		}
		if strings.Contains(c.status, "写しました") || !strings.Contains(c.peek.m.input.body(), k) {
			t.Errorf("%s: status %q input %q", k, c.status, c.peek.m.input.body())
		}
	}
}

// The footer's y/N questions of the mine and the planned pull requests take y as yes and
// any other key as no, and copy in neither case.
func TestCopyAttackAsksTakeY(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"y", "Y", "n"} {
		c := dashCopyModel(t)
		rpress(c, "1")
		c.mineAsk = &mineAsk{repo: "web", pr: readmodel.MinePR{Repo: "web", Number: 41}, expect: "acme/web"}
		if got, ok := clipOf(t, dashPressCmd(c, k)); ok {
			t.Errorf("mineAsk %s: copied %q", k, got)
		}
		if c.mineAsk != nil || strings.Contains(c.status, "写しました") {
			t.Errorf("mineAsk %s: left %v status %q", k, c.mineAsk, c.status)
		}
		c = dashCopyModel(t)
		rpress(c, "1")
		c.planAsk = &planAsk{repo: "web", row: readmodel.PlannedRow{}}
		if got, ok := clipOf(t, dashPressCmd(c, k)); ok {
			t.Errorf("planAsk %s: copied %q", k, got)
		}
		if c.planAsk != nil || strings.Contains(c.status, "写しました") {
			t.Errorf("planAsk %s: left %v status %q", k, c.planAsk, c.status)
		}
	}
}

// A registration whose GitHub is not an owner/name copies nothing and puts none of it in
// the footer; one that only looks like one (control codes, a second slash, a query) too.
func TestCopyAttackBadRegistration(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{
		"acme/web\x1b]52;c;aGk=\x07", "acme/web\n", "acme/web/extra", "acme/web?x=1", "acme/web#9",
		"a b/web", "https://evil.example/acme/web", "acme/web.git", "acme/..", "/web", "acme/", "－/web",
	} {
		c := dashCopyModel(t)
		c.reg.Repos[1].GitHub = bad
		rpress(c, "1")
		for _, k := range []string{"y", "Y"} {
			if got, ok := clipOf(t, dashPressCmd(c, k)); ok {
				t.Errorf("%q %s: copied %q", bad, k, got)
			}
			if c.status != tCopyNoRef.In(c.lang) {
				t.Errorf("%q %s: status %q", bad, k, c.status)
			}
			if s := c.View().Content; strings.Contains(s, "\x1b]52") || strings.Contains(s, "evil.example") {
				t.Errorf("%q %s: the screen shows it", bad, k)
			}
		}
	}
}

// What GitHub gave (the title, the branch, a author) is in neither the string copied nor
// the footer, on every section with a pull request.
func TestCopyAttackGitHubTextNeverCopied(t *testing.T) {
	t.Parallel()
	evil := "evil/repo#999 \x1b]52;c;aGk=\x07"
	c := dashCopyModel(t)
	c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: "me",
		PRs:  []readmodel.OtherPR{{Key: "web", Repo: "web", Number: 318, Title: termsafe.TextOf(evil), Author: termsafe.TextOf(evil), Ask: "direct", UpdatedAt: reposNow.Add(-time.Hour)}},
		Mine: []readmodel.MinePR{{Key: "web", Repo: "evil/repo", Number: 41, Title: termsafe.TextOf(evil), Head: termsafe.TextOf(evil), Base: termsafe.TextOf(evil), UpdatedAt: reposNow}},
	}})
	for _, sec := range []string{"1", "2", "4"} {
		rpress(c, sec)
		for _, k := range []string{"y", "Y"} {
			got, _ := clipOf(t, dashPressCmd(c, k))
			if got != "" && !strings.HasPrefix(got, "acme/") && !strings.HasPrefix(got, "https://github.com/acme/") {
				t.Errorf("section %s %s: copied %q", sec, k, got)
			}
			if strings.ContainsAny(got, "\x1b\x07\n ") || strings.Contains(got, "evil") {
				t.Errorf("section %s %s: copied %q", sec, k, got)
			}
			if strings.ContainsAny(c.status, "\x1b\x07") || strings.Contains(c.status, "evil") {
				t.Errorf("section %s %s: status %q", sec, k, c.status)
			}
		}
	}
}

// The section 3 row of one of your own pull requests (DashMinePR) copies its repository's
// registered owner/name, not the "Repo" GitHub's reading says.
func TestCopyAttackMinePR(t *testing.T) {
	t.Parallel()
	c := dashCopyModel(t)
	c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: "me",
		Mine: []readmodel.MinePR{{Key: "web", Repo: "evil/repo", Number: 41, Title: termsafe.TextOf("t"), Head: termsafe.TextOf("h"), Base: termsafe.TextOf("main"), UpdatedAt: reposNow}}}})
	var found bool
	for _, sec := range []string{"1", "2", "3", "4"} {
		rpress(c, sec)
		for _, r := range c.dashRows() {
			if r.Kind == readmodel.DashMinePR {
				c.dash.sel[c.dash.sec] = r.ID()
			}
		}
		rows := c.dashRows()
		if len(rows) == 0 || rows[c.dash.cursor(rows)].Kind != readmodel.DashMinePR {
			continue
		}
		found = true
		if got, ok := clipOf(t, dashPressCmd(c, "y")); !ok || got != "acme/web#41" {
			t.Errorf("mine y: %q %v", got, ok)
		}
		if got, ok := clipOf(t, dashPressCmd(c, "Y")); !ok || got != "https://github.com/acme/web/pull/41" {
			t.Errorf("mine Y: %q %v", got, ok)
		}
	}
	if !found {
		t.Fatal("no DashMinePR row in the fixture")
	}
}

// Options.Scope of the screen the dashboard goes into is the registration's owner/name,
// for each row's way in; a registration with no GitHub gives "".
func TestCopyAttackEntryScope(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, github, want string
	}{
		{"api", "acme/api", "acme/api"},
		{"web", "acme/web", "acme/web"},
		{"web", "", ""},
	} {
		q, _ := fakeFixture()
		opt := q.options()
		opt.Poll, opt.SyncPoll = -1, -1
		c := dashModel(t, 120, 30)
		for i := range c.reg.Repos {
			if c.reg.Repos[i].Name == tc.name {
				c.reg.Repos[i].GitHub = tc.github
			}
		}
		c.Update(enteredMsg{gen: c.gen, req: enterReq{name: tc.name}, opt: opt, close: func() error { return nil }})
		if c.inner == nil {
			t.Fatalf("%s: not gone into", tc.name)
		}
		if got := c.inner.opt.Scope; got != tc.want {
			t.Errorf("%s (%q): Scope %q, want %q", tc.name, tc.github, got, tc.want)
		}
	}
}

// The scopeOf of an unknown key (a repository gone from the registration) is "".
func TestCopyAttackScopeOfUnknown(t *testing.T) {
	t.Parallel()
	c := dashCopyModel(t)
	for _, k := range []string{"", "nope", "acme/api", "API"} {
		if got := c.scopeOf(k); got != "" {
			t.Errorf("scopeOf(%q) = %q", k, got)
		}
	}
}

// The repository started in, registered or not, gives its own screen its owner/name.
func TestCopyAttackHereScope(t *testing.T) {
	t.Parallel()
	for _, registered := range []bool{true, false} {
		h := newHere(t, registered)
		c := h.c
		h.q.changes = append(h.q.changes, &fakeChange{ov: readmodel.Overview{ID: "c1", Title: "t"}})
		c.Update(peekMsg{gen: c.gen, name: hereKeyAPI, repo: readmodel.CrossRepo{Key: hereKeyAPI, Name: "api", GitHub: "acme/api", Status: readmodel.CrossOK, ReadAt: reposNow,
			Rows: []readmodel.CrossRow{{Key: hereKeyAPI, Repo: "api", ChangeID: "c1", Title: "t", State: "draft", Updated: reposNow}}}})
		press2(c, "3", "enter")
		if c.inner != c.here {
			t.Fatalf("registered %v: not gone into its screen", registered)
		}
		if got := c.here.opt.Scope; got != "acme/api" {
			t.Errorf("registered %v: Scope %q", registered, got)
		}
	}
}
