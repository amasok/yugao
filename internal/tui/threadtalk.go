package tui

// Writing on a thread where it is (openspec/changes/review-layout design-diff.md 4 章,
// design-thread.md 2 章, design-local.md 3・5 章): on a local thread of one's own change
// every word goes to the talk with the agent (r, and i the same); on a GitHub thread and on
// another person's pull request r is the reply to send and i the question to the agent,
// never sent. A thread the agent does not reach is shown to it only on the user's yes, and
// so are the drafts of the user's on a local thread: both asked before the input opens, so
// that nothing written is thrown away.

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

var (
	tConvAskThread = i18n.New("このスレッドのコメントを agent に見せて質問しますか (y/N)",
		"show this thread's comments to the agent and ask? (y/N)")
	tConvAskThreadHold = i18n.New("渡さない印を外して、このスレッドのコメントを agent に見せて質問しますか (y/N)",
		"take off the mark of not handing it, show this thread's comments to the agent and ask? (y/N)")
	tConvGiveFirst = i18n.NewN("このスレッドの下書き %d 件も agent に見せて書きますか (y/N)",
		"show this thread's %d draft to the agent too and write? (y/N)",
		"show this thread's %d drafts to the agent too and write? (y/N)")
	tConvTalkTitle = i18n.New("スレッド %s で agent と話す", "talk with the agent on thread %s")
	tConvAskTitle  = i18n.New("スレッド %s について agent に質問 (送りません)", "ask the agent about thread %s (not sent)")
	tThreadKeysOn  = i18n.New("スレッドの上で押します", "press it on a thread")
	tThreadNoOther = i18n.New("替える案はありません", "no other proposal to switch to")
	// The keys' line of a thread in the diff after review-layout's stage 3 (openspec
	// key-hints design-screens.md 1.4) and the thread screen's (1.7).
	tKeyTalk      = i18n.New("r 書く", "r write")
	tKeyAsk       = i18n.New("i 質問", "i ask")
	tKeyResolveX  = i18n.New("X 解決", "X resolve")
	tKeyReopenX   = i18n.New("X 開き直す", "X reopen")
	tKeyEditDraft = i18n.New("e 下書きを直す", "e edit draft")
)

// userDrafts is how many drafts of the user's th has (local comments not handed yet).
func userDrafts(th readmodel.Thread) int {
	n := 0
	for _, c := range th.Comments {
		if c.Draft && c.AuthorKind == "user" {
			n++
		}
	}
	return n
}

// writeOn opens what the user writes on th: ask is i (the question to the agent), else r.
func (m *Model) writeOn(th readmodel.Thread, ask bool) tea.Cmd {
	l := m.lang
	switch {
	case th.Talk != nil:
		// A local thread of one's own change: r and i write in its talk. Its drafts of
		// before are shown with the first word, on the user's yes (design-local.md 5 章).
		if n := userDrafts(th); n > 0 {
			m.ask(tConvGiveFirst.N(l, n, n), func() tea.Cmd { return m.openSayOn(th, true, false) })
			return nil
		}
		return m.openSayOn(th, false, false)
	case ask:
		if th.Reached {
			return m.openSayOn(th, false, true)
		}
		// Not handed to the agent: its comments are shown with the question, on the user's
		// yes (design-thread.md 2.3; a thread of outsiders' comments alone is refused then).
		q := tConvAskThread
		if g := th.GitHub; g != nil && g.Hold == string(review.HoldHold) {
			q = tConvAskThreadHold
		}
		m.ask(q.In(l), func() tea.Cmd { return m.openSayOn(th, true, true) })
		return nil
	}
	return m.replyTo(th)
}

// openSayOn opens the input of a word said on th (show: what it needs first is the user's
// yes), drawn under the thread's frames in the diff.
func (m *Model) openSayOn(th readmodel.Thread, show, ask bool) tea.Cmd {
	if m.ov == nil {
		return nil
	}
	title := tConvTalkTitle.F(m.lang, short(th.ID))
	if ask {
		title = tConvAskTitle.F(m.lang, short(th.ID))
	}
	return m.underThread(th.ID, m.openInput(inputState{kind: inSay, say: app.SayInput{Change: m.ov.ID, Thread: th.ID, Show: show},
		title: title, header: tConvSayHead.In(m.lang)}))
}

// threadProposal is th's proposal by the agent (the reply proposal; plans come with stage
// 6): waiting for the user, or accepted. false when it has none.
func threadProposal(th readmodel.Thread) (readmodel.DraftItem, bool) {
	r := th.Draft()
	if r == nil || r.Proposal == "" {
		return readmodel.DraftItem{}, false
	}
	return readmodel.DraftItem{Thread: th.ID, ReplyID: r.ID, Kind: "thread_reply", Body: r.Body, WrittenBy: r.WrittenBy,
		AuthorKind: r.AuthorKind, Proposal: r.Proposal, Picked: r.Picked, Memo: r.Memo, Version: r.Version}, true
}

// threadKey takes the keys of the thread at the diff's cursor (design-diff.md 4 章): r, i,
// a, e, x, tab, X. took is false for another key.
func (m *Model) threadKey(th readmodel.Thread, s string) (tea.Cmd, bool) {
	l := m.lang
	switch s {
	case "r":
		if !canReply(th) {
			m.setErr(review.ErrCannotReply)
			return nil, true
		}
		return m.underThread(th.ID, m.writeOn(th, false)), true
	case "i":
		return m.underThread(th.ID, m.writeOn(th, true)), true
	case "X":
		return m.resolveThread(th), true
	case "tab":
		// One proposal at most before plans (stage 6): nothing to switch to.
		m.setStatus(tThreadNoOther.In(l))
		return nil, true
	case "a", "e", "x":
		// a and e act on a proposal waiting to be accepted only: an accepted one is the
		// user's draft now, which a puts in the send and e edits (design-local.md 3 章).
		if p, ok := threadProposal(th); ok && (p.Proposal == "waiting" || s == "x") {
			return m.actOnProposal(s, p), true
		}
		switch {
		case s == "a" && th.GitHub != nil && th.Draft() != nil:
			// The user's own reply: put in the send or taken out (the response screen's a).
			if !canReply(th) {
				m.setErr(review.ErrCannotReply)
				return nil, true
			}
			r := th.Draft()
			on, id := !r.Picked, th.ID
			status := tRespPutIn.In(l)
			if !on {
				status = tRespTakenOut.In(l)
			}
			return m.write(status, func(ctx context.Context) error {
				_, err := m.opt.Review.PickReply(ctx, me, id, on)
				return err
			}, nil), true
		case s == "e":
			// No proposal: the user's own draft (the thread screen's e).
			if d := myDraft(th); d != nil {
				return m.underThread(th.ID, m.openInput(inputState{kind: inEdit, comment: d.ID, thread: th.ID,
					title: tThEditTitle.F(l, short(th.ID)), initial: d.Body.String()})), true
			}
			if th.Draft() != nil && canReply(th) {
				return m.underThread(th.ID, m.replyTo(th)), true
			}
			m.setStatus(tThNoDraftEdit.In(l))
			return nil, true
		}
		m.setStatus(tConvNoneHere.In(l))
		return nil, true
	}
	return nil, false
}

// underThread draws the input cmd opened (if it did) under thread id's frames in the diff
// (design-diff.md 4 章).
func (m *Model) underThread(id string, cmd tea.Cmd) tea.Cmd {
	if in := m.input; in != nil && onTop[*diffView](m) {
		in.thread = id
		if in.under == "" {
			in.under = in.title
		}
	}
	return cmd
}

// threadHints are the keys' line of an open thread at the diff's cursor (key-hints
// design-screens.md 1.4, after review-layout's stage 3).
func (m *Model) threadHints(th readmodel.Thread) []i18n.Text {
	local := th.Talk != nil
	write := tKeyReplyIt
	if local {
		write = tKeyTalk
	}
	var out []i18n.Text
	add := func(on bool, t ...i18n.Text) {
		if on {
			out = append(out, t...)
		}
	}
	reply := canReply(th)
	x := tKeyResolveX
	if local && th.State == "resolved" {
		x = tKeyReopenX
	}
	if p, ok := threadProposal(th); ok && p.Proposal == "waiting" {
		out = append(out, tKeyAccept, tKeyEditIt, tKeyDropProposal)
		add(!local, tKeyAsk)
		add(reply, write)
		add(local, x)
		return out
	}
	if !local && th.GitHub != nil && th.Draft() != nil {
		add(reply, tRespKeysPick, tKeyEditDraft, tKeyReplyIt)
		out = append(out, tKeyAsk)
		add(canResolve(th), x)
		return out
	}
	if local && userDrafts(th) > 0 {
		out = append(out, tKeyEditDraft, tKeyTalk)
		add(canResolve(th), x)
		return append(out, tKeyFold)
	}
	add(reply, write)
	add(!local, tKeyAsk)
	add(canResolve(th), x)
	return append(out, tKeyFold, tKeyReadAll)
}
