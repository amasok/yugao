package tui

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// A repository registered in the view reads the others' pull requests again at once (#42):
// before, the view said there were none until the next automatic reading.
func TestCrossRegisteringReadsOthersAgain(t *testing.T) {
	t.Parallel()
	c := newCrossAll(context.Background(), CrossOptions{Poll: -1, Auto: time.Hour})
	t.Cleanup(c.Close)
	c.regOK = true
	empty := readmodel.Others{PRs: []readmodel.OtherPR{}}
	c.others = &empty

	api := app.Registration{Repos: []app.RegisteredRepo{{Name: "api", GitHub: "acme/api"}}}
	c.Update(regMsg{gen: c.gen, reg: api})
	if !c.othBusy {
		t.Fatal("registering a repository did not read the others' pull requests")
	}

	// The same registration read again (ctrl+r) reads nothing.
	c.othBusy = false
	c.Update(regMsg{gen: c.gen, reg: api})
	if c.othBusy {
		t.Fatal("the same registration read the others' pull requests again")
	}

	// Registered while a reading runs: read once more after it.
	c.othBusy = true
	both := app.Registration{Repos: append(append([]app.RegisteredRepo(nil), api.Repos...),
		app.RegisteredRepo{Name: "web", GitHub: "acme/web"})}
	c.Update(regMsg{gen: c.gen, reg: both})
	if !c.othAgain {
		t.Fatal("not marked to read again")
	}
	read := readmodel.Others{PRs: []readmodel.OtherPR{{Repo: "web", Number: 7}}}
	c.Update(othersMsg{gen: c.gen, others: read})
	if !c.othBusy || c.othAgain {
		t.Fatalf("after the running reading: busy %v, again %v", c.othBusy, c.othAgain)
	}
	// What the running reading read shows meanwhile (it may have read the new registration,
	// and the next reading is then refused).
	if c.others == nil || len(c.others.PRs) != 1 {
		t.Fatalf("others = %+v", c.others)
	}
}
