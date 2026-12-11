package wire

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// More hooks and settings than the confirmation screen shows cannot be approved: the
// screen says so, and Approve refuses.
func TestAttackTooManyPushRuns(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	var b strings.Builder
	b.WriteString("[push]\n")
	for i := range readmodel.MaxPushRuns + 1 {
		fmt.Fprintf(&b, "\topt%d = x\n", i)
	}
	cfg, err := os.OpenFile(filepath.Join(f.repo.Dir, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.WriteString(b.String()); err != nil {
		t.Fatal(err)
	}
	cfg.Close()
	p := f.prepare(t)
	if p.MorePushRuns == 0 {
		t.Fatalf("more = %d", p.MorePushRuns)
	}
	if !strings.Contains(strings.Join(p.Warnings, "\n"), "出しきれません") {
		t.Errorf("warnings = %q", p.Warnings)
	}
	if _, err := f.s.Publish.Approve(ctx, user, approveInput(p)); !errors.Is(err, app.ErrTooManyPushRuns) {
		t.Errorf("Approve = %v", err)
	}
	f.send(t)
	f.noSend(t)
}
