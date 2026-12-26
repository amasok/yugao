package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The group on show is thrown away elsewhere (another TUI, the browser) while the change
// waits in another one too: read again with the old group's id, as the screen does, the
// other one comes, and its rows are not said to wait in another group.
func TestAttackSendTogetherShownGroupDiscardedElsewhere(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, _, _ := allSeenThree(t)
	gs := f.review.WithGroups(f.groups())
	var ids []string
	for _, kind := range []string{readmodel.ScreenRespond, readmodel.ScreenEdit} {
		out, err := gs.GroupApprovals(ctx, pubAgent, GroupInput{Items: []review.GroupItemIn{{Change: f.change, Kind: kind}}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, out.GroupID)
		f.clock.add(time.Second)
	}
	shown := f.sendTogether(t, f.change, "")
	if shown.Group == nil || shown.Group.ID != ids[1] {
		t.Fatalf("on show: %+v", shown.Group)
	}
	if err := f.groups().Discard(ctx, pubUser, ids[1], shown.Group.Rev); err != nil {
		t.Fatal(err)
	}
	got := f.sendTogether(t, f.change, ids[1])
	if got.Group == nil || got.Group.ID != ids[0] {
		t.Errorf("on show then: %+v, want %s", got.Group, ids[0])
	}
	for _, r := range got.Lists[0].Rows {
		if errors.Is(r.Why, ErrOtherGroup) {
			t.Errorf("row %s: %v", r.Key, r.Why)
		}
	}
}

// The same selection approved twice at once (two TUIs, a double key) is queued once.
func TestAttackSendTogetherTwiceAtOnce(t *testing.T) {
	t.Parallel()
	w, id, _ := asked2(t, "")
	sel := togetherSelection(w.sendTogether(t, id, ""))
	var wg sync.WaitGroup
	errs := make([]error, 2)
	start := make(chan struct{})
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, errs[i] = w.publish.ApproveAll(context.Background(), pubUser, sel)
		}()
	}
	close(start)
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		}
	}
	if ok != 1 {
		t.Errorf("approved %d times: %v", ok, errs)
	}
}
