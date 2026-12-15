package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Independent attack tests on team subheadings in the cross-repo view
// (openspec/changes/archive/2026-12-10-cross-organize/design.md 1・2・3・5 章, design-read.md 6 章).

func assertViewSafe(t *testing.T, raw string) {
	t.Helper()
	if !utf8.ValidString(raw) {
		t.Fatalf("view contains invalid UTF-8")
	}
	// Strip SGR/ANSI styling first: every remaining rune must pass termsafe.Safe
	// (no hidden bidi, zero-width, tag, C0/C1, DEL).
	plain := ansi.Strip(raw)
	if !termsafe.Safe(plain) {
		t.Fatalf("plain view failed termsafe.Safe:\n%q", plain)
	}
	// Check raw output too: no OSC/APC/CSI-other-than-SGR, no raw C0 (other than \n),
	// C1, DEL, bidi, or zero-width characters.
	for _, seq := range []string{"\x1b]", "\x1b_", "\x1bP", "\x1b^", "\x1bX", "\x07", "\x00", "\x7f", "\u009b", "\u200b", "\u202e", "\u2066", "\u2069", "\ufeff", "\u2060"} {
		if strings.Contains(raw, seq) {
			t.Fatalf("raw view contains unsafe sequence %q", seq)
		}
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\x1b' {
			continue
		}
		if i+1 >= len(raw) || raw[i+1] != '[' {
			t.Fatalf("raw view contains non-CSI escape at %d", i)
		}
		j := i + 2
		for j < len(raw) && ((raw[j] >= '0' && raw[j] <= '9') || raw[j] == ';') {
			j++
		}
		if j >= len(raw) || raw[j] != 'm' {
			t.Fatalf("raw view contains non-SGR CSI escape at %d: %q", i, raw[i:min(len(raw), i+16)])
		}
	}
}

func assertFits80x24(t *testing.T, c *CrossModel) {
	t.Helper()
	raw := c.View().Content
	assertViewSafe(t, raw)
	lines := strings.Split(raw, "\n")
	if len(lines) != 24 {
		t.Fatalf("got %d lines, want 24:\n%s", len(lines), ansi.Strip(raw))
	}
	for idx, l := range lines {
		if w := ansi.StringWidth(l); w > 80 {
			t.Fatalf("line %d width %d > 80: %q", idx+1, w, ansi.Strip(l))
		}
	}
}

// Malicious or invalid team slugs and owner names (control chars, ANSI/OSC52, C1,
// zero-width, bidi, newlines, oversized strings) must never create subheadings or leak
// unsafe sequences to the terminal.
func TestCrossTeamAttackUntrustedSlugsAndOwnersSanitized(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	nastyOwner := "bad\x1b]52;c;QUFB\x07\x1b[31m\u202e\u200b\u2066\u009b31m\nowner" + strings.Repeat("X", 200)
	c := newCrossAll(context.Background(), CrossOptions{
		Now: func() time.Time { return now },
	})

	t.Cleanup(c.Close)
	c.width, c.height = 80, 24
	c.regOK = true
	c.reg.Repos = []app.RegisteredRepo{
		{Name: "api", GitHub: "acme/api"},
		{Name: "nasty", GitHub: nastyOwner + "/repo"},
	}
	c.repos["api"] = readmodel.CrossRepo{Name: "api", Status: readmodel.CrossOK, ReadAt: now}
	c.repos["nasty"] = readmodel.CrossRepo{Name: "nasty", Status: readmodel.CrossOK, ReadAt: now}

	rawTeams := []string{
		"acme/bad\x1b[31m",
		"acme/osc\x1b]52;c;AAAA\x07",
		"acme/zw\u200bsp",
		"acme/bom\ufeff",
		"acme/bidi\u202erev",
		"acme/lri\u2066iso",
		"acme/nul\x00byte",
		"acme/del\x7f",
		"acme/nl\nbreak",
		"acme/tab\tbreak",
		"acme/c1\u009b31m",
		"acme/badutf8\xff",
		"acme/tag\U000e0041",
		"-leading/dash",
		"acme/",
		"/noslug",
		"acme/nested/slug",
		"acme/日本語",
		strings.Repeat("a", 40) + "/slug",  // owner > 39
		"acme/" + strings.Repeat("b", 101), // slug > 100
		"acme/" + strings.Repeat("c", 500), // very long
	}
	// As readmodel.OtherPROf makes them (#155 stage b: the TUI draws a Text as it is); the
	// TUI still checks each as a heading.
	badTeams := make([]termsafe.Text, len(rawTeams))
	for i, s := range rawTeams {
		badTeams[i] = termsafe.VisibleText(s)
	}
	maxValid := strings.Repeat("a", 39) + "/" + strings.Repeat("z", 100)

	c.folded[secNone] = false
	c.others = &readmodel.Others{
		ReadAt:     now,
		TeamsKnown: false,
		PRs: []readmodel.OtherPR{
			{
				Repo:   "api",
				Number: 1,
				// The title and author as readmodel.OtherPROf makes them (#155 stage b: a Text is
				// drawn as it is).
				Title:       termsafe.VisibleText("Evil\x1b]52;c;AAAA\x07\u202e\u200bTitle\nNext"),
				Author:      termsafe.VisibleText("bob\x1b[31m\u202e"),
				Ask:         "team",
				Teams:       badTeams,
				ViewerTeams: badTeams,
				TeamsKnown:  true,
				UpdatedAt:   now,
			},
			{
				Repo:        "api",
				Number:      2,
				Title:       "Boundary max team",
				Author:      "carol",
				Ask:         "team",
				Teams:       []termsafe.Text{termsafe.Text(maxValid)},
				ViewerTeams: []termsafe.Text{termsafe.Text(maxValid)},
				TeamsKnown:  true,
				UpdatedAt:   now,
			},
			{
				Repo:       "nasty",
				Number:     3,
				Title:      "Unknown owner nasty",
				Author:     "dave",
				Ask:        "team",
				Teams:      []termsafe.Text{"nasty/core", "nasty/bad\u202e\x1b[31m"},
				TeamsKnown: false,
				UpdatedAt:  now,
			},
			{
				Repo:       "api",
				Number:     4,
				Title:      "Direct nasty teams",
				Author:     "eve",
				Ask:        "direct",
				Teams:      badTeams[:5],
				TeamsKnown: true,
				UpdatedAt:  now,
			},
		},
	}
	c.clamp()
	assertFits80x24(t, c)

	s := crossScreen(c)
	// Max-boundary valid team must appear as a subheading (truncated cleanly to 80 cols).
	if !strings.Contains(s, "▾ "+strings.Repeat("a", 39)+"/") {
		t.Errorf("max-boundary valid team subheading missing:\n%s", s)
	}
	// The teams of PR #1 that are not team names once through termsafe make no subheading;
	// those termsafe made into names (a NUL, DEL or C1 dropped) do, as when app reads them.
	for _, bad := range []string{"▾ acme/bad", "▾ acme/osc", "▾ acme/zw", "▾ acme/bom", "▾ acme/bidi", "▾ acme/lri",
		"▾ acme/nl", "▾ acme/tab", "▾ acme/badutf8", "▾ acme/tag", "▾ -leading", "▾ acme/nested", "▾ acme/日本語",
		"▾ /noslug", "▾ " + strings.Repeat("a", 40) + "/", "▾ acme/bbb", "▾ acme/ccc"} {
		if strings.Contains(s, bad) {
			t.Errorf("invalid team %q made a subheading:\n%s", bad, s)
		}
	}
	for _, made := range []string{"▾ acme/del 1", "▾ acme/nulbyte 1", "▾ acme/c131m 1"} {
		if !strings.Contains(s, made) {
			t.Errorf("no subheading %q:\n%s", made, s)
		}
	}
	// Unknown owner warning must be sanitized (bidi converted to ⟨U+202E⟩, never raw).
	if !strings.Contains(s, "⟨U+202E⟩") {
		t.Errorf("expected visible marker for nasty owner bidi char:\n%s", s)
	}

	// Move cursor across every visible row (including headings and subheadings) and verify 80x24 safety.
	items, _ := c.layout(80)
	for i := range items {
		c.cursor = i
		c.selKey = items[i].key()
		assertFits80x24(t, c)
	}
}

// Over 50 distinct teams in one reading: only the first 50 sorted subheadings appear;
// PRs belonging solely to the 51st+ fall into "どのチームか分かりません", and PRs in
// both <=50th and 51st+ omit the 51st+ from +slug.
func TestCrossTeamAttackSubheadingCap50(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	c := teamModel(CrossOptions{})
	c.width, c.height = 80, 24

	prs := make([]readmodel.OtherPR, 0, 52)
	for i := 1; i <= 51; i++ {
		slug := fmt.Sprintf("acme/t%02d", i)
		prs = append(prs, readmodel.OtherPR{
			Repo:        "api",
			Number:      100 + i,
			Title:       termsafe.Text(fmt.Sprintf("PR %02d", i)),
			Author:      "alice",
			Ask:         "team",
			Teams:       []termsafe.Text{termsafe.Text(slug)},
			ViewerTeams: []termsafe.Text{termsafe.Text(slug)},
			TeamsKnown:  true,
			UpdatedAt:   now,
		})
	}
	// PR belonging to both t01 (kept) and t51 (dropped by 50-subheading cap).
	prs = append(prs, readmodel.OtherPR{
		Repo:        "web",
		Number:      200,
		Title:       "Spans cap",
		Author:      "bob",
		Ask:         "team",
		Teams:       []termsafe.Text{"acme/t01", "acme/t51"},
		ViewerTeams: []termsafe.Text{"acme/t01", "acme/t51"},
		TeamsKnown:  true,
		UpdatedAt:   now,
	})
	c.others = &readmodel.Others{ReadAt: now, TeamsKnown: true, PRs: prs}
	c.clamp()

	plan := planTeamSubheadings(c.others.PRs)
	if len(plan.teams) != 50 {
		t.Fatalf("planned teams = %d, want 50", len(plan.teams))
	}

	// Unfold/scroll via layout to inspect all headings without viewport truncation.
	_, lines := c.layout(80)
	var all strings.Builder
	for _, l := range lines {
		all.WriteString(ansi.Strip(l.text))
		all.WriteByte('\n')
	}
	full := all.String()

	if !strings.Contains(full, "▾ チームに依頼 52\n") {
		t.Errorf("parent count wrong:\n%s", full)
	}
	if !strings.Contains(full, "▾ acme/t50 1\n") {
		t.Errorf("50th team missing:\n%s", full)
	}
	if strings.Contains(full, "acme/t51") || strings.Contains(full, "+t51") {
		t.Errorf("51st team leaked as subheading or +slug:\n%s", full)
	}
	if !strings.Contains(full, "▾ どのチームか分かりません 1\n") {
		t.Errorf("51st-only PR did not move to unknown bucket:\n%s", full)
	}
	assertFits80x24(t, c)
}

// A PR spanning 3 teams is counted once in "チームに依頼 n", even after duplicate team
// entries and across r, u, /, /@prefix, and combined filters.
func TestCrossTeamAttackMultiTeamCountOnceAcrossAllFilters(t *testing.T) {
	t.Parallel()
	c := teamModel(CrossOptions{})
	now := c.opt.Now()
	c.width, c.height = 80, 24
	c.others.Viewer = "kai"
	// Replace PRs: PR #12 spans 3 viewer teams (with duplicate entry), #77 spans 1, #5 unknown.
	c.others.PRs = []readmodel.OtherPR{
		{
			Repo:        "web",
			Number:      12,
			Title:       "Multi team PR",
			Author:      "Carol",
			Ask:         "team",
			Teams:       []termsafe.Text{"acme/gamma", "acme/alpha", "acme/beta", "acme/alpha", "acme/outsider"},
			ViewerTeams: []termsafe.Text{"acme/gamma", "acme/alpha", "acme/beta", "acme/alpha"},
			TeamsKnown:  true,
			UpdatedAt:   now,
		},
		{
			Repo:        "api",
			Number:      77,
			Title:       "Single team PR",
			Author:      "bob",
			Ask:         "team",
			Teams:       []termsafe.Text{"acme/alpha"},
			ViewerTeams: []termsafe.Text{"acme/alpha"},
			TeamsKnown:  true,
			UpdatedAt:   now,
		},
		{
			Repo:        "infra",
			Number:      5,
			Title:       "Unknown team PR",
			Author:      "Carol",
			Ask:         "team",
			Teams:       []termsafe.Text{"acme/other"},
			ViewerTeams: nil,
			TeamsKnown:  true,
			UpdatedAt:   now,
		},
	}
	c.clamp()
	assertFits80x24(t, c)

	s := crossScreen(c)
	if !strings.Contains(s, "▾ チームに依頼 3\n") {
		t.Fatalf("unfiltered count:\n%s", s)
	}
	if !strings.Contains(s, "▾ acme/alpha 2\n") || !strings.Contains(s, "▾ acme/beta 1\n") || !strings.Contains(s, "▾ acme/gamma 1\n") {
		t.Fatalf("subheading counts:\n%s", s)
	}
	// Duplicate acme/alpha must not produce +alpha on acme/alpha's row; each subheading
	// only shows the OTHER two teams as +slug.
	lines := strings.Split(s, "\n")
	seenAlpha, seenBeta, seenGamma := false, false, false
	for i, line := range lines {
		if !strings.Contains(line, "#12") || i == 0 {
			continue
		}
		prev := lines[i-1]
		switch {
		case strings.Contains(prev, "acme/alpha"):
			seenAlpha = true
			if strings.Contains(line, "+alpha") || !strings.Contains(line, "+beta +gamma") {
				t.Fatalf("unexpected +slug under acme/alpha: %q", line)
			}
		case strings.Contains(prev, "acme/beta"):
			seenBeta = true
			if strings.Contains(line, "+beta") || !strings.Contains(line, "+alpha +gamma") {
				t.Fatalf("unexpected +slug under acme/beta: %q", line)
			}
		case strings.Contains(prev, "acme/gamma"):
			seenGamma = true
			if strings.Contains(line, "+gamma") || !strings.Contains(line, "+alpha +beta") {
				t.Fatalf("unexpected +slug under acme/gamma: %q", line)
			}
		}
	}
	if !seenAlpha || !seenBeta || !seenGamma {
		t.Fatalf("did not see #12 under all 3 subheadings:\n%s", s)
	}

	// r on web's #12: 1 distinct PR across 3 subheadings -> "1 / 3".
	moveTo(t, c, "o\x00web\x0012\x00acme/beta")
	crossPress(c, "r")
	s = crossScreen(c)
	for _, want := range []string{"▾ チームに依頼 1 / 3", "▾ acme/alpha 1 / 2", "▾ acme/beta 1 / 1", "▾ acme/gamma 1 / 1"} {
		if !strings.Contains(s, want) {
			t.Errorf("after r, missing %q:\n%s", want, s)
		}
	}
	assertFits80x24(t, c)

	// u on #12 (Carol): Carol has #12 (web) and #5 (infra), with r=web only #12 remains -> still 1 / 3.
	moveTo(t, c, "o\x00web\x0012\x00acme/gamma")
	crossPress(c, "u")
	s = crossScreen(c)
	if !strings.Contains(s, "▾ チームに依頼 1 / 3") {
		t.Errorf("after r+u, parent count wrong:\n%s", s)
	}

	// Clear r (keeps u=Carol): now #12 (3 subheadings) + #5 (unknown) = 2 distinct PRs -> "2 / 3".
	crossPress(c, "r")
	s = crossScreen(c)
	for _, want := range []string{"▾ チームに依頼 2 / 3", "▾ acme/alpha 1 / 2", "▾ acme/beta 1 / 1", "▾ acme/gamma 1 / 1", "▾ どのチームか分かりません 1 / 1"} {
		if !strings.Contains(s, want) {
			t.Errorf("after u only (Carol), missing %q:\n%s", want, s)
		}
	}

	// Add text filter "Multi": narrows to #12 only -> "1 / 3".
	typeFilter(c, "Multi")
	s = crossScreen(c)
	if !strings.Contains(s, "▾ チームに依頼 1 / 3") || strings.Contains(s, "どのチームか分かりません") {
		t.Errorf("after u + text, count wrong:\n%s", s)
	}
	crossPress(c, "esc")

	// /@CAR (case-insensitive login prefix) matches Carol's #12 and #5 -> "2 / 3".
	typeFilter(c, "@CAR")
	s = crossScreen(c)
	if !strings.Contains(s, "▾ チームに依頼 2 / 3") || strings.Contains(s, "#77") {
		t.Errorf("after /@CAR, count wrong:\n%s", s)
	}

	// /@me hides all others' PRs (and therefore hides team subheadings).
	crossPress(c, "esc")
	typeFilter(c, "@me")
	if s := crossScreen(c); strings.Contains(s, "チームに依頼") || !strings.Contains(s, "絞り込みに合う行はありません") {
		t.Errorf("/@me should hide others' team PRs:\n%s", s)
	}
}

// Re-read pruning edge cases: unknown bucket folded state pruned on disappear and opened
// on reappear, othAgain path prunes too, stale generation or error does not prune, and
// cursor on a disappearing subheading/row clamps safely.
func TestCrossTeamAttackRereadPruneEdgeCases(t *testing.T) {
	t.Parallel()
	c := teamModel(CrossOptions{})
	c.width, c.height = 80, 24

	// Fold "どのチームか分かりません" and acme/frontend, keep cursor on acme/frontend's heading.
	moveTo(t, c, sectionKey(secTeamUnknown))
	crossPress(c, "z")
	moveTo(t, c, "o\x00web\x0012\x00acme/frontend")
	crossPress(c, "z")
	if !c.folded[secTeamUnknown] || !c.folded["others/team/acme/frontend"] {
		t.Fatalf("folded setup failed: %v", c.folded)
	}

	// Stale generation othersMsg must be ignored and keep folded states.
	_, _ = c.Update(othersMsg{gen: c.gen - 1, others: readmodel.Others{ReadAt: c.opt.Now()}})
	if !c.folded[secTeamUnknown] || !c.folded["others/team/acme/frontend"] {
		t.Fatalf("stale gen pruned folded state: %v", c.folded)
	}

	// Failed othersMsg must not prune folded states.
	_, _ = c.Update(othersMsg{gen: c.gen, err: context.DeadlineExceeded})
	if !c.folded[secTeamUnknown] || !c.folded["others/team/acme/frontend"] {
		t.Fatalf("error othersMsg pruned folded state: %v", c.folded)
	}

	// Re-read with othAgain=true dropping both acme/frontend and unknown bucket while cursor
	// was on acme/frontend heading.
	c.othAgain = true
	next := *c.others
	next.PRs = []readmodel.OtherPR{c.others.PRs[0]} // only acme/backend
	_, _ = c.Update(othersMsg{gen: c.gen, others: next})
	if _, ok := c.folded["others/team/acme/frontend"]; ok {
		t.Errorf("othAgain path did not prune disappeared team")
	}
	if _, ok := c.folded[secTeamUnknown]; ok {
		t.Errorf("othAgain path did not prune disappeared unknown subheading")
	}
	items, _ := c.layout(80)
	if c.cursor < 0 || c.cursor >= len(items) {
		t.Fatalf("cursor out of bounds after disappear: %d / %d", c.cursor, len(items))
	}

	// When unknown PRs return later, "どのチームか分かりません" must start open.
	again := *c.others
	again.PRs = append(again.PRs, readmodel.OtherPR{
		Repo:        "infra",
		Number:      99,
		Title:       "Another unknown",
		Author:      "dave",
		Ask:         "team",
		Teams:       []termsafe.Text{"acme/other"},
		ViewerTeams: nil,
		TeamsKnown:  true,
		UpdatedAt:   c.opt.Now(),
	})
	_, _ = c.Update(othersMsg{gen: c.gen, others: again})
	if c.folded[secTeamUnknown] {
		t.Errorf("reappeared unknown subheading stayed folded")
	}
	if s := crossScreen(c); !strings.Contains(s, "▾ どのチームか分かりません 1") {
		t.Errorf("reappeared unknown subheading not open:\n%s", s)
	}
}

// Combined key sequences on team subheadings: z/Z/enter/r/u///esc/home/G/end, empty filter
// recovery, typing esc preserves r/u, and enter on a row opens confirmation.
func TestCrossTeamAttackCombinedKeyOperations(t *testing.T) {
	t.Parallel()
	c := teamModel(CrossOptions{})
	c.width, c.height = 80, 24

	// Initial cursor (not picked yet) starts on the first non-heading row (repos: s\x00api).
	if k := cursorKey(t, c); k != "s\x00api" {
		t.Fatalf("initial cursor = %q", k)
	}

	// Move to first team row under acme/backend and fold it via z.
	moveTo(t, c, "o\x00api\x0077\x00acme/backend")
	crossPress(c, "z")
	if k := cursorKey(t, c); k != sectionKey("others/team/acme/backend") {
		t.Fatalf("z cursor = %q", k)
	}
	moveTo(t, c, sectionKey("others/team/acme/frontend"))
	crossPress(c, "enter")
	if !c.folded["others/team/acme/frontend"] || c.folded[secTeamUnknown] {
		t.Fatalf("unexpected folded state: %v", c.folded)
	}

	// Fold "repos" so home lands on the first open non-heading row under team (PR #5 under unknown).
	moveTo(t, c, sectionKey(secRepos))
	crossPress(c, "z")
	crossPress(c, "home")
	if k := cursorKey(t, c); k != "o\x00infra\x005" {
		t.Fatalf("home cursor = %q", k)
	}

	// Apply r=infra, then type filter "/" + "zzz" + esc while typing: r must stay!
	crossPress(c, "r")
	crossPress(c, "/", "z", "z", "z", "esc")
	if c.filtering || c.filter != "" || c.fRepo != "infra" {
		t.Fatalf("esc while typing broke filters: filtering=%v filter=%q fRepo=%q", c.filtering, c.filter, c.fRepo)
	}

	// Now filter to 0 matches via text "nomatch": pressing movement/fold/enter/x keys
	// on empty result must not panic, and esc restores everything keeping folded state.
	typeFilter(c, "nomatch")
	if s := crossScreen(c); !strings.Contains(s, "絞り込みに合う行はありません") {
		t.Fatalf("expected empty filter notice:\n%s", s)
	}
	for _, k := range []string{"j", "k", "home", "G", "end", "ctrl+f", "ctrl+b", "ctrl+d", "ctrl+u", "z", "enter", "x"} {
		crossPress(c, k)
		assertFits80x24(t, c)
	}
	// esc clears all filters (r and text), keeping acme/backend & acme/frontend folded.
	crossPress(c, "esc")
	if c.fRepo != "" || c.fAuthor != "" || c.filter != "" {
		t.Fatalf("esc did not clear all filters: %q %q %q", c.fRepo, c.fAuthor, c.filter)
	}
	if !c.folded["others/team/acme/backend"] || !c.folded["others/team/acme/frontend"] {
		t.Fatalf("esc lost folded subheadings: %v", c.folded)
	}

	// Open all with Z (once to fold all since unknown is open, once to open all).
	moveTo(t, c, "o\x00infra\x005")
	crossPress(c, "Z")
	if k := cursorKey(t, c); k != sectionKey(secOthers) {
		t.Fatalf("Z on nested row moved cursor to %q, want %q", k, sectionKey(secOthers))
	}
	crossPress(c, "Z")
	for _, id := range []string{secOthers, secTeam, "others/team/acme/backend", "others/team/acme/frontend", secTeamUnknown, secNone} {
		if c.folded[id] {
			t.Errorf("second Z left %s folded", id)
		}
	}

	// enter on a duplicated team PR row asks confirmation (not treated as heading).
	moveTo(t, c, "o\x00web\x0012\x00acme/frontend")
	crossPress(c, "enter")
	if c.confirm == nil || !strings.Contains(c.confirm.text, "#12") {
		t.Fatalf("enter on team PR row did not prompt: %+v", c.confirm)
	}
	crossPress(c, "n")
	if c.confirm != nil {
		t.Fatalf("n did not dismiss confirm")
	}

	// G / end goes to the last non-heading row (now under none since Z opened all).
	crossPress(c, "end")
	items, _ := c.layout(80)
	if c.cursor != lastRow(items) || items[c.cursor].kind == itemSection {
		t.Fatalf("end did not land on last row: cursor=%d kind=%v", c.cursor, items[c.cursor].kind)
	}
}

// Mixed boundary cases: known owner + unknown owner (with bogus ViewerTeams ignored,
// duplicate owner casing merged, and fallback when GitHub repo has no slash) + unknown
// team bucket + normal direct/none/TeamUnsure rows + filtering hiding unknown owner note.
func TestCrossTeamAttackMixedKnownUnknownOwnersAndFallback(t *testing.T) {
	c := teamModel(CrossOptions{})
	now := c.opt.Now()
	c.width, c.height = 80, 24
	c.reg.Repos = append(c.reg.Repos,
		app.RegisteredRepo{Name: "sec1", GitHub: "Beta/sec1"},
		app.RegisteredRepo{Name: "sec2", GitHub: "beta/sec2"},
		app.RegisteredRepo{Name: "noslash", GitHub: "invalid-format"},
	)
	for _, name := range []string{"sec1", "sec2", "noslash"} {
		c.repos[name] = readmodel.CrossRepo{Name: name, Status: readmodel.CrossOK, ReadAt: now}
	}
	c.folded[secNone] = false

	c.others = &readmodel.Others{
		ReadAt:     now,
		TeamsKnown: false,
		PRs: []readmodel.OtherPR{
			// Known owner acme: only ViewerTeams (acme/backend), not outsider acme/ops.
			{
				Repo:        "api",
				Number:      10,
				Title:       "Known owner",
				Author:      "alice",
				Ask:         "team",
				Teams:       []termsafe.Text{"acme/backend", "acme/ops"},
				ViewerTeams: []termsafe.Text{"acme/backend"},
				TeamsKnown:  true,
				UpdatedAt:   now,
			},
			// Unknown owner Beta (and beta): must use Teams, ignoring stale ViewerTeams;
			// owner casing merged to single "Beta".
			{
				Repo:        "sec1",
				Number:      20,
				Title:       "Unknown owner 1",
				Author:      "bob",
				Ask:         "team",
				Teams:       []termsafe.Text{"Beta/core"},
				ViewerTeams: []termsafe.Text{"Beta/should-be-ignored"},
				TeamsKnown:  false,
				UpdatedAt:   now,
			},
			{
				Repo:       "sec2",
				Number:     21,
				Title:      "Unknown owner 2",
				Author:     "bob",
				Ask:        "team",
				Teams:      nil, // empty teams on unknown owner -> "どのチームか分かりません"
				TeamsKnown: false,
				UpdatedAt:  now,
			},
			// Normal direct + TeamUnsure in none.
			{
				Repo:       "api",
				Number:     30,
				Title:      "Direct PR",
				Author:     "carol",
				Ask:        "direct",
				Teams:      []termsafe.Text{"acme/ops"},
				TeamsKnown: true,
				UpdatedAt:  now,
			},
			{
				Repo:       "api",
				Number:     31,
				Title:      "Unsure PR",
				Author:     "dave",
				Ask:        "none",
				TeamUnsure: true,
				TeamsKnown: true,
				UpdatedAt:  now,
			},
		},
	}
	c.clamp()
	assertFits80x24(t, c)

	_, lines := c.layout(80)
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(ansi.Strip(l.text))
		b.WriteByte('\n')
	}
	full := b.String()

	if !strings.Contains(full, "▾ チームに依頼 3  入っているチームを確かめられないので、依頼されたチームをすべて出しています (owner: Beta)\n") {
		t.Errorf("unexpected team heading/owner note:\n%s", full)
	}
	if strings.Contains(full, "should-be-ignored") || strings.Contains(full, "acme/ops 1") {
		t.Errorf("ignored ViewerTeams or outsider team appeared as subheading:\n%s", full)
	}
	if !strings.Contains(full, "▾ acme/backend 1") || !strings.Contains(full, "▾ Beta/core 1") || !strings.Contains(full, "▾ どのチームか分かりません 1") {
		t.Errorf("missing expected subheadings:\n%s", full)
	}
	if !strings.Contains(full, "▾ あなたに依頼 1") || !strings.Contains(full, "チーム?") {
		t.Errorf("missing direct or TeamUnsure row:\n%s", full)
	}

	// Filtering to repo=api hides Beta PRs, so the "(owner: Beta)" note disappears cleanly.
	moveTo(t, c, "o\x00api\x0010\x00acme/backend")
	crossPress(c, "r")
	s := crossScreen(c)
	if strings.Contains(s, "owner: Beta") || strings.Contains(s, "確かめられない") {
		t.Errorf("owner note leaked while filtered to known-only repo:\n%s", s)
	}
	crossPress(c, "esc")

	// Fallback when repo has no owner ("noslash"): shows generic note without "(owner: ...)".
	c.others.PRs = []readmodel.OtherPR{{
		Repo:       "noslash",
		Number:     40,
		Title:      "No slash repo",
		Author:     "eve",
		Ask:        "team",
		Teams:      []termsafe.Text{"other/team"},
		TeamsKnown: false,
		UpdatedAt:  now,
	}}
	c.clamp()
	assertFits80x24(t, c)
	_, fullLines := c.layout(140)
	var fb strings.Builder
	for _, l := range fullLines {
		fb.WriteString(ansi.Strip(l.text))
		fb.WriteByte('\n')
	}
	if !strings.Contains(fb.String(), "▾ チームに依頼 1  入っているチームを確かめられないので、依頼されたチームをすべて出しています\n") {
		t.Errorf("missing fallback unknown-owner note:\n%s", fb.String())
	}

	// TeamNote takes precedence over per-PR unknown owner note, even when TeamNote is set
	// alongside TeamsKnown=false PRs, and keeps "確かめられません" when no team PR exists.
	c.others.TeamNote = "チームを読み切れませんでした"
	c.clamp()
	assertFits80x24(t, c)
	_, tnLines := c.layout(140)
	var tnb strings.Builder
	for _, l := range tnLines {
		tnb.WriteString(ansi.Strip(l.text))
		tnb.WriteByte('\n')
	}
	if !strings.Contains(tnb.String(), "▾ チームに依頼 1  確かめられません\n") || strings.Contains(tnb.String(), "依頼されたチームをすべて出しています") {
		t.Errorf("TeamNote precedence broken:\n%s", tnb.String())
	}

	// English mode with long unknown owners still fits 80x24 and leaks no Japanese.
	i18n.SetDefaultForTests(t, i18n.En)
	ce := teamModel(CrossOptions{Lang: i18n.En})
	ce.width, ce.height = 80, 24
	ce.others.PRs[0].TeamsKnown = false
	assertFits80x24(t, ce)
	_, enLines := ce.layout(140)
	var enb strings.Builder
	for _, l := range enLines {
		enb.WriteString(ansi.Strip(l.text))
		enb.WriteByte('\n')
	}
	if strings.Contains(enb.String(), "チーム") || !strings.Contains(enb.String(), "cannot confirm your teams") {
		t.Errorf("unexpected English screen:\n%s", enb.String())
	}
}
