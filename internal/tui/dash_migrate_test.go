package tui

import (
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/tui/late"
)

// enter on a dashboard's row of a store to migrate: once migrated, the view stays on the
// dashboard (as from screen 2's state row), not going into the repository's list.
func TestDashMigrateStaysOnDashboard(t *testing.T) {
	t.Parallel()
	c := stateDash(t, reposOpts())
	toDashRepo(t, c, "older")
	c.Update(keyMsg("enter")) // its store's read (Peek) is given below
	c.Update(migPeekMsg{name: "older", Reply: late.Of(c.ticket(), readmodel.CrossRepo{Name: "older", Status: readmodel.CrossOlder, ReadAt: reposNow})})
	if c.mig == nil {
		t.Fatalf("no confirmation of the migration (status %q)", c.status)
	}
	if c.mig.req == nil || !c.mig.req.stay || c.mig.req.name != "older" {
		t.Errorf("migration's request %+v, want staying on the dashboard", c.mig.req)
	}
}
