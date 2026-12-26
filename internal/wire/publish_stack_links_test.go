package wire

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// How the layers are joined right after they are sent (#413): as GitHub answered, on every
// layer, without one of them being opened.

// joints is how the layers seen from layer n are joined, from the top down, with the number
// of GitHub's stack.
func (f *layersFixture) joints(t *testing.T, n int) string {
	t.Helper()
	ov, err := f.s.Query.Overview(ctx, user, f.ids[n-1])
	if err != nil {
		t.Fatal(err)
	}
	if ov.Stack == nil {
		return "none"
	}
	var out []string
	for _, l := range ov.Stack.Layers {
		if l.Link != "" {
			out = append(out, l.Link)
		}
	}
	return fmt.Sprintf("%s %d", strings.Join(out, ","), ov.Stack.GitHub)
}

// recorded is the stack recorded on each change: number:position/size.
func (f *layersFixture) recorded(t *testing.T) string {
	t.Helper()
	var out []string
	for _, id := range f.ids {
		var number, position, size int
		if err := f.db(t).QueryRow(`SELECT stack_number, stack_position, stack_size FROM changes WHERE id = ?`, id).Scan(&number, &position, &size); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%d:%d/%d", number, position, size))
	}
	return strings.Join(out, " ")
}

func TestPublishLayersJoinedAtOnce(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	f.approveLayers(t, 3, nil)
	if res := f.send(t); res.InStack != 3 {
		t.Fatalf("send = %+v", res)
	}
	if got := f.recorded(t); got != "70:1/3 70:2/3 70:3/3" {
		t.Errorf("recorded %s", got)
	}
	for n := 1; n <= 3; n++ {
		if got := f.joints(t, n); got != "github,github 70" {
			t.Errorf("seen from layer %d: %s", n, got)
		}
	}
}

// Not made one, nothing says it is; the next send, which finds or makes it, does.
func TestPublishLayersJoinedOnlyAsAnswered(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		fault fakegithub.StackFault
		first string
	}{
		"refused":         {fakegithub.StackFault{Status: 422, Message: "Pull requests must form a stack"}, "0:0/0 0:0/0 0:0/0"},
		"not a stack":     {fakegithub.StackFault{Status: 200, Body: `{"number":7,"pull_requests":[]}`}, "0:0/0 0:0/0 0:0/0"},
		"the answer lost": {fakegithub.StackFault{Cut: true}, "70:1/2 70:2/2 0:0/0"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newLayers(t)
			f.approveLayers(t, 2, nil)
			f.hub.Next(tc.fault)
			f.send(t)
			if got := f.recorded(t); got != tc.first {
				t.Fatalf("recorded %s, want %s", got, tc.first)
			}
			if f.opOf(t, 2).State == "failed" {
				f.retry(t, 2)
			}
			f.send(t)
			if got := f.recorded(t); got != "70:1/2 70:2/2 0:0/0" {
				t.Errorf("sent again: recorded %s", got)
			}
		})
	}
}

// Stopped at a push, no layer is said to be in a stack: GitHub was not asked for one.
func TestPublishLayersJoinedAfterStopping(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	f.approveLayers(t, 3, nil)
	f.refusePush(t, "feat/z")
	f.send(t)
	if got := f.recorded(t); got != "0:0/0 0:0/0 0:0/0" {
		t.Errorf("recorded %s", got)
	}
	f.allowPush(t)
	f.retry(t, 3)
	f.send(t)
	if got := f.recorded(t); got != "70:1/3 70:2/3 70:3/3" {
		t.Errorf("sent again: recorded %s", got)
	}
}

// Added on top of a stack, the one that was its top has the new size too.
func TestPublishLayersJoinedToAStack(t *testing.T) {
	t.Parallel()
	f := layersOn(t, published(t))
	f.pulls.Add(fakegithub.PR{Number: 40, Head: "low", Base: "main", Title: "low"})
	f.pulls.SetStack(40, &fakegithub.Stack{Number: 9, Size: 2, Position: 1, Base: "main"})
	f.pulls.SetStack(1, &fakegithub.Stack{Number: 9, Size: 2, Position: 2, Base: "main"})
	f.approveLayers(t, 3, nil)
	if res := f.send(t); res.Stopped != "" {
		t.Fatalf("send = %+v", res)
	}
	if got := f.recorded(t); got != "9:2/4 9:3/4 9:4/4" {
		t.Errorf("recorded %s", got)
	}
}

// GitHub has only some of the layers in the stack: those are recorded, the others are not,
// and one recorded in it before no longer is.
func TestPublishLayersJoinedInPart(t *testing.T) {
	t.Parallel()
	f := newLayers(t)
	f.approveLayers(t, 3, nil)
	f.hub.OnAsk(func() {
		// (Another hand made it of the lower two, right before.)
		for i := 1; i <= 2; i++ {
			f.pulls.SetStack(i, &fakegithub.Stack{Number: 50, Size: 2, Position: i, Base: "main"})
		}
	})
	f.rewrite(t, `UPDATE changes SET stack_number = 50, stack_position = 3, stack_size = 3 WHERE id = ?`, f.ids[2])
	f.s = f.open(t)
	f.hub.Next(fakegithub.StackFault{Status: 200, Body: `{"number":50}`})
	f.send(t)
	if got := f.recorded(t); got != "50:1/2 50:2/2 0:0/0" {
		t.Errorf("recorded %s", got)
	}
	if o := f.opOf(t, 3); o.State == "done" {
		t.Errorf("done: %+v", o)
	}
}

// What a sync read later is not put back by an older answer.
func TestPublishLayersJoinedKeepsNewer(t *testing.T) {
	t.Parallel()
	f := layersOn(t, published(t))
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = f.repo.OID("feat/x") })
	if _, err := f.s.Sync.SyncPR(ctx, user, f.ids[0], app.SyncOptions{}); err != nil {
		t.Fatal(err)
	}
	f.rewrite(t, `UPDATE pr_snapshots SET read_at = ? WHERE change_id = ?`, time.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano), f.ids[0])
	f.s = f.open(t)
	f.approveLayers(t, 3, nil)
	f.send(t)
	if got := f.recorded(t); got != "0:0/0 70:2/3 70:3/3" {
		t.Errorf("recorded %s", got)
	}
}
