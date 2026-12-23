package readmodel

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
)

// The plural of the notes: 1 is singular, 0 says nothing, and 2 and above are plural, in
// both counts.
func TestAttackPublishNotesPlural(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	cases := []struct {
		local, unresolved, unreviewed int
		want                          []string
	}{
		{0, 0, 0, nil},
		{1, 1, 0, []string{"1 local thread (with its talk with the agent) is not put on the PR · 1 unresolved"}},
		{1, 0, 0, []string{"1 local thread (with its talk with the agent) is not put on the PR"}},
		{0, 0, 1, []string{"1 commit is not reviewed"}},
		{2, 2, 0, []string{"2 local threads (with their talks with the agent) are not put on the PR · 2 unresolved"}},
		{0, 0, 2, []string{"2 commits are not reviewed"}},
		{11, 11, 21, []string{"11 local threads (with their talks with the agent) are not put on the PR · 11 unresolved", "21 commits are not reviewed"}},
		{-1, -1, -1, nil},
	}
	for _, c := range cases {
		got := PublishNotes(0, c.local, c.unresolved, c.unreviewed)
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("PublishNotes(%d, %d, %d) = %q, want %q", c.local, c.unresolved, c.unreviewed, got, c.want)
		}
	}
	if got := RespondNotes(1); len(got) != 1 || got[0] != "1 commit is not reviewed" {
		t.Errorf("RespondNotes(1) = %q", got)
	}
	if got := RespondNotes(0); len(got) != 0 {
		t.Errorf("RespondNotes(0) = %q", got)
	}
}

// The guide of a fast-forward has no verb left and no Japanese for any reason, even with an
// empty branch, a worktree with spaces and a detail of GitHub's with a percent sign; the
// codes (Reason) are the same in both languages.
func TestAttackGuideForInBothLanguages(t *testing.T) {
	reasons := []outbox.FFReason{outbox.FFDiverged, outbox.FFDirty, outbox.FFInProgress, outbox.FFSettings,
		outbox.FFPathExists, outbox.FFUnsafeWorktree, outbox.FFTooMany, outbox.FFNotTheRepository,
		outbox.FFRemoteMoved, outbox.FFLocalMoved, outbox.FFRunsChanged, outbox.FFHalfMoved, "", "unknown"}
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		i18n.SetDefaultForTests(t, l)
		for _, r := range reasons {
			for _, args := range [][3]string{{"", "", ""}, {"/a b/c", "feat/x", "100% %s %d"}} {
				g := GuideFor(r, args[0], args[1], args[2])
				if g == nil {
					continue
				}
				if g.Reason != string(r) {
					t.Errorf("%v %q: reason %q", l, r, g.Reason)
				}
				if strings.Contains(g.Text.String(), "%!") {
					t.Errorf("%v %q: verb left: %q", l, r, g.Text)
				}
				if l == i18n.En && args[2] == "" {
					noJapanese(t, "guide "+string(r), g.Text.String())
				}
			}
		}
	}
}

// The next actions in English name the commands and tools the same as in Japanese, and
// every next action of the CLI names no MCP tool of the other form.
func TestAttackNextActionKeepsNamesAcrossLanguages(t *testing.T) {
	ja := nextActions()
	i18n.SetDefaultForTests(t, i18n.En)
	en := nextActions()
	if len(ja) != len(en) {
		t.Fatalf("%d != %d", len(ja), len(en))
	}
	names := []string{"wait_for_review", "request_review", "mark_addressed", "draft_reply", "yugao review wait",
		"yugao review request", "yugao thread draft-reply", "yugao thread addressed", "Yugao-Thread:", "needs_agent",
		"sync_reviews", "propose_reviewers", "after_publish: true", "--after-publish"}
	for i := range ja {
		for _, n := range names {
			if strings.Contains(ja[i], n) != strings.Contains(en[i], n) {
				t.Errorf("action %d: %q differs in the two languages\nja: %s\nen: %s", i, n, ja[i], en[i])
			}
		}
	}
}
