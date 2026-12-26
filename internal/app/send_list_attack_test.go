package app

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// Attacks on the list of what to send (#419): what was written again after the list was
// made, what was taken out, and the tabs' number against the list's rows.

// seenList is the list of f's change with every row recorded as seen.
func seenList(t *testing.T, f *sendFix) readmodel.SendList {
	t.Helper()
	for _, r := range f.sendList(t).Rows {
		f.sawRow(t, r)
	}
	return f.sendList(t)
}

// What was written again after the list was made does not reach GitHub by the y of that
// list: not the new text, nor the old one.
func TestSendListAttackWrittenAfterItOpened(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(t *testing.T, f *sendFix){
		"the title": func(t *testing.T, f *sendFix) { f.propose(t, pubAgent, ptr("another title"), nil) },
		"an artifact": func(t *testing.T, f *sendFix) {
			f.proposeArt(t, pubAgent, "plan", "# another plan")
		},
		"a new commit": func(t *testing.T, f *sendFix) { f.git.commit("feat/x", "one more", "") },
		"a hook":       func(t *testing.T, f *sendFix) { f.git.setRuns(aHook) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, _, _ := allThree(t)
			f.hub.edit(1, func(p *hubPR) { p.headOID = "" })
			sel := screensOf(seenList(t, f))
			change(t, f)
			if _, err := f.publish.ApproveAll(context.Background(), pubUser, sel); err == nil {
				t.Errorf("approved what is another by now")
			}
			f.send(t)
			if got := f.wroteAll(); got != "" {
				t.Errorf("writes = %s", got)
			}
		})
	}
}

// The title written on GitHub after the list was made is not written over by its y.
func TestSendListAttackGitHubTitleMoved(t *testing.T) {
	t.Parallel()
	f, _, _ := allThree(t)
	f.hub.edit(1, func(p *hubPR) { p.headOID = "" })
	sel := screensOf(seenList(t, f))
	f.hub.edit(1, func(p *hubPR) { p.title = "written on GitHub" })
	if _, err := f.publish.ApproveAll(context.Background(), pubUser, sel); err != nil {
		return // (nothing approved is as good)
	}
	f.send(t)
	if n := f.hub.wrote("UpdatePullRequest"); n != 0 || f.hub.byNumber(1).title != "written on GitHub" {
		t.Errorf("written over %d times (%s)", n, f.wroteAll())
	}
}

// Rows taken out of the list do not reach GitHub.
func TestSendListAttackTakenOut(t *testing.T) {
	t.Parallel()
	for _, out := range []readmodel.SendKind{readmodel.SendRowEdit, readmodel.SendRowArtifact} {
		t.Run(string(out), func(t *testing.T) {
			t.Parallel()
			f, _, _ := allThree(t)
			f.hub.edit(1, func(p *hubPR) { p.headOID = "" })
			l := seenList(t, f)
			for i := range l.Rows {
				if l.Rows[i].Kind == out {
					l.Rows[i].Picked, l.Rows[i].TakenOut = false, true
				}
			}
			if _, err := f.publish.ApproveAll(context.Background(), pubUser, screensOf(l)); err != nil {
				t.Fatalf("approve: %v", err)
			}
			f.send(t)
			kind := outbox.KindUpdatePR
			if out == readmodel.SendRowArtifact {
				kind = outbox.KindPutArtifact
			}
			for _, o := range f.sendList(t).Sending.Ops {
				if o.Asks == string(kind) {
					t.Errorf("an operation of the row taken out: %+v", o)
				}
			}
		})
	}
}

// The tabs' number, from the store alone, is not more than what the list counts: a number
// that stays with nothing behind it cannot be got rid of.
func TestSendListAttackTabsNumber(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, make := range map[string]func(t *testing.T) *sendFix{
		"a title as GitHub has it": func(t *testing.T) *sendFix {
			f := newSendFix(t)
			f.published(t)
			f.sendList(t)
			title := f.hub.byNumber(1).title
			f.propose(t, pubAgent, ptr(title), nil)
			return f
		},
		"a reviewer recommended who is asked already": func(t *testing.T) *sendFix {
			f := newSendFix(t)
			f.published(t)
			f.hub.knows("octocat")
			if _, err := f.review.ProposeReviewers(ctx, pubAgent, f.change, []string{"octocat"}); err != nil {
				t.Fatal(err)
			}
			l := f.sendList(t)
			if _, err := f.publish.ApproveAll(ctx, pubUser, screensOf(l)); err != nil {
				t.Fatalf("ask: %v", err)
			}
			f.send(t)
			return f
		},
		"an artifact proposed and nothing else": func(t *testing.T) *sendFix {
			f := newSendFix(t)
			f.published(t)
			f.sendList(t) // (the pull request's text is taken in)
			f.copyArts(t)
			f.proposeArt(t, pubAgent, "plan", "# plan")
			return f
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := make(t)
			l := f.sendList(t)
			ov, err := f.query.Overview(ctx, pubUser, f.change)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := ov.ToSend.Rows, l.Count().Rows; got > want {
				t.Errorf("the tabs say %d, the list counts %d (%s)", got, want, listRows(l))
			}
		})
	}
}

// The push taken out, a reply that links to its commits is not sent without it, however it
// is handed over.
func TestSendListAttackReplyWithoutItsPush(t *testing.T) {
	t.Parallel()
	f, _, _ := allThree(t)
	l := seenList(t, f)
	for i := range l.Rows {
		if l.Rows[i].Kind == readmodel.SendRowPush {
			l.Rows[i].Picked, l.Rows[i].TakenOut = false, true
		}
	}
	if r := rowOf(t, l, readmodel.SendRowReply); !r.NeedsPush {
		t.Fatalf("the reply = %+v", r)
	}
	f.markSeen(t, review.ArtifactItemName("plan"))
	if _, err := f.publish.ApproveAll(context.Background(), pubUser, screensOf(l)); err == nil {
		t.Error("approved a reply that links to commits GitHub does not get")
	}
	f.send(t)
	if got := f.wroteAll(); got != "" {
		t.Errorf("writes = %s", got)
	}
}
