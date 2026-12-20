package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// The writing screens in English (#46 stages 9 and 11, openspec/changes/archive/2026-12-20-i18n tasks 9.2 and
// 11.2): no Japanese at 80x24 and 120x40, and no line wider than the screen.

// enPubPV is a confirmation screen to publish a pull request of ASCII data, with what
// the screen tells apart: a task, a reviewer, an unreviewed commit, a hook that runs.
func enPubPV(id string) readmodel.PublishPreview {
	return readmodel.PublishPreview{ChangeID: id, Repo: "octo/hello", Viewer: "me", PushURL: "https://github.com/octo/hello.git",
		Base: "main", BaseOID: "2222222222", BaseRef: "origin/main", Head: "feat/x", HeadOID: "1111111111",
		Title: "Add x", Body: "The body", Unreviewed: 1, UnreviewedOf: "3333333333",
		Commits:  []readmodel.PublishCommit{{OID: "1111111111", Subject: "add x", Unreviewed: true}},
		TaskLink: "https://app.asana.com/0/1/2", BodyWithTask: "The body\n\nhttps://app.asana.com/0/1/2",
		Reviewers: []readmodel.PublishReviewer{{ID: "U_1", Name: "octocat", Source: readmodel.SourceAgent, Selected: true}},
		PushRuns:  []readmodel.PushRun{{Name: "pre-push", Kind: "hook", InRepo: true}}}
}

// enWriteModel is an English model at w x h on an open change of ASCII data.
func enWriteModel(w, h int, threads ...readmodel.Thread) *Model {
	m := enModel(w, h)
	m.changeID = "chg_x"
	m.ov = &readmodel.Overview{BoardItem: readmodel.BoardItem{ChangeSummary: readmodel.ChangeSummary{
		ID: "chg_x", Head: "feat/x", Base: "main", Title: "Add x", State: "open", Turn: "user"}}, Threads: threads}
	m.pushView(m.oview)
	return m
}

// enGHThread is a GitHub thread of ASCII data with the user's reply to send and a fix
// commit the approval names in it.
func enGHThread() readmodel.Thread {
	th := lineThread("th_ghfirst0001", "RIGHT", 3, 3, false, readmodel.Comment{ID: "cm_1", Author: "github:rev", AuthorKind: "github",
		Body: "please rename", GitHub: &readmodel.CommentGitHub{Kind: "review_comment", Insider: true}})
	th.Origin = string(review.OriginGitHub)
	th.GitHub = &readmodel.ThreadGitHub{Subject: "line", CanReply: true, CanResolve: true, Mine: true}
	th.ReplyDraft = &readmodel.ReplyDraft{ID: "rp_1", Body: "renamed", WrittenBy: "user:tui", AuthorKind: "user", Picked: true}
	th.FixCommits = []readmodel.FixCommit{{OID: "abcdef1234567890", Subject: "rename", Source: "trailer"}}
	return th
}

func TestEnglishWritingScreens(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	for _, sz := range [][2]int{{80, 24}, {120, 40}} {
		w, h := sz[0], sz[1]
		screens := map[string]view{
			"publish":                  &pubView{pv: enPubPV("chg_x")},
			"publish again":            &pubView{pv: func() readmodel.PublishPreview { p := enPubPV("chg_x"); p.Reapprove = true; return p }()},
			"merge":                    &mergeView{pv: mergePreview("chg_x")},
			"fast-forward":             &ffView{pv: ffPreview("chg_x")},
			"send the replies":         respSend(func() readmodel.RespondPreview { p := respPV("chg_x"); p.Replies[0].Body = "**fixed**"; return p }()),
			"send the review":          reviewSend(reviewPV()),
			"send the review, pending": reviewSend(func() readmodel.ReviewPreview { p := reviewPV(); p.SendMode = readmodel.SendPending; return p }()),
			"send an approval": reviewSend(func() readmodel.ReviewPreview {
				p := reviewPV()
				p.Event = readmodel.ReviewApprove
				return p
			}()),
			"send the replies, pending": respSend(func() readmodel.RespondPreview {
				p := respPV("chg_x")
				p.Replies[0].Body = "fixed"
				p.SendMode = readmodel.SendPending
				p.PendingReview = &readmodel.RespondPending{Comments: 2, CommitOID: "4444444444"}
				p.Push, p.GitHubOID = true, "0000000000"
				p.Commits = []readmodel.PublishCommit{{OID: "1111111111", Subject: "fix", Unreviewed: true}}
				return p
			}()),
		}
		for name, v := range screens {
			m := enWriteModel(w, h)
			m.pushView(v)
			englishScreen(t, name, m.render(), w, false)
		}

		// The response screen (the reply to send with its fix), and the consultation.
		m := enWriteModel(w, h, enGHThread())
		m.openThread("th_ghfirst0001")
		if _, ok := m.top().(*responseView); !ok {
			t.Fatalf("top = %#v", m.top())
		}
		englishScreen(t, "respond", m.render(), w, false)

		m = enWriteModel(w, h, enGHThread())
		a := &askView{change: "chg_x", ta: newTextarea()}
		a.fill(m)
		m.pushView(a)
		englishScreen(t, "ask the agent", m.render(), w, false)
	}
}

// The publish screen fits 80x24 in English with its keys whole (9.2).
func TestEnglishPublishFits(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	m := enWriteModel(80, 24)
	m.pushView(&pubView{pv: enPubPV("chg_x")})
	englishScreen(t, "publish", m.render(), 80, true)
}

// The reply's fix is named with the heading of the language it is approved in (11.2):
// outbox.ReplyBody puts "修正:" in Japanese and "Fixed in" in English.
func TestReplyFixHeadingFollowsTheLanguage(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		l         i18n.Lang
		want, not string
	}{{i18n.Ja, "修正: abcdef1", "Fixed in"}, {i18n.En, "Fixed in abcdef1", "修正:"}} {
		m := enWriteModel(100, 40, enGHThread())
		m.lang = c.l
		m.openThread("th_ghfirst0001")
		body := ansi.Strip(strings.Join(m.top().lines(m, 100, 200), "\n"))
		if !strings.Contains(body, c.want) || strings.Contains(body, c.not) {
			t.Errorf("%v: want %q, not %q:\n%s", c.l, c.want, c.not, body)
		}
		// The heading is the one the approval puts in the reply it sends.
		sent := outbox.ReplyBody(c.l, "renamed", "octo", "hello", 7, []string{"abcdef1234567890"})
		if !strings.Contains(sent, strings.TrimSuffix(c.want, " abcdef1")) {
			t.Errorf("%v: the reply sent says %q", c.l, sent)
		}
	}
}

// A and q are put at the end of the keys in order, not found in the words shown (11.1):
// keys that say "q back" before the end keep A at the end.
func TestAskKeyPutByValue(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		m := &Model{lang: l}
		body := "x  " + tKeyBack.In(l) + "  y"
		want := body + "  " + tConvAskKey.In(l) + "  " + tKeyBack.In(l)
		if got := m.askThenBack(body); got != want {
			t.Errorf("%v: %q, want %q", l, got, want)
		}
		d := diffModel([]readmodel.DiffFile{sampleFile()})
		d.lang = l
		if got := d.dview.keys(d); !strings.HasSuffix(got, "  "+tConvAskKey.In(l)+"  "+tKeyBack.In(l)) {
			t.Errorf("%v: diff keys %q", l, got)
		}
	}
}
