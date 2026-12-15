package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Normal tests for team subheadings in the cross-repo view (openspec/changes/archive/2026-12-10-cross-organize/design.md 5 章).

func teamModel(opt CrossOptions) *CrossModel {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	opt.Now = func() time.Time { return now }
	c := newCrossAll(context.Background(), opt)
	c.width, c.height = 120, 30
	c.regOK = true
	c.reg.Repos = []app.RegisteredRepo{
		{Name: "api", GitHub: "acme/api"},
		{Name: "web", GitHub: "acme/web"},
		{Name: "infra", GitHub: "acme/infra"},
	}
	c.repos["api"] = readmodel.CrossRepo{Name: "api", Status: readmodel.CrossOK, ReadAt: now}
	c.repos["web"] = readmodel.CrossRepo{Name: "web", Status: readmodel.CrossOK, ReadAt: now}
	c.repos["infra"] = readmodel.CrossRepo{Name: "infra", Status: readmodel.CrossOK, ReadAt: now}
	c.others = &readmodel.Others{
		ReadAt:     now,
		TeamsKnown: true,
		PRs: []readmodel.OtherPR{
			{
				Repo:        "api",
				Number:      77,
				Title:       "Tune pool size",
				Author:      "bob",
				Ask:         "team",
				Teams:       []termsafe.Text{"acme/backend"},
				ViewerTeams: []termsafe.Text{"acme/backend"},
				TeamsKnown:  true,
				UpdatedAt:   now,
			},
			{
				Repo:        "web",
				Number:      12,
				Title:       "Add dark mode",
				Author:      "carol",
				Ask:         "team",
				Teams:       []termsafe.Text{"acme/frontend", "acme/backend", "acme/ops"},
				ViewerTeams: []termsafe.Text{"acme/frontend", "acme/backend"},
				TeamsKnown:  true,
				UpdatedAt:   now.Add(-time.Hour),
			},
			{
				Repo:        "infra",
				Number:      5,
				Title:       "Bump terraform",
				Author:      "dave",
				Ask:         "team",
				Teams:       []termsafe.Text{"acme/other"},
				ViewerTeams: nil,
				TeamsKnown:  true,
				UpdatedAt:   now.Add(-2 * time.Hour),
			},
		},
	}
	c.clamp()
	return c
}

func TestCrossTeamSubheadingsMultipleAndCountOnce(t *testing.T) {
	t.Parallel()
	c := teamModel(CrossOptions{})
	s := crossScreen(c)

	// Parent counts distinct PRs (3), not rows (4).
	if !strings.Contains(s, "▾ チームに依頼 3\n") {
		t.Fatalf("parent count wrong:\n%s", s)
	}
	// Subheadings appear in owner/slug order, with unknown at the end.
	idxBackend := strings.Index(s, "▾ acme/backend 2")
	idxFrontend := strings.Index(s, "▾ acme/frontend 1")
	idxUnknown := strings.Index(s, "▾ どのチームか分かりません 1")
	if idxBackend < 0 || idxFrontend < 0 || idxUnknown < 0 {
		t.Fatalf("missing subheadings:\n%s", s)
	}
	if !(idxBackend < idxFrontend && idxFrontend < idxUnknown) {
		t.Fatalf("unexpected subheading order:\n%s", s)
	}
	// Outsider team acme/ops must not appear as a subheading or +slug.
	if strings.Contains(s, "acme/ops") || strings.Contains(s, "+ops") {
		t.Fatalf("non-viewer team leaked:\n%s", s)
	}

	// PR #12 appears in both acme/backend (+frontend) and acme/frontend (+backend),
	// with distinct cursor keys per subheading.
	lines := strings.Split(s, "\n")
	foundBackend12, foundFrontend12 := false, false
	for _, l := range lines {
		if strings.Contains(l, "#12") && strings.Contains(l, "+frontend") {
			foundBackend12 = true
		}
		if strings.Contains(l, "#12") && strings.Contains(l, "+backend") {
			foundFrontend12 = true
		}
	}
	if !foundBackend12 || !foundFrontend12 {
		t.Fatalf("missing +slug on duplicated PR #12:\n%s", s)
	}

	// Cursor on #12 under acme/frontend stays on acme/frontend across clamp().
	moveTo(t, c, "o\x00web\x0012\x00acme/frontend")
	c.clamp()
	if k := cursorKey(t, c); k != "o\x00web\x0012\x00acme/frontend" {
		t.Fatalf("cursor moved to %q", k)
	}
}

func TestCrossTeamSubheadingsFoldAndFilter(t *testing.T) {
	t.Parallel()
	c := teamModel(CrossOptions{})

	// z on a row inside acme/backend folds only acme/backend and moves cursor to its heading.
	moveTo(t, c, "o\x00api\x0077\x00acme/backend")
	crossPress(c, "z")
	if !c.folded["others/team/acme/backend"] || c.folded["others/team/acme/frontend"] || c.folded[secTeam] {
		t.Fatalf("z folded wrong sections: %v", c.folded)
	}
	if k := cursorKey(t, c); k != sectionKey("others/team/acme/backend") {
		t.Fatalf("cursor on %q", k)
	}
	// r, u, x on the team subheading are refused as heading actions.
	for _, tc := range []struct {
		key  string
		want string
	}{
		{"r", "行の上で押してください"},
		{"u", "行の上で押してください"},
		{"x", "リポジトリの行で押してください"},
	} {
		crossPress(c, tc.key)
		if !strings.Contains(c.status, tc.want) {
			t.Errorf("%s on team subheading: status %q, want %q", tc.key, c.status, tc.want)
		}
	}
	// enter opens the team subheading again.
	crossPress(c, "enter")
	if c.folded["others/team/acme/backend"] {
		t.Fatal("enter did not open team subheading")
	}

	// u on PR #12 (carol) under acme/frontend: team heading counts 1 / 3, subheadings 1 / 2 and 1 / 1.
	moveTo(t, c, "o\x00web\x0012\x00acme/frontend")
	crossPress(c, "u")
	s := crossScreen(c)
	for _, want := range []string{"▾ チームに依頼 1 / 3", "▾ acme/backend 1 / 2", "▾ acme/frontend 1 / 1"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q after u:\n%s", want, s)
		}
	}
	if strings.Contains(s, "どのチームか分かりません") || strings.Contains(s, "#77") {
		t.Errorf("unmatched subheading/PR shown under u:\n%s", s)
	}

	// r on a row inside a team subheading filters by that repository.
	crossPress(c, "esc")
	moveTo(t, c, "o\x00api\x0077\x00acme/backend")
	crossPress(c, "r")
	s = crossScreen(c)
	if !strings.Contains(s, "▾ チームに依頼 1 / 3") || !strings.Contains(s, "▾ acme/backend 1 / 2") {
		t.Errorf("r inside team subheading:\n%s", s)
	}
	if strings.Contains(s, "acme/frontend") {
		t.Errorf("acme/frontend shown under api filter:\n%s", s)
	}

	// Z folds all including team subheadings; Z again opens all.
	crossPress(c, "esc", "Z")
	for _, id := range []string{secTeam, "others/team/acme/backend", "others/team/acme/frontend", secTeamUnknown} {
		if !c.folded[id] {
			t.Errorf("Z did not fold %s", id)
		}
	}
	crossPress(c, "Z")
	for _, id := range []string{secTeam, "others/team/acme/backend", "others/team/acme/frontend", secTeamUnknown} {
		if c.folded[id] {
			t.Errorf("Z did not open %s", id)
		}
	}
}

func TestCrossTeamSubheadingsUnknownOwnerAndTeamUnsure(t *testing.T) {
	t.Parallel()
	c := teamModel(CrossOptions{})
	c.reg.Repos = append(c.reg.Repos, app.RegisteredRepo{Name: "sec", GitHub: "beta/sec"})
	c.repos["sec"] = readmodel.CrossRepo{Name: "sec", Status: readmodel.CrossOK, ReadAt: c.opt.Now()}
	// Mixed: acme has known viewer teams (only ViewerTeams shown), beta has unknown owner
	// (all requested Teams shown + owner note on "チームに依頼"), and a TeamUnsure PR in none.
	c.others.TeamsKnown = false
	c.others.TeamNote = "チームへの依頼を読み切れませんでした"
	c.others.PRs = append(c.others.PRs,
		readmodel.OtherPR{
			Repo:       "sec",
			Number:     9,
			Title:      "SSO fix",
			Author:     "eve",
			Ask:        "team",
			Teams:      []termsafe.Text{"beta/core", "beta/sec"},
			TeamsKnown: false,
			UpdatedAt:  c.opt.Now(),
		},
		readmodel.OtherPR{
			Repo:       "api",
			Number:     40,
			Title:      "Maybe team",
			Author:     "frank",
			Ask:        "none",
			TeamUnsure: true,
			UpdatedAt:  c.opt.Now(),
		},
	)
	// When TeamNote is empty (search succeeded, only org teams unknown for beta):
	c.others.TeamNote = ""
	c.folded[secNone] = false
	s := crossScreen(c)
	if !strings.Contains(s, "入っているチームを確かめられないので、依頼されたチームをすべて出しています (owner: beta)") {
		t.Errorf("missing unknown owner note:\n%s", s)
	}
	if !strings.Contains(s, "▾ beta/core 1") || !strings.Contains(s, "▾ beta/sec 1") {
		t.Errorf("missing unknown owner subheadings:\n%s", s)
	}
	if strings.Contains(s, "acme/ops") {
		t.Errorf("known owner's non-viewer team shown:\n%s", s)
	}
	// TeamUnsure PR stays in "指定なし・見るだけ" with チーム?.
	if !strings.Contains(s, "Maybe team") || !strings.Contains(s, "チーム?") {
		t.Errorf("TeamUnsure row missing in none:\n%s", s)
	}

	// TeamNote set with no team PRs keeps "確かめられません" and makes no team subheadings.
	c.others.PRs = []readmodel.OtherPR{{Repo: "api", Number: 40, Title: "Maybe team", Author: "frank", Ask: "none", TeamUnsure: true, UpdatedAt: c.opt.Now()}}
	c.others.TeamNote = "チームを確かめられません"
	s = crossScreen(c)
	if !strings.Contains(s, "▾ チームに依頼  確かめられません") {
		t.Errorf("missing cannot confirm note:\n%s", s)
	}
	if strings.Contains(s, "どのチームか分かりません") {
		t.Errorf("unexpected unknown team subheading:\n%s", s)
	}
}

func TestCrossTeamSubheadingsRereadPrunesFoldedState(t *testing.T) {
	t.Parallel()
	c := teamModel(CrossOptions{})
	// Fold acme/backend and acme/frontend.
	moveTo(t, c, "o\x00api\x0077\x00acme/backend")
	crossPress(c, "z")
	moveTo(t, c, "o\x00web\x0012\x00acme/frontend")
	crossPress(c, "z")

	// Filtering does NOT discard folded state of temporarily hidden acme/frontend.
	moveTo(t, c, "s\x00api") // no status rows; filter directly by text
	typeFilter(c, "pool")
	if !c.folded["others/team/acme/frontend"] {
		t.Fatal("filtering discarded folded state")
	}
	crossPress(c, "esc")
	if !c.folded["others/team/acme/frontend"] {
		t.Fatal("esc lost folded state")
	}

	// Re-read others without acme/frontend, plus a new team acme/new.
	next := *c.others
	next.PRs = []readmodel.OtherPR{
		c.others.PRs[0], // acme/backend remains
		{
			Repo:        "web",
			Number:      88,
			Title:       "New team PR",
			Author:      "grace",
			Ask:         "team",
			Teams:       []termsafe.Text{"acme/new"},
			ViewerTeams: []termsafe.Text{"acme/new"},
			TeamsKnown:  true,
			UpdatedAt:   c.opt.Now(),
		},
	}
	_, _ = c.Update(othersMsg{gen: c.gen, others: next})
	if !c.folded["others/team/acme/backend"] {
		t.Error("kept team lost folded state")
	}
	if _, ok := c.folded["others/team/acme/frontend"]; ok {
		t.Error("disappeared team kept folded state")
	}
	if c.folded["others/team/acme/new"] {
		t.Error("new team started folded")
	}
	s := crossScreen(c)
	if !strings.Contains(s, "▾ acme/new 1") || !strings.Contains(s, "▸ acme/backend 1") {
		t.Errorf("unexpected screen after reread:\n%s", s)
	}

	// If acme/frontend reappears in a later read, it opens again.
	again := *c.others
	again.PRs = append(again.PRs, readmodel.OtherPR{
		Repo:        "web",
		Number:      12,
		Title:       "Add dark mode",
		Author:      "carol",
		Ask:         "team",
		Teams:       []termsafe.Text{"acme/frontend"},
		ViewerTeams: []termsafe.Text{"acme/frontend"},
		TeamsKnown:  true,
		UpdatedAt:   c.opt.Now(),
	})
	_, _ = c.Update(othersMsg{gen: c.gen, others: again})
	if c.folded["others/team/acme/frontend"] {
		t.Error("reappeared team did not open")
	}
}

func TestCrossTeamSubheadings80x24AndEnglish(t *testing.T) {
	c := teamModel(CrossOptions{})
	c.width, c.height = 80, 24
	c.others.PRs[0].TeamsKnown = false
	lines := strings.Split(c.View().Content, "\n")
	if len(lines) != 24 {
		t.Fatalf("%d lines, want 24", len(lines))
	}
	for _, l := range lines {
		if w := ansi.StringWidth(l); w > 80 {
			t.Fatalf("line width %d > 80: %q", w, ansi.Strip(l))
		}
	}

	i18n.SetDefaultForTests(t, i18n.En)
	ce := teamModel(CrossOptions{Lang: i18n.En})
	ce.others.PRs[0].TeamsKnown = false
	s := crossScreen(ce)
	for _, want := range []string{
		"▾ Asked of your team 3  cannot confirm your teams, so showing all requested teams (owner: acme)",
		"▾ acme/backend 2",
		"▾ acme/frontend 1",
		"▾ team unknown 1",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in English:\n%s", want, s)
		}
	}
	for _, no := range []string{"チームに依頼", "どのチームか分かりません", "確かめられ"} {
		if strings.Contains(s, no) {
			t.Errorf("Japanese %q leaked in English:\n%s", no, s)
		}
	}
}
