package webui

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// design.md 1 章: the server stops once the store's version changed (another yugao
// migrated it), and not before.
func TestServerStopsWhenTheStoreVersionChanges(t *testing.T) {
	t.Parallel()
	var changed atomic.Bool
	f := newFixture(t, func(o *Options) {
		o.VersionPoll = 10 * time.Millisecond
		o.VersionChanged = func(context.Context) bool { return changed.Load() }
	})
	select {
	case <-f.srv.Done():
		t.Fatal("stopped while the version is the same")
	case <-time.After(100 * time.Millisecond):
	}
	changed.Store(true)
	select {
	case <-f.srv.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("did not stop once the version changed")
	}
}
