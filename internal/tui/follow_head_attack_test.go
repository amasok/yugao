package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Ways to have the branch moved under a screen the user writes or confirms at, and words of
// GitHub's that may break the screen (openspec/changes/archive/2026-12-26-send-all design-follow.md 1・3.4 章).

// The branch waits for the screen on top to be closed, and is still asked for then.
func TestAttackFollowHeadsWaitsForScreens(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ over, under func(m *Model) }{
		"@":                   {func(m *Model) { m.opt.Review = &fakeReview{}; m.openAsk("") }, func(m *Model) { m.pop() }},
		"a screen to confirm": {func(m *Model) { m.pushView(&mergeView{pv: mergePreview("chg_1")}) }, func(m *Model) { m.pop() }},
		"F":                   {func(m *Model) { m.pushView(&ffView{}) }, func(m *Model) { m.pop() }},
		"b of the stack":      {func(m *Model) { m.pushView(&restackView{}) }, func(m *Model) { m.pop() }},
		"the input":           {func(m *Model) { m.input = &inputState{} }, func(m *Model) { m.input = nil }},
		"a send":              {func(m *Model) { m.sending = true }, func(m *Model) { m.sending = false }},
		"a write":             {func(m *Model) { m.inflight++ }, func(m *Model) { m.inflight-- }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, h := touchModel(t)
			m.touch("chg_1")
			tc.over(m)
			if got := touchedNow(m, h); got != nil {
				t.Fatalf("moved under it: %v", got)
			}
			tc.under(m)
			if got := touchedNow(m, h); !slices.Equal(got, []string{"chg_1"}) {
				t.Errorf("after it: %v", got)
			}
		})
	}
}

// A send pressed while the branches are moved goes after, whatever came of them.
func TestAttackSendWaitsForFollowedHeads(t *testing.T) {
	t.Parallel()
	for name, msg := range map[string]followedMsg{
		"moved":   {asked: []string{"chg_1"}, heads: []app.HeadFollowed{{ChangeID: "chg_1", Moved: true, Commits: 2, Base: "main"}}},
		"stayed":  {asked: []string{"chg_1"}, heads: []app.HeadFollowed{stayed(app.StayDirty)}},
		"nothing": {asked: []string{"chg_1"}},
		"failed":  {asked: []string{"chg_1"}, err: errors.New("no store")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, h := touchModel(t)
			m.opt.Publish = &fakePublish{h: h}
			m.touch("chg_1")
			if m.followCmd() == nil {
				t.Fatal("not started")
			}
			if cmd := m.send(); cmd != nil || !m.sending {
				t.Fatalf("sent with the lock held (sending %v)", m.sending)
			}
			m.inflight--
			if m.gotFollowed(msg) == nil || !m.sending || m.gh.follow.send || m.gh.follow.busy {
				t.Fatalf("not sent after it (sending %v)", m.sending)
			}
		})
	}
}

// An author and a base of GitHub's with control characters and great length: the words are
// one line without them, and the screen keeps to its width.
func TestAttackHeadWordsOfAHostileName(t *testing.T) {
	t.Parallel()
	evil := termsafe.VisibleText("mallory\x1b]0;pwn\x07\x1b[2J\r\n" + strings.Repeat("あ", 300))
	others := stayed(app.StayOthers)
	others.Author, others.Commits = evil, 2
	moved := stayed("")
	moved.Moved, moved.Commits, moved.Base, moved.Warnings = true, 1, evil, []termsafe.Text{evil}
	for _, x := range []app.HeadFollowed{others, moved} {
		if s := headFollowWords(i18n.Ja, x); strings.ContainsAny(s, "\x1b\x07\r\n") {
			t.Errorf("control characters in %q", s)
		}
	}
	for _, width := range []int{20, 40, 80} {
		m, _ := touchModel(t)
		m.opt.FastForward = &fakeForward{}
		m.width, m.height = width, 30
		m.ov.HeadOID, m.ov.PR = oidHere, &readmodel.PRState{GitHubHeadOID: oidGitHub}
		m.gh.head = &app.HeadRelation{Known: true, GitHubOID: oidGitHub, LocalOID: oidHere, BehindUnknown: true}
		m.gh.headKey = m.headWant()
		m.pushView(m.newTabs(tabOverview))
		m.gotFollowed(followedMsg{asked: []string{"chg_1"}, heads: []app.HeadFollowed{others}})
		screen := m.render()
		if strings.Contains(screen, "\x1b]") || strings.Contains(screen, "\x07") {
			t.Errorf("%d: an escape of the name's on the screen", width)
		}
		for _, line := range strings.Split(screen, "\n") {
			if w := ansi.StringWidth(line); w > width {
				t.Errorf("%d: a line %d wide: %q", width, w, ansi.Strip(line))
			}
		}
	}
}
