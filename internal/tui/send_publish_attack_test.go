package tui

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/i18n"
)

// The answer to the creation of the pull request is lost on the way: GitHub made it, and one
// y on the list makes no second one, here or when yugao sends again.
func TestToSendPublishAnswerLost(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.fake.CutAfter("createPullRequest", 1)
	r := start(t, f.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("P PR を出す")
	r.sendPR()
	r.waitFor("PR #1")
	if _, err := f.tui.Publish.Send(context.Background()); err != nil {
		t.Log(err)
	}
	if cs := f.pulls.Creates(); len(cs) != 1 {
		t.Errorf("creates = %+v", cs)
	}
	if got := f.remoteOID("feat/x"); got != f.repo.OID("feat/x") {
		t.Errorf("pushed %q", got)
	}
}

// A reading that fails while the list is open (the pull request closed, the change moved)
// leaves no y that sends the old contents.
func TestToSendFailedRereadHoldsY(t *testing.T) {
	t.Parallel()
	for name, scene := range map[string]sceneOf{"before": beforeScene, "theirs": theirsScene} {
		for _, err := range []error{app.ErrPRNotOpen, app.ErrChanged, app.ErrSeveralLayers} {
			m, f, clock := sceneOpened(t, 120, 34, i18n.Ja, scene, seenAll)
			f.err = err
			typ(m, "ctrl+r")
			clock.add(2 * time.Second)
			typ(m, "y")
			if got := f.called("approve"); len(got) != 0 {
				t.Errorf("%s, %v: approved %v", name, err, got)
			}
		}
	}
}

// One of the push and the pull request is never sent without the other, whatever the keys.
func TestToSendNeverHalfOfThePair(t *testing.T) {
	t.Parallel()
	for _, keys := range [][]string{{"-"}, {"-", "+"}, {"space"}, {"space", "space"}, {"D", "space"}, {"l", "-", "space"}} {
		for _, at := range []string{sendPushKey, sendPublishKey} {
			m, _, _ := sceneOpened(t, 120, 34, i18n.Ja, beforeScene, seenAll)
			v := sendTop(t, m)
			onSendRow(t, m, at)
			typ(m, keys...)
			if a, b := rowOn(v, sendPushKey).Picked, rowOn(v, sendPublishKey).Picked; a != b {
				t.Errorf("%s %v: push %v, publish %v", at, keys, a, b)
			}
		}
	}
}
