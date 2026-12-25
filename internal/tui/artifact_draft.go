package tui

// What is done to a proposal of an artifact from its list, its own screen and the list of
// what to send (send.go), which approves it (openspec/changes/archive/2026-12-25-pr-artifacts
// design-write.md 4 章, openspec/changes/send-all design.md 2 章).

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// rewriteArtifactDraft is e on a proposal made before GitHub's artifact changed: GitHub's is
// copied first, so that the proposal saved is made on what is there now, then it is edited.
// Saved, the screen shows the difference from it.
func (m *Model) rewriteArtifactDraft(name string) tea.Cmd {
	if m.opt.Sync == nil {
		return m.editArtifactDraft(name)
	}
	id, s, edit := m.changeID, m.opt.Sync, m.editArtifactDraft(name)
	m.setStatus(tArtReading.In(m.lang))
	return func() tea.Msg {
		if _, err := s.SyncPR(m.ctx, me, id, app.SyncOptions{Force: true}); err != nil {
			return doneMsg{err: err}
		}
		return edit()
	}
}

// dropArtifactDraft is x on the proposal named name (seen: its version shown; "": it is
// gone, and an approval is left): it and its approvals not finished are thrown away once
// the user says so, then after is run (nil: nothing). One that is another now is not
// (review.ErrArtifactDraftMoved).
func (m *Model) dropArtifactDraft(name, seen string, approved bool, after func(*Model)) {
	l := m.lang
	id, p := m.changeID, m.opt.Publish
	if p == nil {
		return
	}
	q, done := tArtDropAsk, tArtDropped
	switch {
	case seen == "":
		q, done = tArtDropLeftAsk, tArtLeftDropped
	case approved:
		q = tArtDropBothAsk
	}
	m.ask(q.F(l, oneLine(name)), func() tea.Cmd {
		return m.write(done.F(l, oneLine(name)), func(ctx context.Context) error {
			return p.DiscardArtifact(ctx, me, app.ArtifactDrop{Change: id, Name: name, Seen: seen})
		}, func(m *Model) {
			// The screen of the one thrown away closes.
			if one := viewOf[*artifactView](m); one != nil && one.draft == name {
				m.drop(one)
			}
			if after != nil {
				after(m)
			}
		})
	})
}

// retryArtifact is r on the proposal d of the list: a failed approval is sent again, one
// waiting (GitHub asked to wait) is sent now; one held is approved again on the list of what
// to send.
func (m *Model) retryArtifact(d readmodel.ArtifactDraft) tea.Cmd {
	p, id, name := m.opt.Publish, m.changeID, d.Name.String()
	switch {
	case p == nil:
		return nil
	case d.Op == nil:
		m.setStatus(tArtRetryNone.In(m.lang))
		return nil
	case d.Op.State == "held":
		m.setStatus(tArtRetryHeld.In(m.lang))
		return nil
	case d.Op.State != "failed":
		m.setStatus(tSending.In(m.lang))
		return m.send()
	}
	again := tSendAgain.In(m.lang)
	return m.track(func() tea.Msg {
		if err := p.RetryArtifact(m.ctx, me, id, name); err != nil {
			return doneMsg{err: err}
		}
		return doneMsg{status: again, then: func(m *Model) tea.Cmd { return m.send() }}
	})
}

// artifactsStuck are the approvals of artifacts of the open change that are not finished:
// waiting (not sent, or being sent), and held or failed.
func (m *Model) artifactsStuck() (waiting, stuck int) {
	if m.ov == nil || m.ov.PR == nil || m.ov.PR.Artifacts == nil {
		return 0, 0
	}
	n := m.ov.PR.Artifacts
	return n.Waiting, n.Failed + n.Held
}

// artifactsDue reports whether what waits for the user on the open change is its artifacts
// alone: a proposal, or an approval held or failed, with nothing else to send. The entries
// that know a change by its id only (S on the dashboard's approvals, open_in_tui) open the
// artifacts' list then (design-write.md 4 章).
func (m *Model) artifactsDue() bool {
	ov := m.ov
	if ov == nil || ov.State != "published" || ov.PR == nil || ov.PR.Artifacts == nil || isTheirs(ov.BoardItem) {
		return false
	}
	_, stuck := m.artifactsStuck()
	if ov.PR.Artifacts.Drafts+stuck == 0 || m.unfinishedOutbox() || m.putInToSend() {
		return false
	}
	// (Commits not on GitHub are S's to push.)
	return ov.PR.GitHubHeadOID == "" || ov.PR.GitHubHeadOID == ov.HeadOID
}
