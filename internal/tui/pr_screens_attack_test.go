package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The state stays in the response screen's heading also after a long folder's crumb, as the
// cross view names it (#362: the state is what is left at last).
func TestResponseHeadingLongCrumbAttack(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		m, _, rv := respPropModel(t, 80, nil, nil, func(_ *fakeQuery, c *fakeChange) {
			c.ov.Threads[0].AskedAt = respPropNow.Add(-20 * time.Second)
		})
		m.lang, m.opt.Crumb = l, strings.Repeat("n", 32)+" ›"
		got := ansi.Strip(rv.title(m))
		want := map[i18n.Lang]string{i18n.Ja: "未対応 ・ … agent の返事待ち 20 秒", i18n.En: "open · … awaiting the agent 20 s"}[l]
		if n := cellWidth(got) + cellWidth(m.opt.Crumb) + 1; n >= 80 {
			t.Errorf("%v: %d cells: %q", l, n, got)
		}
		if !strings.HasSuffix(got, want) {
			t.Errorf("%v: the state is cut: %q", l, got)
		}
	}
}

// Full width places and every state of a thread keep the heading within the screen.
func TestResponseHeadingWidthsAttack(t *testing.T) {
	t.Parallel()
	states := map[string]func(th *readmodel.Thread){
		"open":     func(*readmodel.Thread) {},
		"resolved": func(th *readmodel.Thread) { th.State = "resolved" },
		"gone":     func(th *readmodel.Thread) { th.GitHub.Gone = true },
		"held":     func(th *readmodel.Thread) { th.GitHub.Held = true },
		"resolve on send": func(th *readmodel.Thread) {
			th.GitHub.ResolveOnSend = true
		},
	}
	for name, edit := range states {
		for _, w := range []int{20, 40, 80, 120, 170} {
			for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
				m, _, rv := respPropModel(t, w, nil, nil, func(_ *fakeQuery, c *fakeChange) {
					th := &c.ov.Threads[0]
					th.Anchor.Current = &readmodel.Position{Path: termsafe.PathText(strings.Repeat("設定/", 30) + "読み込み.go"), StartLine: 3, Line: 9}
					th.Comments[0].Author = termsafe.Text("github:" + strings.Repeat("a", 39))
					edit(th)
				})
				m.lang = l
				if got := ansi.Strip(rv.title(m)); cellWidth(got) >= w || strings.Contains(got, "\n") {
					t.Errorf("%s width %d %v: %d cells: %q", name, w, l, cellWidth(got), got)
				}
			}
		}
	}
}

// The preview's lines of GitHub stay within the pane whatever their values, and say nothing
// of GitHub for a pull request that is not open.
func TestDashPreviewGitHubAttack(t *testing.T) {
	t.Parallel()
	on := true
	c := autoModel(t, 120, 40, &on)
	r := c.dashRows()[0]
	row := *r.Change
	r.Change = &row
	row.ReviewDecision, row.Checks, row.Heads = "CHANGES_REQUESTED", "FAILURE", readmodel.HeadsDiffer
	long := termsafe.Text(strings.Repeat("a", 39))
	row.ChangesBy = []termsafe.Text{long, long, long}
	row.NewBy, row.NewAt = long, reposNow.Add(time.Hour) // (GitHub's clock ahead of this one)
	r.States.New = 100000
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		c.lang = l
		for w := 10; w <= 170; w++ {
			for _, line := range c.mineGitHubLines(r, w, reposNow) {
				if line = ansi.Strip(line); cellWidth(line) > w || strings.Contains(line, "\n") {
					t.Fatalf("%v width %d: %d cells: %q", l, w, cellWidth(line), line)
				}
			}
		}
	}
	c.lang = i18n.Ja
	for _, state := range []string{"", "MERGED", "CLOSED"} {
		row.PRState = state
		if got := ansi.Strip(strings.Join(c.mineGitHubLines(r, 80, reposNow), "\n")); strings.Contains(got, "GitHub ") {
			t.Errorf("%q: %q", state, got)
		}
	}
	// A required review not given is not told as asked for, and the counts not made (多数)
	// name nobody.
	row.PRState, row.ReviewDecision = review.PROpen, "REVIEW_REQUIRED"
	r.Many = true
	got := ansi.Strip(strings.Join(c.mineGitHubLines(r, 80, reposNow), "\n"))
	if strings.Contains(got, "変更の依頼") || strings.Contains(got, "新しい") {
		t.Errorf("review required, many: %q", got)
	}
}

// An approved pull request offers M only when nothing else is to be done first (#362).
func TestOverviewMergeHintAttack(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		edit func(m *Model)
		want bool
	}{
		{"approved and ready", func(*Model) {}, true},
		{"a draft (not ready)", func(m *Model) { m.ov.Merge = &readmodel.MergeState{State: "DRAFT", Why: []termsafe.Text{"x"}} }, false},
		{"nothing to merge", func(m *Model) { m.ov.Merge = nil }, false},
		{"closed on GitHub", func(m *Model) { m.ov.GH.State = "CLOSED" }, false},
		{"merged on GitHub", func(m *Model) { m.ov.GH.State = "MERGED" }, false},
		{"the link not checked", func(m *Model) { m.ov.GH.LinkUnverified = true }, false},
		{"the agent's turn", func(m *Model) { m.ov.Turn = "agent" }, false},
		{"a sending failed", func(m *Model) {
			m.ov.Outbox = []readmodel.PublishOp{{ID: "op1", Approval: "respond_pr", Kind: "k", State: "failed"}}
		}, false},
		{"a merge held", func(m *Model) {
			m.ov.Outbox = []readmodel.PublishOp{{ID: "op1", Approval: "merge_pr", Kind: "k", State: "held"}}
		}, false},
		{"another's approval only", func(m *Model) { m.ov.PR.Reviewers[0].Insider = false }, false},
		{"changes asked, no review required", func(m *Model) {
			m.ov.PR.ReviewDecision = ""
			m.ov.PR.Reviewers = append(m.ov.PR.Reviewers, readmodel.PRReviewer{Login: "b", State: "CHANGES_REQUESTED"})
		}, false},
		{"theirs", func(m *Model) { m.ov.Role, m.ov.State = "theirs", "open" }, false},
	} {
		m := approvedPR(t, 120, 40)
		m.opt.Publish = &app.Publish{}
		tc.edit(m)
		if got := strings.Contains(m.overviewKeys(), "M merge の確認"); got != tc.want {
			t.Errorf("%s: M offered %v: %q", tc.name, got, m.overviewKeys())
		}
	}
}

// Everyone's part stands in one column, long and full width names too (#362).
func TestCommentsPeopleColumnAttack(t *testing.T) {
	t.Parallel()
	at := time.Now().Add(-time.Hour)
	th := ghThread("th_people00002", 3, "x")
	long := strings.Repeat("a", 39)
	th.Comments = []readmodel.Comment{
		ghComment("c1", long, "x", at, readmodel.CommentGitHub{AuthorType: "User"}),
		ghComment("c2", "hubot", "x", at, readmodel.CommentGitHub{AuthorType: "Bot"}),
		{ID: "c3", Author: termsafe.Text("agent:mcp:" + strings.Repeat("道", 20)), AuthorKind: "agent", Body: "x", CreatedAt: at.UTC().Format(time.RFC3339)},
		ghComment("c4", "octocat", "x", at, readmodel.CommentGitHub{AuthorType: "User"}),
	}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		m, _, _ := comModel(t, 120, 40, th)
		m.lang = l
		m.ov.Role = "theirs"
		m.ov.PR = &readmodel.PRState{Number: 42, State: "OPEN", ViewerLogin: "you", Author: &readmodel.PRAuthor{Login: "octocat"}}
		side := (&commentsTab{}).sideLines(m, nil, comSide+1)
		cols := map[int][]string{}
		for i, p := range m.people() {
			line := ansi.Strip(side[1+i])
			role := roleWord(l, string(p.role))
			if cellWidth(line) > comSide || !strings.HasSuffix(line, "  "+role) {
				t.Errorf("%v: %d cells, part %q: %q", l, cellWidth(line), role, line)
				continue
			}
			col := cellWidth(line) - cellWidth(role)
			cols[col] = append(cols[col], line)
		}
		if len(cols) != 1 {
			t.Errorf("%v: the parts start in %d columns: %v", l, len(cols), cols)
		}
	}
}

// The same with an everyday writer of the agent's beside a reviewer.
func TestCommentsPeopleColumnAgentNameAttack(t *testing.T) {
	t.Parallel()
	at := time.Now().Add(-time.Hour)
	th := ghThread("th_people00004", 3, "x")
	th.Comments = []readmodel.Comment{
		ghComment("c1", "octocat", "x", at, readmodel.CommentGitHub{AuthorType: "User"}),
		{ID: "c2", Author: "agent:mcp:claude-code", AuthorKind: "agent", Body: "x", CreatedAt: at.UTC().Format(time.RFC3339)},
	}
	m, _, _ := comModel(t, 120, 40, th)
	m.ov.Role, m.ov.PR = "mine", nil
	side := (&commentsTab{}).sideLines(m, nil, comSide+1)
	reviewer, agent := ansi.Strip(side[1]), ansi.Strip(side[2])
	a, b := cellWidth(strings.TrimSuffix(reviewer, "レビュアー")), cellWidth(strings.TrimSuffix(agent, "agent"))
	if a != b {
		t.Errorf("the parts start in columns %d and %d:\n%s\n%s", a, b, reviewer, agent)
	}
}

// The user is one person on one's own pull request though the login is not known, and no
// more than maxPeople are named.
func TestCommentsPeopleManyAttack(t *testing.T) {
	t.Parallel()
	at := time.Now().Add(-time.Hour)
	th := ghThread("th_people00003", 3, "x")
	th.Comments = []readmodel.Comment{
		ghComment("c1", "me", "x", at, readmodel.CommentGitHub{AuthorType: "User", Mine: true}),
		{ID: "c2", Author: "user:tui", AuthorKind: "user", Body: "x", CreatedAt: at.UTC().Format(time.RFC3339)},
		{ID: "c3", Author: "user:web", AuthorKind: "user", Body: "x", CreatedAt: at.UTC().Format(time.RFC3339)},
	}
	m, _, _ := comModel(t, 120, 40, th)
	m.ov.Role, m.ov.PR = "mine", nil
	if got := m.people(); len(got) != 1 || got[0].role != review.RoleYou {
		t.Errorf("the user: %+v", got)
	}
	for _, s := range []string{"a", "b", "c", "d", "e", "f", "g", "A"} {
		th.Comments = append(th.Comments, ghComment("c_"+s, s, "x", at, readmodel.CommentGitHub{AuthorType: "User"}))
	}
	m.ov.Threads = []readmodel.Thread{th}
	if got := m.people(); len(got) != maxPeople {
		t.Errorf("%d people: %+v", len(got), got)
	}
}
