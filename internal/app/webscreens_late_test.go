package app

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// lateScreens is three changes to publish, the first late readings of which GitHub does not
// answer in time.
func lateScreens(t *testing.T, late int) *sendFix {
	t.Helper()
	f := newSendFix(t)
	for _, h := range []string{"feat/y", "feat/z"} {
		f.git.setBranch(h, f.git.oid("main"))
		f.git.commit(h, h)
		if _, err := f.review.StartReview(context.Background(), pubAgent, StartInput{Head: h, Title: h, Body: "b"}); err != nil {
			t.Fatal(err)
		}
	}
	f.remote.setOnViewer(func() {
		f.remote.mu.Lock()
		defer f.remote.mu.Unlock()
		f.remote.viewerErr = nil
		if late--; late >= 0 {
			f.remote.viewerErr = context.DeadlineExceeded
		}
	})
	return f
}

// closedLate is how many of the screens do not open, each for want of time.
func closedLate(t *testing.T, set WebScreenSet) int {
	t.Helper()
	n := 0
	for _, s := range set.Screens {
		if s.Screen.Opens {
			continue
		}
		n++
		if len(s.Screen.WhyNot) != 1 || s.Screen.WhyNot[0].String() != tListTimedOut.In(i18n.Default()) || s.Preview != nil || s.Base != nil {
			t.Errorf("%s: %+v", s.Head, s)
		}
	}
	return n
}

// One screen GitHub does not answer in time does not open; the others do.
func TestWebScreensOneLate(t *testing.T) {
	t.Parallel()
	f := lateScreens(t, 1)
	set, err := f.publish.WebScreens(context.Background(), actor.UserWeb)
	if err != nil {
		t.Fatal(err)
	}
	if n := closedLate(t, set); len(set.Screens) != 3 || n != 1 {
		t.Errorf("%d of %d closed", n, len(set.Screens))
	}
}

// After one, the others have webRest in all, not each as long as it takes: past it (none
// here) GitHub is not asked.
func TestWebScreensLateDoNotAddUp(t *testing.T) {
	t.Parallel()
	f := lateScreens(t, 1)
	f.publish.webRest = 0
	set, err := f.publish.WebScreens(context.Background(), actor.UserWeb)
	if err != nil {
		t.Fatal(err)
	}
	if n := closedLate(t, set); len(set.Screens) != 3 || n != 3 || f.remote.called("Viewer") != 1 {
		t.Errorf("%d of %d closed, GitHub asked %d times", n, len(set.Screens), f.remote.called("Viewer"))
	}
}

// The same when GitHub was not reached, which may take as long: that screen says so.
func TestWebScreensOfflineDoNotAddUp(t *testing.T) {
	t.Parallel()
	f := lateScreens(t, 0)
	f.remote.setOnViewer(func() {
		f.remote.mu.Lock()
		defer f.remote.mu.Unlock()
		f.remote.viewerErr = outbox.ErrOffline
	})
	f.publish.webRest = 0
	set, err := f.publish.WebScreens(context.Background(), actor.UserWeb)
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Screens) != 3 || f.remote.called("Viewer") != 1 {
		t.Fatalf("%d screens, GitHub asked %d times", len(set.Screens), f.remote.called("Viewer"))
	}
	if w := set.Screens[0].Screen.WhyNot; len(w) != 1 || w[0].String() != i18n.Message(i18n.Default(), outbox.ErrOffline) {
		t.Errorf("why not = %q", w)
	}
	set.Screens = set.Screens[1:]
	if n := closedLate(t, set); n != 2 {
		t.Errorf("%d closed", n)
	}
}

// The caller's own end stops the list; one screen made again gives the error.
func TestWebScreensCallerEnds(t *testing.T) {
	t.Parallel()
	f := lateScreens(t, 1)
	if _, err := f.publish.WebScreenAgain(context.Background(), actor.UserWeb, f.change, readmodel.ScreenPublish, WebPicks{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("again = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f.remote.setOnViewer(func() {
		cancel()
		f.remote.mu.Lock()
		defer f.remote.mu.Unlock()
		f.remote.viewerErr = context.DeadlineExceeded
	})
	if set, err := f.publish.WebScreens(ctx, actor.UserWeb); err == nil || len(set.Screens) != 0 {
		t.Errorf("ended = %+v, %v", set, err)
	}
}
