package webui

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/testsupport/await"
)

// design.md 1 章: the server stops once the store's version changed (another yugao
// migrated it), and not before.
func TestServerStopsWhenTheStoreVersionChanges(t *testing.T) {
	t.Parallel()
	var changed atomic.Bool
	var asked atomic.Int64
	f := newFixture(t, func(o *Options) {
		o.VersionPoll = 10 * time.Millisecond
		o.VersionChanged = func(context.Context) bool { asked.Add(1); return changed.Load() }
	})
	await.Until(t, "three looks at the version", func() bool {
		select {
		case <-f.srv.Done():
			t.Fatal("stopped while the version is the same")
		default:
		}
		return asked.Load() >= 3
	})
	changed.Store(true)
	select {
	case <-f.srv.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("did not stop once the version changed")
	}
}
