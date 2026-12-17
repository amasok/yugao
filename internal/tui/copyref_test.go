package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// y and Y copy the pull request (external-tools design-tui.md 3 章, tasks.md 5.4).

// clipOf is what cmd writes to the clipboard (ok false when it writes nothing): it is run
// only when it is tea.SetClipboard's, so that no timer is waited for.
func clipOf(t *testing.T, cmd tea.Cmd) (string, bool) {
	t.Helper()
	if cmd == nil {
		return "", false
	}
	ch := make(chan tea.Msg, 1)
	go func() { ch <- cmd() }()
	select {
	case msg := <-ch:
		if fmt.Sprintf("%T", msg) == "tea.setClipboardMsg" {
			return fmt.Sprint(msg), true
		}
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, x := range b {
				if s, ok := clipOf(t, x); ok {
					return s, true
				}
			}
		}
	case <-time.After(300 * time.Millisecond):
	}
	return "", false
}

func TestPRRefAndURL(t *testing.T) {
	t.Parallel()
	if s, ok := prRef("acme/api", 52); !ok || s != "acme/api#52" {
		t.Errorf("prRef = %q %v", s, ok)
	}
	if s, ok := prURL("acme/api", 52); !ok || s != "https://github.com/acme/api/pull/52" {
		t.Errorf("prURL = %q %v", s, ok)
	}
	for _, tc := range []struct {
		scope string
		n     int
	}{
		{"acme/api", 0}, {"acme/api", -1}, {"", 52}, {"local", 52}, {"acme/..", 52}, {"acme/api.git", 52},
		{"acme/api\x1b]52;c;aGk=\x07", 52}, {"acme/api#1", 52}, {"evil.example/x/y", 52}, {"acme/api ", 52},
	} {
		if s, ok := prRef(tc.scope, tc.n); ok {
			t.Errorf("prRef(%q, %d) = %q", tc.scope, tc.n, s)
		}
		if s, ok := prURL(tc.scope, tc.n); ok {
			t.Errorf("prURL(%q, %d) = %q", tc.scope, tc.n, s)
		}
	}
}

// dashCopyModel is dashModel with section 4 holding a request of #52 and a failed
// approval of #7.
func dashCopyModel(t *testing.T) *CrossModel {
	t.Helper()
	pub := xrow("api", "chg_pub000000000000000000001", "user")
	pub.State, pub.PRNumber, pub.Title = "published", 7, "Mine \x1b]52;c;aGk=\x07published"
	pub.Mark, pub.Approval = readmodel.MarkFailed, "publish_pr"
	open := xrow("api", "chg_open00000000000000000001", "user")
	open.Title = "Local work"
	api := okRepo("api", pub, open)
	api.Requests = []readmodel.CrossRequest{{ID: "req_1", ChangeID: "chg_their0000000000000000001", PR: 52, Title: "Add rate limiter",
		Kind: "reply", State: "queued", CreatedAt: reposNow, UpdatedAt: reposNow}}
	c := reposModel(t, reposOpts(), 120, 30, regOf("api", "web"), map[string]readmodel.CrossRepo{"api": api})
	c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: []readmodel.OtherPR{
		{Key: "web", Repo: "web", Number: 318, Title: "Fix \x1b[2Jheader", Author: "bob", Ask: "direct", UpdatedAt: reposNow.Add(-time.Hour)},
	}}})
	rpress(c, "d")
	return c
}

func dashPressCmd(c *CrossModel, k string) tea.Cmd {
	_, cmd := c.Update(keyMsg(k))
	return cmd
}

func TestDashCopiesTheRowsPR(t *testing.T) {
	t.Parallel()
	c := dashCopyModel(t)
	for _, tc := range []struct {
		sec       string
		kind      readmodel.DashKind
		ref, link string
	}{
		{"1", readmodel.DashOther, "acme/web#318", "https://github.com/acme/web/pull/318"},
		{"2", readmodel.DashChange, "acme/api#7", "https://github.com/acme/api/pull/7"},
		{"4", readmodel.DashRequest, "acme/api#52", "https://github.com/acme/api/pull/52"},
	} {
		rpress(c, tc.sec)
		rows := c.dashRows()
		if len(rows) == 0 || rows[c.dash.cursor(rows)].Kind != tc.kind {
			t.Fatalf("section %s: rows %v", tc.sec, dashOrder(c))
		}
		if got, ok := clipOf(t, dashPressCmd(c, "y")); !ok || got != tc.ref {
			t.Errorf("section %s y: copied %q %v, want %q", tc.sec, got, ok, tc.ref)
		}
		if !strings.Contains(c.status, tc.ref) || !strings.Contains(crossScreen(c), "写しました: "+tc.ref) {
			t.Errorf("section %s y: status %q", tc.sec, c.status)
		}
		if got, ok := clipOf(t, dashPressCmd(c, "Y")); !ok || got != tc.link {
			t.Errorf("section %s Y: copied %q %v, want %q", tc.sec, got, ok, tc.link)
		}
	}
	// Section 4's approval row (#7, failed) below the request.
	rpress(c, "4", "j")
	rows := c.dashRows()
	if r := rows[c.dash.cursor(rows)]; r.Kind != readmodel.DashApproval {
		t.Fatalf("section 4 j: %v", dashOrder(c))
	}
	if got, _ := clipOf(t, dashPressCmd(c, "y")); got != "acme/api#7" {
		t.Errorf("approval row: copied %q", got)
	}
}

func TestDashCopyNoPR(t *testing.T) {
	t.Parallel()
	c := dashCopyModel(t)
	rpress(c, "3")
	rows := c.dashRows()
	if len(rows) == 0 || rows[c.dash.cursor(rows)].Number != 0 {
		t.Fatalf("section 3: %v", dashOrder(c))
	}
	for _, k := range []string{"y", "Y"} {
		if got, ok := clipOf(t, dashPressCmd(c, k)); ok {
			t.Errorf("%s copied %q", k, got)
		}
		if c.status != tCopyNoPR.In(c.lang) {
			t.Errorf("%s: status %q", k, c.status)
		}
	}
}

// A registration without a GitHub owner/name copies nothing, even with a number.
func TestDashCopyNoScope(t *testing.T) {
	t.Parallel()
	c := dashCopyModel(t)
	c.reg.Repos[1].GitHub = ""
	rpress(c, "1")
	if got, ok := clipOf(t, dashPressCmd(c, "y")); ok {
		t.Errorf("copied %q", got)
	}
	if c.status != tCopyNoRef.In(c.lang) {
		t.Errorf("status %q", c.status)
	}
}

// The / input takes y as a letter.
func TestDashCopyNotInInput(t *testing.T) {
	t.Parallel()
	c := dashCopyModel(t)
	rpress(c, "1", "/")
	if got, ok := clipOf(t, dashPressCmd(c, "y")); ok {
		t.Errorf("copied %q while typing", got)
	}
	if !strings.HasSuffix(c.dash.input, "y") {
		t.Errorf("input %q", c.dash.input)
	}
}

// The footer's y/N question takes y and Y as yes.
func TestDashCopyNotOnConfirm(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"y", "Y"} {
		c := dashCopyModel(t)
		rpress(c, "1")
		yes := false
		c.confirm = &confirmState{text: "?", yes: func() tea.Cmd { yes = true; return nil }}
		if got, ok := clipOf(t, dashPressCmd(c, k)); ok {
			t.Errorf("%s copied %q", k, got)
		}
		if !yes || c.confirm != nil {
			t.Errorf("%s: not yes", k)
		}
	}
}

// `yugao tui acme/web#318` on another person's pull request: the question to fetch its head
// comes at once; y there is yes, not a copy.
func TestStartTheirsYIsYes(t *testing.T) {
	t.Parallel()
	for _, k := range []string{"y", "Y"} {
		c, _ := startedModel(t, StartAt{Scope: "acme/web", Number: 318, Typed: "acme/web#318"})
		_, cmd := c.Update(othersMsg{gen: c.gen, others: readmodel.Others{ReadAt: reposNow, Viewer: "me", PRs: []readmodel.OtherPR{
			otherPR("web", 318, "Fix header layout", "direct")}}})
		runAll(c, cmd)
		if !strings.Contains(crossScreen(c), "チェックアウトしません") {
			t.Fatalf("no question:\n%s", crossScreen(c))
		}
		cmd = dashPressCmd(c, k)
		if got, ok := clipOf(t, cmd); ok {
			t.Errorf("%s copied %q", k, got)
		}
		if strings.Contains(c.status, "写しました") || strings.Contains(crossScreen(c), "チェックアウトしません") {
			t.Errorf("%s: the question was not answered: %q", k, c.status)
		}
	}
}

// copyModel is the review screen of the fake change with pull request #12, opened for
// scope.
func copyModel(t *testing.T, scope string) *Model {
	t.Helper()
	m, _ := viewModel(t, func(o *Options) { o.Scope = scope })
	m.ov.PRNumber = 12
	m.stack[len(m.stack)-1] = m.newTabs(tabOverview)
	return m
}

func TestReviewScreenCopiesOnEveryTab(t *testing.T) {
	t.Parallel()
	for _, tab := range []tabKind{tabOverview, tabComments, tabDiff, tabSpec, tabAgent} {
		m := copyModel(t, "acme/api")
		m.ov.Title = termsafe.Text("Evil \x1b]52;c;aGk=\x07title")
		m.ov.Head = termsafe.Text("feat/\x1b[2J")
		m.stack[len(m.stack)-1] = m.newTabs(tab)
		if got, ok := clipOf(t, keyCmd(m, "y")); !ok || got != "acme/api#12" {
			t.Errorf("tab %d y: %q %v", tab, got, ok)
		}
		if !strings.Contains(m.status, "acme/api#12") {
			t.Errorf("tab %d: status %q", tab, m.status)
		}
		if got, ok := clipOf(t, keyCmd(m, "Y")); !ok || got != "https://github.com/acme/api/pull/12" {
			t.Errorf("tab %d Y: %q %v", tab, got, ok)
		}
	}
}

func TestReviewScreenCopyNoPRAndNoScope(t *testing.T) {
	t.Parallel()
	m := copyModel(t, "acme/api")
	m.ov.PRNumber = 0
	if got, ok := clipOf(t, keyCmd(m, "y")); ok || m.status != tCopyNoPR.In(m.lang) {
		t.Errorf("no PR: copied %q, status %q", got, m.status)
	}
	// No registration's owner/name: the store's is used, "local" here, not one.
	m = copyModel(t, "")
	if got, ok := clipOf(t, keyCmd(m, "Y")); ok || m.status != tCopyNoRef.In(m.lang) {
		t.Errorf("no scope: copied %q, status %q", got, m.status)
	}
	m = copyModel(t, "")
	m.ov.Repo = "octo/hello"
	if got, _ := clipOf(t, keyCmd(m, "y")); got != "octo/hello#12" {
		t.Errorf("the store's: copied %q", got)
	}
}

func TestReviewScreenCopyNotInInputNorConfirm(t *testing.T) {
	t.Parallel()
	m := copyModel(t, "acme/api")
	keyCmd(m, "C")
	if m.input == nil {
		t.Fatal("C opened no input")
	}
	if got, ok := clipOf(t, keyCmd(m, "y")); ok {
		t.Errorf("input: copied %q", got)
	}
	if !strings.Contains(m.input.body(), "y") {
		t.Errorf("input %q", m.input.body())
	}
	for _, k := range []string{"y", "Y"} {
		m = copyModel(t, "acme/api")
		yes := false
		m.ask("?", func() tea.Cmd { yes = true; return nil })
		if got, ok := clipOf(t, keyCmd(m, k)); ok {
			t.Errorf("confirm %s: copied %q", k, got)
		}
		if !yes {
			t.Errorf("confirm %s: not yes", k)
		}
	}
}
