package tui

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// A fix's (@f) result in the dashboard's section 4 (openspec/changes/archive/2026-12-17-tui-redesign
// design-agent.md 4 章): its commit and worktree under its request, a (accept), x (throw
// away) and e (ask @f again).

const resReqF = "req_01J0000000000000000000000F"

// fixWrites records the fixes accepted and thrown away.
type fixWrites struct {
	*resWrites
	fmu   sync.Mutex
	fixes []string
	dirty bool
}

func (w *fixWrites) AcceptFix(_ context.Context, by actor.Actor, id string) (bool, error) {
	w.fmu.Lock()
	defer w.fmu.Unlock()
	w.fixes = append(w.fixes, "accept "+string(by)+" "+id)
	return w.dirty, nil
}

func (w *fixWrites) DiscardFix(_ context.Context, by actor.Actor, id string) error {
	w.fmu.Lock()
	defer w.fmu.Unlock()
	w.fixes = append(w.fixes, "discard "+string(by)+" "+id)
	return nil
}

func (w *fixWrites) FixNotIgnored(context.Context) bool { return false }

func (w *fixWrites) gotFixes() string {
	w.fmu.Lock()
	defer w.fmu.Unlock()
	return strings.Join(w.fixes, ";")
}

// hereFix is the TUI opened in api with its change c1 (#61) having a fix done, its commit
// checked (accepted when accepted).
func hereFix(t *testing.T, accepted bool) (*hereView, *fixWrites) {
	t.Helper()
	hv := newHere(t, true)
	c := hv.c
	c.width, c.height = 160, 40
	ch := &fakeChange{ov: readmodel.Overview{ID: "c1", Title: "題", Role: "mine", State: "published", PRNumber: 61}}
	ch.ov.Turn = "user"
	ch.ov.Threads = []readmodel.Thread{askGHThread("th_a", 42, "bob", "", false, "unreplied")}
	ch.reqs = []readmodel.Request{{ID: resReqF, ChangeID: "c1", PR: 61, Kind: "fix", State: "done",
		Worktree: termsafe.PathText("/w/api/.worktrees/yugao-fix-octo-api-61"), Branch: "yugao/fix-61",
		ResultOID: strings.Repeat("ab", 20), Accepted: accepted, ResultNote: termsafe.TextOf("テストは\x1b[31m通った")}}
	hv.q.changes = append(hv.q.changes, ch)
	wr := &fixWrites{resWrites: &resWrites{convWrites: &convWrites{}}}
	c.opt.Here.Options.Review = wr
	c.Update(peekMsg{gen: c.gen, name: hereKeyAPI, repo: readmodel.CrossRepo{Key: hereKeyAPI, Name: "api", Status: readmodel.CrossOK, ReadAt: reposNow,
		Rows: []readmodel.CrossRow{{Key: hereKeyAPI, Repo: "api", ChangeID: "c1", Title: "題", State: "published", PRNumber: 61,
			Updated: reposNow, Turn: "user"}},
		Requests: []readmodel.CrossRequest{{ID: resReqF, ChangeID: "c1", PR: 61, Title: "題", Kind: "fix", State: "done",
			Threads: 1, CreatedAt: reposNow.Add(-time.Minute), UpdatedAt: reposNow.Add(-time.Minute)}}}})
	press2(c, "4")
	return hv, wr
}

func TestDashFixResultShownAndActed(t *testing.T) {
	t.Parallel()
	hv, wr := hereFix(t, false)
	c := hv.c
	if got := strings.Join(rowKinds(c), "|"); got != "req F|  F f"+resReqF+" waiting" {
		t.Fatalf("rows = %s\n%s", got, crossScreen(c))
	}
	s := crossScreen(c)
	for _, w := range []string{"◆ 修正 api #61", "◆ 修正のコミット abababa ・ /w/api/.worktrees/yugao-fix-octo-api-61", "受け入れ待ち",
		"agent の申告「テストは[31m通った」"} { // (the escape's ESC dropped)
		if !strings.Contains(s, w) {
			t.Errorf("no %q:\n%s", w, s)
		}
	}
	if strings.Contains(s, "\x1b[31m") {
		t.Error("the agent's word drew an escape")
	}
	press2(c, "j", "a")
	if got := wr.gotFixes(); got != "accept user:tui "+resReqF {
		t.Errorf("a wrote %q (status %q)", got, c.status)
	}
	press2(c, "x")
	if got := wr.gotFixes(); !strings.HasSuffix(got, "discard user:tui "+resReqF) {
		t.Errorf("x wrote %q", got)
	}
}

func TestDashFixAcceptedOnce(t *testing.T) {
	t.Parallel()
	hv, wr := hereFix(t, true)
	c := hv.c
	if !strings.Contains(crossScreen(c), "受け入れた (送る前の確認で push)") {
		t.Errorf("screen:\n%s", crossScreen(c))
	}
	press2(c, "j", "a")
	if wr.gotFixes() != "" {
		t.Errorf("accepted twice: %q", wr.gotFixes())
	}
	// x still throws it away (its worktree goes).
	press2(c, "x")
	if got := wr.gotFixes(); got != "discard user:tui "+resReqF {
		t.Errorf("x wrote %q", got)
	}
}
