package webui

import (
	"context"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
)

// lateSuggestion is a Publisher whose screens, made again, have a suggestion to withdraw a
// draft that the page was not shown (#318), once made is set.
type lateSuggestion struct {
	Publisher
	made *atomic.Bool
}

func (p lateSuggestion) WebScreenAgain(ctx context.Context, by actor.Actor, change, kind string, picks app.WebPicks) (app.WebScreenIn, error) {
	in, err := p.Publisher.WebScreenAgain(ctx, by, change, kind, picks)
	if err != nil || !p.made.Load() {
		return in, err
	}
	in.Screen.Sends = slices.Clone(in.Screen.Sends)
	in.Screen.Sends[0].WithdrawSuggested = true
	return in, nil
}

// A suggestion made after the page was opened stops the approval at begin: the page has not
// shown it. (One made after begin is stopped by the approval itself: app's
// TestApproveSuggested.)
func TestSuggestedAfterThePage(t *testing.T) {
	t.Parallel()
	made := &atomic.Bool{}
	f := newFixture(t, func(o *Options) { o.Publish = lateSuggestion{o.Publish, made} })
	id := f.approvable(readmodel.ScreenPublish)
	made.Store(true)
	if code, b := f.begin(id); code != http.StatusOK || b.Session != "" || len(b.Excluded) != 1 || b.Excluded[0].Message != ja(msgChanged) {
		t.Fatalf("begin = %d %+v", code, b)
	}
	made.Store(false)
	if code, b := f.begin(f.approvable(readmodel.ScreenPublish)); code != http.StatusOK || b.Session == "" {
		t.Fatalf("begin with none = %d %+v", code, b)
	}
}
