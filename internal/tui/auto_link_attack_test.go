package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/termsafe"
	"github.com/amasok/yugao/internal/tui/late"
)

// Attacks on the screens of linking without asking (#419, openspec/changes/archive/2026-12-26-send-all
// design-link.md 2 章, 5 章): a reading that comes late, or fails.

// unlinkedModel is a model on a change of one's own that has no pull request.
func unlinkedModel(t *testing.T) *Model {
	t.Helper()
	m := lateReadModel(false)
	m.opt.Sync = &lateSync{}
	m.ov.ID, m.changeID = "chg_a", "chg_a"
	m.ov.State, m.ov.Role, m.ov.PRNumber = string(review.StateOpen), string(review.RoleMine), 0
	return m
}

// What P was to go on with is not done once the user went to another change, and nothing of
// the first change's pull request is said on the second.
func TestAttackAutoLinkLateForAnotherChange(t *testing.T) {
	t.Parallel()
	for name, res := range map[string]app.AutoLinkResult{
		"none found": {},
		"found":      {Number: 7, Misses: []review.AutoLinkMiss{review.MissCommit}},
		"linked":     {Linked: true, Number: 7, Title: termsafe.TextOf("t")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := unlinkedModel(t)
			at := m.askedHere()
			m.changeID, m.ov.ID = "chg_b", "chg_b"
			went := false
			m.gotAutoLink(autoLinkMsg{id: "chg_a", at: at, res: res, then: func(*Model) tea.Cmd { went = true; return nil }})
			if went {
				t.Error("P went on for another change")
			}
			if lines := m.autoLinkLines(80); len(lines) != 0 {
				t.Errorf("said on another change: %q", lines)
			}
			if strings.Contains(m.status, "#7") {
				t.Errorf("status %q", m.status)
			}
		})
	}
}

// P on a head that has a pull request does not go on to make another, and a look that
// failed lets it go on (GitHub says why there).
func TestAttackAutoLinkPublishKey(t *testing.T) {
	t.Parallel()
	m := unlinkedModel(t)
	went := 0
	then := func(*Model) tea.Cmd { went++; return nil }
	m.gotAutoLink(autoLinkMsg{id: "chg_a", at: m.askedHere(), then: then,
		res: app.AutoLinkResult{Number: 7, Misses: []review.AutoLinkMiss{review.MissBase}}})
	if went != 0 || !m.isErr || !strings.Contains(m.status, "#7") {
		t.Errorf("went %d, status %q", went, m.status)
	}
	if lines := strings.Join(m.autoLinkLines(80), "\n"); !strings.Contains(lines, "#7") {
		t.Errorf("lines %q", lines)
	}
	m.gotAutoLink(autoLinkMsg{id: "chg_a", at: m.askedHere(), then: then, err: errors.New("offline")})
	if went != 1 {
		t.Errorf("went %d after a failed look", went)
	}
	if lines := m.autoLinkLines(80); len(lines) != 0 {
		t.Errorf("an old finding is still said: %q", lines)
	}
}

// A look nobody pressed a key for says nothing when it fails, and lets the next one go.
func TestAttackAutoLinkQuietFailure(t *testing.T) {
	t.Parallel()
	m := unlinkedModel(t)
	m.status, m.isErr, m.auto.busy = "as it was", false, true
	m.gotAutoLink(autoLinkMsg{id: "chg_a", auto: true, err: errors.New("429")})
	if m.auto.busy || m.isErr || m.status != "as it was" {
		t.Errorf("busy %v, status %q (error %v)", m.auto.busy, m.status, m.isErr)
	}
}

// The screen of the pull request linked is not opened over another change.
func TestAttackLinkedPRLate(t *testing.T) {
	t.Parallel()
	m := unlinkedModel(t)
	spot, at := m.spot(), askedFor[*linkedView](m)
	m.changeID, m.ov.ID = "chg_b", "chg_b"
	n := len(m.stack)
	m.Update(linkedPRMsg{at: at, Reply: late.Of(spot, app.LinkedPRScreen{ChangeID: "chg_a", Number: 7})})
	if len(m.stack) != n || onTop[*linkedView](m) {
		t.Error("opened over another change")
	}
}
