package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// `events --follow --reviews` with the stores' events and GitHub's lines at once (#197
// stage 3, tasks.md 3.6): the two writers share one writer, each line is written whole.
// Run with -race.

type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// memStore is one store's events, written while the command follows.
type memStore struct {
	mu     sync.Mutex
	events []review.Event
	max    int64
	dv     int64
}

func (m *memStore) add() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.max++
	m.dv++
	m.events = append(m.events, review.Event{Seq: m.max, At: time.Now(), Kind: review.EventThreadHanded, ChangeID: "c_x", By: review.EventByUser, Count: 2})
}

type memSrc struct{ m *memStore }

func (s memSrc) ReadEvents(_ context.Context, limit int, from func(app.EventMeta) int64) (app.EventBatch, error) {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	meta := app.EventMeta{Epoch: "0123456789ab", Max: s.m.max}
	if len(s.m.events) > 0 {
		meta.Oldest = s.m.events[0].Seq
	}
	after := from(meta)
	out := app.EventBatch{EventMeta: meta, Last: after}
	for _, e := range s.m.events {
		if e.Seq <= after {
			continue
		}
		if len(out.Events) == limit {
			out.More = true
			break
		}
		out.Events = append(out.Events, e)
		out.Last = e.Seq
	}
	return out, nil
}
func (s memSrc) DataVersion(context.Context) (int64, error) {
	s.m.mu.Lock()
	defer s.m.mu.Unlock()
	return s.m.dv, nil
}
func (memSrc) Replaced() bool { return false }
func (memSrc) Close() error   { return nil }

type memStoreSet struct{ m *memStore }

func (s memStoreSet) Load(context.Context) (app.EventStoreSet, error) {
	return app.EventStoreSet{Whole: true, Entries: []app.EventEntry{{Scope: "acme/api", Open: func(context.Context) (app.EventSource, error) {
		return memSrc{s.m}, nil
	}}}}, nil
}

type sysClock struct{}

func (sysClock) Now() time.Time { return time.Now() }

// readsOf answers the readings in turn (the last one again after).
type readsOf struct {
	mu    sync.Mutex
	n     int
	reads []readmodel.Others
}

func (r *readsOf) Queries(context.Context) (int, error) { return 3, nil }
func (r *readsOf) Read(context.Context) (readmodel.Others, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	o := r.reads[min(r.n, len(r.reads)-1)]
	r.n++
	return o, nil
}

func TestAttackEventsFollowReviewsMixedLinesStayWhole(t *testing.T) {
	// The command listens for signals: start the runtime's signal goroutine outside the
	// bubble (it cannot be started inside one).
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGPIPE)
	defer signal.Stop(sig)
	synctest.Test(t, func(t *testing.T) {
		now := time.Now()
		repos := map[string]bool{"acme/api": true}
		base := readmodel.Others{ReadAt: now, ReadRepos: repos}
		var prs []readmodel.OtherPR
		for i := 1; i <= 130; i++ {
			prs = append(prs, readmodel.OtherPR{Scope: "acme/api", Repo: "acme/api", Number: i, Title: "t\n\x1b[31mx", Author: "bob", Ask: "direct"})
		}
		next := readmodel.Others{ReadAt: now, ReadRepos: repos, PRs: prs}
		src := &readsOf{reads: []readmodel.Others{base, next}}
		watch := app.NewReviewsWatch(src, 5*time.Minute, sysClock{})

		store := &memStore{}
		ev := app.NewEvents(memStoreSet{store}, sysClock{})
		cmd := EventsCommandWithReviews(func(context.Context) (*app.Events, error) { return ev, nil },
			func(context.Context, time.Duration) (*app.ReviewsWatch, error) { return watch, nil })
		out, errOut := &lockedBuf{}, &lockedBuf{}
		cmd.SetOut(out)
		cmd.SetErr(errOut)
		cmd.SetArgs([]string{"--jsonl", "--follow", "--reviews"})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- cmd.ExecuteContext(ctx) }()

		// Events of the stores all along the watch's second reading (at 12 minutes).
		const events = 900
		for i := 0; i < events; i++ {
			time.Sleep(time.Second)
			store.add()
		}
		time.Sleep(3 * time.Second)
		synctest.Wait()
		cancel()
		<-done

		kinds := map[string]int{}
		for _, line := range strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n") {
			var l readmodel.EventLine
			if err := json.Unmarshal([]byte(line), &l); err != nil {
				t.Fatalf("a line is broken: %q: %v", line, err)
			}
			kinds[l.Kind]++
			if strings.ContainsAny(line, "\x1b\r") {
				t.Fatalf("a line has a control character: %q", line)
			}
		}
		if kinds["interval"] != 1 || kinds["review_requested"] != 100 || kinds["more"] != 1 {
			t.Errorf("GitHub's lines = %v", kinds)
		}
		if kinds["thread_handed"] != events {
			t.Errorf("the stores' lines = %v", kinds)
		}
	})
}
