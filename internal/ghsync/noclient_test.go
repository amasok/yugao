package ghsync

import (
	"context"
	"errors"
	"testing"
)

// There is no default client (gh auth token read from the process's environment): a Sender
// or Importer made without one fails instead (openspec/changes/archive/2026-12-14-test-env design.md 2 章).
func TestNoClientWithoutOption(t *testing.T) {
	if _, err := New(nil).gh(context.Background()); !errors.Is(err, errNoClient) {
		t.Errorf("Sender: %v, want errNoClient", err)
	}
	if err := NewImporter().Ready(context.Background()); !errors.Is(err, errNoClient) {
		t.Errorf("Importer: %v, want errNoClient", err)
	}
}
