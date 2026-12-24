package readmodel

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

func noJapanese(t *testing.T, what string, ss ...string) {
	t.Helper()
	for _, s := range ss {
		if s == "" || i18n.HasJapanese(s) {
			t.Errorf("%s: %q", what, s)
		}
	}
}

// nextActions are every next action readmodel writes, MCP's and the CLI's.
func nextActions() []string {
	var out []string
	for _, st := range []review.State{review.StateOpen, review.StatePublished, review.StateClosed} {
		for _, turn := range []review.Turn{review.TurnUser, review.TurnAgent} {
			for _, by := range []string{"", review.ClosedByGitHub} {
				out = append(out, NextAction(st, turn, by), NextActionCLI(st, turn, by))
				c := ChangeSummary{Role: string(review.RoleTheirs), State: string(st), Turn: string(turn), ClosedBy: by}
				out = append(out, NextActionOf(c), NextActionOfCLI(c))
			}
		}
	}
	return out
}

// In English the texts for people readmodel writes (next_action, the guide of a
// fast-forward, the notes and labels of the confirmation screens) have no Japanese, and the
// codes next to them are the same in both languages (Issue #46, tasks.md 4.4).
func TestTextsInEnglish(t *testing.T) {
	ja := nextActions()
	jaGuide := GuideFor(outbox.FFDirty, "", "main", "")
	i18n.SetDefaultForTests(t, i18n.En)
	en := nextActions()
	noJapanese(t, "next_action", en...)
	for i := range ja {
		if ja[i] == en[i] {
			t.Errorf("next action %d is the same in both languages: %q", i, ja[i])
		}
	}
	for _, s := range en {
		if strings.Contains(s, "%!") {
			t.Errorf("a verb is left: %q", s)
		}
	}
	reasons := []outbox.FFReason{outbox.FFDiverged, outbox.FFDirty, outbox.FFInProgress, outbox.FFSettings,
		outbox.FFPathExists, outbox.FFUnsafeWorktree, outbox.FFTooMany, outbox.FFNotTheRepository,
		outbox.FFRemoteMoved, outbox.FFLocalMoved, outbox.FFRunsChanged, outbox.FFHalfMoved, "other"}
	for _, r := range reasons {
		for _, wt := range []string{"", "/work/tree"} {
			g := GuideFor(r, wt, "main", "detail")
			noJapanese(t, "guide "+string(r), g.Text.String())
			if g.Reason != string(r) {
				t.Errorf("guide reason = %q, want %q", g.Reason, r)
			}
		}
	}
	if g := GuideFor(outbox.FFDirty, "", "main", ""); g.Reason != jaGuide.Reason || g.Text == jaGuide.Text {
		t.Errorf("guide = %+v, Japanese %+v", g, jaGuide)
	}
	noJapanese(t, "notes", PublishNotes(1, 1, 1, 1)...)
	noJapanese(t, "notes", PublishNotes(2, 3, 2, 3)...)
	noJapanese(t, "notes", PublishNotes(0, 3, 0, 0)...)
	if got := PublishNotes(0, 1, 1, 2); got[0] != "1 local thread (with its talk with the agent) is not put on the PR · 1 unresolved" ||
		got[1] != "2 commits are not reviewed" {
		t.Errorf("notes = %q", got)
	}
	noJapanese(t, "labels", tCannotOpen.In(i18n.Default()), tLabelRequest.In(i18n.Default()), tLabelSubmit.In(i18n.Default()))
	noJapanese(t, "pending", PendingBodyWhy(&RespondPending{HasBody: true}))
}

// In Japanese the texts are as they were before they were made pairs.
func TestTextsInJapanese(t *testing.T) {
	if got := PublishNotes(1, 4, 2, 0); len(got) != 2 || got[0] != "題・本文に未解決のスレッドが 1 件あります" ||
		got[1] != "ローカルのスレッド 4 件 (agent との会話を含む) は PR に載りません ・ 未解決 2" {
		t.Errorf("notes = %q", got)
	}
	if got := PublishNotes(0, 3, 1, 0); len(got) != 1 || got[0] != "ローカルのスレッド 3 件 (agent との会話を含む) は PR に載りません ・ 未解決 1" {
		t.Errorf("notes = %q", got)
	}
	if got := PublishNotes(0, 2, 0, 0); len(got) != 1 || got[0] != "ローカルのスレッド 2 件 (agent との会話を含む) は PR に載りません" {
		t.Errorf("notes = %q", got)
	}
	if got := PublishNotes(0, 2, 2, 1); len(got) != 2 || got[0] != "ローカルのスレッド 2 件 (agent との会話を含む) は PR に載りません ・ 未解決 2" ||
		got[1] != "レビューしていないコミットが 1 件あります" {
		t.Errorf("notes = %q", got)
	}
	if got := NextAction(review.StateClosed, review.TurnUser, ""); got != "この変更は閉じられました" {
		t.Errorf("closed = %q", got)
	}
	if got := GuideFor(outbox.FFRemoteMoved, "", "main", "").Text; got != "GitHub のブランチが進みました。もう一度 F を" {
		t.Errorf("guide = %q", got)
	}
	if got := GuideFor(outbox.FFDirty, "", "main", "").Text.String(); !strings.HasPrefix(got, "ブランチ main をチェックアウトした作業ツリー に commit") {
		t.Errorf("guide = %q", got)
	}
	if got := PendingBodyWhy(&RespondPending{HasBody: true}); got != tPendingHasBody.In(i18n.Ja) || got == PendingBodyWhy(&RespondPending{}) {
		t.Errorf("why with a body = %q", got)
	}
}
