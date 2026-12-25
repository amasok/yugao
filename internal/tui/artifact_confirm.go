package tui

// The confirmation screen that puts one artifact on one's own pull request (#387,
// openspec/changes/archive/2026-12-25-pr-artifacts design-write.md 4 章): enter on a proposal of the
// artifacts' list opens it on what PrepareArtifact read on GitHub. y approves and sends, e
// edits the proposal (it becomes the user's), d shows the difference or the whole, m draws
// the body here, x discards the proposal. When it does not open it says every reason, the
// proposal's text under them. What is sent is shown raw at first (an HTML comment in sight),
// and y approves nothing before the last line was on show.

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// artConfirmView is the screen (a confirmScreen, confirm.go).
type artConfirmView struct {
	confirmBase
	pv   readmodel.ArtifactPreview
	mark string // the proposal's version shown
	// blocked: it did not open: why, a reason a line; moved: only as GitHub's artifact
	// changed after the proposal was made.
	blocked bool
	why     []string
	moved   bool

	full   bool // d: the whole body, not the difference
	pretty bool // m: the body drawn, on this screen alone
	seen   bool // the last line was on show
}

// artUnreadError is a screen GitHub could not be read for: why, and the proposal as the
// store has it, to be read all the same.
type artUnreadError struct {
	err   error
	draft readmodel.ArtifactDraft
}

func (e *artUnreadError) Error() string { return e.err.Error() }
func (e *artUnreadError) Unwrap() error { return e.err }

// prepareArtifact opens (or, old given, reads again) the screen of the proposal named name.
func (m *Model) prepareArtifact(name string, old *artConfirmView) tea.Cmd {
	if m.opt.Publish == nil {
		return nil
	}
	q := confirmAsk{name: name, prepare: func(ctx context.Context, m *Model, change string) (readmodel.Screen, error) {
		pv, err := m.opt.Publish.PrepareArtifact(ctx, me, change, name)
		var eb *app.ArtifactBlockedError
		switch {
		case err == nil:
			return pv, nil
		case errors.As(err, &eb), errors.Is(err, review.ErrNoArtifactDraft), errors.Is(err, context.Canceled):
			return nil, err
		}
		if d, derr := m.opt.Query.ArtifactDraft(ctx, me, change, name); derr == nil {
			return nil, &artUnreadError{err: err, draft: d}
		}
		return nil, err
	}}
	if old != nil {
		q.old = old
	}
	return m.askConfirm(readmodel.ScreenArtifact, q)
}

// artifactFlow is how the screen goes (confirm_flow.go).
func artifactFlow() *confirmFlow {
	return &confirmFlow{
		view: reflect.TypeFor[*artConfirmView](), reading: tArtConfReading, reloads: true,
		open: func(m *Model, msg confirmReadMsg, got confirmRead, _ confirmScreen) (confirmScreen, string, error) {
			var eb *app.ArtifactBlockedError
			var unread *artUnreadError
			v := &artConfirmView{}
			switch {
			case errors.As(got.err, &eb):
				v.pv, v.mark, v.blocked, v.why, v.moved = eb.Preview, eb.DraftMark, true, eb.Reasons, eb.Moved
			case errors.As(got.err, &unread):
				d := unread.draft
				v.pv = readmodel.ArtifactPreview{ChangeID: msg.id, Name: d.Name, Type: d.Type, Body: d.Body,
					ProposedBy: termsafe.TextOf(d.ProposedBy), Replaces: d.Replaces}
				v.mark, v.blocked, v.why = d.Mark, true, []string{i18n.Message(m.lang, unread.err)}
			case got.err != nil:
				return nil, "", got.err
			default:
				v.pv = got.screen.(readmodel.ArtifactPreview)
				if v.pv.Confirm == nil {
					return nil, "", app.ErrChanged // (it never read GitHub)
				}
				v.mark = v.pv.Confirm.DraftMark
			}
			v.name = v.pv.Name.String()
			return v, msg.note, nil
		},
		failed: func(m *Model, old confirmScreen, err error) tea.Cmd {
			if old != nil {
				m.drop(old)
			}
			m.setErr(err)
			return m.reload()
		},
		refuse: func(_ *Model, v confirmScreen) bool {
			av := v.(*artConfirmView)
			return av.blocked || !av.seen // (the screen says why)
		},
		approve: func(m *Model, v confirmScreen) func(context.Context) (readmodel.SyncResult, error) {
			pv, p := v.(*artConfirmView).pv, m.opt.Publish
			return func(ctx context.Context) (readmodel.SyncResult, error) {
				_, err := p.ApproveArtifact(ctx, me, pv)
				return readmodel.SyncResult{}, err
			}
		},
		ended: func(m *Model, v confirmScreen, msg confirmDoneMsg) tea.Cmd {
			if v != nil {
				m.drop(v)
			}
			switch {
			case errors.Is(msg.err, app.ErrChanged):
				m.setErr(errors.New(tArtConfChanged.In(m.lang)))
				return m.reload()
			case msg.err != nil:
				m.setErr(msg.err)
				return m.reload()
			}
			m.setStatus(tArtConfApproved.F(m.lang, oneLine(msg.name)))
			return tea.Batch(m.reload(), m.send())
		},
	}
}

func (v *artConfirmView) screenOf() (string, string) {
	return v.pv.ChangeID, readmodel.ScreenArtifact
}

// (artifact_pr waits in no group: nothing is taken of it.)
func (v *artConfirmView) chosen() (choice, bool) { return choice{}, false }

// diffed reports whether the body is shown as its difference from GitHub's.
func (v *artConfirmView) diffed() bool {
	return v.pv.Confirm != nil && v.pv.Confirm.Before != nil && !v.full
}

func (v *artConfirmView) showsMD(*Model) bool { return v.pretty && !v.diffed() }

func (v *artConfirmView) title(m *Model) string {
	t := tArtConfTitle
	switch {
	case v.blocked:
		t = tArtConfTitleBlocked
	case v.pv.Confirm.Reapprove:
		t = tArtConfTitleAgain
	}
	return t.In(m.lang) + " " + gl().Rule + " " + m.prWords()
}

func (v *artConfirmView) place() artConfirmPlace {
	return artConfirmPlace{open: !v.blocked, diff: !v.blocked && v.pv.Confirm.Before != nil, md: !v.diffed()}
}

func (v *artConfirmView) keys(m *Model) string { return artConfirmKeys.foot(m.lang, v.place()) }
func (*artConfirmView) help(m *Model) []string { return artConfirmKeys.help(m.lang) }
func (v *artConfirmView) under(m *Model, w, room int) []string {
	ls := v.all(m, w)
	return ls[:min(len(ls), max(room, 0))]
}

func (v *artConfirmView) lines(m *Model, w, room int) []string {
	ls := v.all(m, w)
	out := scrolled(ls, &v.off, room)
	if len(out) <= room {
		v.seen = true
	}
	return out
}

// all are the screen's lines, unscrolled. The notes that decide (who changed it last, an
// approval before) stand above the body, which may be long.
func (v *artConfirmView) all(m *Model, w int) []string {
	pv, cf, l := v.pv, v.pv.Confirm, m.lang
	label := func(k i18n.Text, s string) []string { return artLabel(k.In(l), s, w) }
	var out []string
	warn := func(s string) { out = append(out, warnLines(hang(" ⚠ "+s, w))...) }
	if v.blocked {
		for _, s := range v.why {
			warn(termsafe.String(s))
		}
		if v.moved {
			out = append(out, hang(tArtConfMovedHow.In(l), w)...)
		}
		out = append(out, "")
	}
	by := tArtDraftBy.F(l, oneLine(pv.ProposedBy))
	if !pv.ProposedAt.IsZero() {
		by += " (" + pv.ProposedAt.Local().Format("01-02 15:04") + ")"
	}
	if cf != nil {
		by += "   " + tArtConfReadAt.F(l, cf.ReadAt.Local().Format("15:04:05"))
	}
	out = append(out, hang(" "+by, w)...)
	if cf != nil {
		out = append(out, cut(" viewer: "+oneLine(cf.Viewer), w))
		for _, s := range cf.Earlier {
			warn(oneLine(s))
		}
	}
	out = append(out, "")
	out = append(out, label(tArtConfName, oneLine(pv.Name))...)
	out = append(out, label(tArtConfType, artType(l, pv.Type))...)
	if cf != nil {
		out = append(out, label(tArtConfDoes, v.does(l))...)
		out = append(out, label(tArtConfCommit, tArtConfBinds.F(l, shortOID(cf.CommitOID)))...)
		if b := cf.Before; b != nil && !b.Mine {
			warn(tArtConfOthers.F(l, gl().Other, oneLine(b.By)))
		}
	}
	out = append(out, "")
	if v.diffed() {
		out = append(out, rule(tArtConfDiff.F(l, cf.Added, cf.Removed), w))
		out = append(out, editDiffLines(cf.Diff, w)...)
	} else {
		body := pv.Body.String()
		out = append(out, rule(tArtConfBody.F(l, artBytes(len(body)), strings.Count(strings.TrimSuffix(body, "\n"), "\n")+1), w))
		out = append(out, mdLinesWhole(m, pv.Body, "   ", w, !v.pretty)...)
	}
	if cf != nil {
		out = append(out, "")
		for _, n := range []i18n.Text{tArtConfPublic, tArtConfHead} {
			out = append(out, hang(n.In(l), w)...)
		}
	}
	return out
}

// does is what sending it does on GitHub.
func (v *artConfirmView) does(l i18n.Lang) string {
	b := v.pv.Confirm.Before
	if b == nil {
		return tArtConfNew.In(l)
	}
	who := gl().New + " " + tRoleYou.In(l)
	if !b.Mine {
		who = gl().Other + " github:" + oneLine(b.By)
	}
	at := tArtConfNoTime.In(l)
	if !b.UpdatedAt.IsZero() {
		at = b.UpdatedAt.Local().Format("01-02 15:04")
	}
	commit := tArtUnbound.In(l)
	switch {
	case b.CommitOID == "":
	case b.CommitOID == v.pv.Confirm.CommitOID:
		commit = tArtOnHead.In(l)
	default:
		commit = tArtOldCommit.F(l, shortOID(b.CommitOID))
	}
	return tArtConfReplaces.F(l, b.Number, at, who, commit)
}

// artLabel is a line of the screen's head: k in its column, s after it, wrapped under itself.
func artLabel(k, s string, w int) []string {
	const kw = 9
	pad := strings.Repeat(" ", kw+2)
	lines := wrap(s, "", max(w-len(pad), 10))
	for i := range lines {
		if i == 0 {
			lines[i] = cut(" "+fit(k, kw)+" "+lines[i], w)
			continue
		}
		lines[i] = pad + strings.TrimLeft(lines[i], " ")
	}
	return lines
}

func (v *artConfirmView) key(m *Model, s string) tea.Cmd {
	if v.busy {
		return nil
	}
	switch s {
	case "esc", "q":
		m.pop()
		return nil
	case "j", "down":
		v.off++
		return nil
	case "k", "up":
		v.off = max(v.off-1, 0)
		return nil
	case "ctrl+d", "ctrl+u", "ctrl+f", "ctrl+b":
		v.off = max(v.off+pageStep(m.room(v.keys(m)), s), 0)
		return nil
	case "home":
		v.off = 0
		return nil
	case "G", "end":
		v.off = 1 << 30
		return nil
	}
	if m.confirmHeld(s, "y", "x") {
		return nil // (late_screen.go)
	}
	if v.rereading() && (s == "e" || s == "x") {
		m.setStatus(tReadingAgain.In(m.lang))
		return nil
	}
	switch s {
	case "d":
		if v.pv.Confirm == nil || v.pv.Confirm.Before == nil {
			m.setStatus(tArtConfNoDiff.In(m.lang))
			return nil
		}
		v.full, v.off = !v.full, 0
	case "m":
		if v.diffed() {
			m.setStatus(tArtConfDrawWhole.In(m.lang))
			return nil
		}
		v.pretty = !v.pretty
		m.setStatus(rawWord(m, !v.pretty))
	case "e":
		if v.moved {
			return m.rewriteArtifactDraft(v.name)
		}
		return m.editArtifactDraft(v.name)
	case "x":
		m.dropArtifactDraft(v.name, v.mark, v.approved(m))
	case "y":
		if !v.blocked && !v.seen {
			// Nothing is approved that was not on show: the first y goes to the end.
			v.off = 1 << 30
			m.setStatus(tArtConfUnseen.In(m.lang))
			return nil
		}
		return m.confirmYes(v)
	}
	return nil
}

// artConfirmOf is the confirmation screen of the proposal named name on the stack (nil:
// none).
func (m *Model) artConfirmOf(name string) *artConfirmView {
	if v := viewOf[*artConfirmView](m); v != nil && v.name == name {
		return v
	}
	return nil
}

// rewriteArtifactDraft is e on a proposal made before GitHub's artifact changed: GitHub's is
// copied first, so that the proposal saved is made on what is there now, then it is edited.
// Saved, the screen shows the difference from it.
func (m *Model) rewriteArtifactDraft(name string) tea.Cmd {
	if m.opt.Sync == nil {
		return m.editArtifactDraft(name)
	}
	id, s, edit := m.changeID, m.opt.Sync, m.editArtifactDraft(name)
	m.setStatus(tArtConfReading.In(m.lang))
	return func() tea.Msg {
		if _, err := s.SyncPR(m.ctx, me, id, app.SyncOptions{Force: true}); err != nil {
			return doneMsg{err: err}
		}
		return edit()
	}
}

// approved: an approval of the proposal is not finished. One that did not open says none
// (Confirm is nil), and the list under it does.
func (v *artConfirmView) approved(m *Model) bool {
	if v.pv.Confirm != nil && v.pv.Confirm.Reapprove {
		return true
	}
	list := viewOf[*artifactsView](m)
	return list != nil && slices.ContainsFunc(list.drafts, func(d readmodel.ArtifactDraft) bool { return d.Name.String() == v.name && d.Op != nil })
}

// dropArtifactDraft is x on the proposal named name (seen: its version shown; "": it is
// gone, and an approval is left): it and its approvals not finished are thrown away once
// the user says so. One that is another now is not (review.ErrArtifactDraftMoved).
func (m *Model) dropArtifactDraft(name, seen string, approved bool) {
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
			// The screens of the one thrown away close.
			if v := m.artConfirmOf(name); v != nil {
				m.drop(v)
			}
			if one := viewOf[*artifactView](m); one != nil && one.draft == name {
				m.drop(one)
			}
		})
	})
}

// retryArtifact is r on the proposal d of the list: a failed approval is sent again, one
// waiting (GitHub asked to wait) is sent now; one held is approved again on its screen.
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

var (
	_ confirmScreen = (*artConfirmView)(nil)
	_ mdView        = (*artConfirmView)(nil)
)
