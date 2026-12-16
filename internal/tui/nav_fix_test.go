package tui

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// gh → enter on the diff of another change: the place restored is the one in the history
// (not one with no file while the diff is read), so the way ahead stays and L goes on.
func TestNavHistoryToAnotherChangesDiffKeepsTheWayAhead(t *testing.T) {
	t.Parallel()
	m, _ := navModel(t, twoChanges())
	typ(m, "enter", "d")
	first := m.changeID
	typ(m, "esc", "esc", "j", "enter") // the list, the other change
	if first == "" || m.changeID == "" || m.changeID == first {
		t.Fatalf("changes %q then %q", first, m.changeID)
	}
	n := len(m.nav.places)
	diff := -1
	for i, p := range m.nav.places {
		if p.kind == navDiff {
			diff = i
		}
	}
	if diff < 0 || diff == n-1 {
		t.Fatalf("no diff place before the last: %+v", m.nav.places)
	}
	typ(m, "g", "h")
	if !onTop[*historyView](m) {
		t.Fatalf("gh: top %T", m.top())
	}
	viewOf[*historyView](m).cur = diff
	typ(m, "enter")
	if !onTop[*diffView](m) || m.changeID != first {
		t.Fatalf("enter: top %T change %q", m.top(), m.changeID)
	}
	if got := len(m.nav.places); got != n || m.nav.pos != diff {
		t.Fatalf("places %d (want %d) pos %d (want %d): %+v", got, n, m.nav.pos, diff, m.nav.places)
	}
	typ(m, "L")
	if m.nav.pos != diff+1 || strings.Contains(m.status, "これより先") {
		t.Errorf("L: pos %d status %q", m.nav.pos, m.status)
	}
}

// originReads counts the reads of the code a thread was made on.
type originReads struct {
	*fakeQuery
	mu  sync.Mutex
	ids []string
}

func (o *originReads) OriginCode(_ context.Context, _ actor.Actor, id string) (readmodel.OriginCode, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ids = append(o.ids, id)
	return readmodel.OriginCode{}, nil
}

// A GitHub thread of another change gone back to reads what its screen shows once the
// change's overview is read (it is not known before).
func TestNavRestoredResponseReadsOnceTheOverviewIs(t *testing.T) {
	t.Parallel()
	q := twoChanges()
	o := &originReads{fakeQuery: q}
	m, _ := navModel(t, q)
	m.opt.Query = o
	typ(m, "enter")
	other := q.changes[0]
	if other.ov.ID == m.changeID {
		other = q.changes[1]
	}
	q.mu.Lock()
	other.ov.Threads = []readmodel.Thread{{ID: "th_gh", State: "open",
		GitHub: &readmodel.ThreadGitHub{Subject: "conversation", CanReply: true},
		Anchor: &readmodel.Anchor{Path: "a.go", Side: "RIGHT", Line: 1, CommitOID: "abc"}}}
	q.mu.Unlock()
	navPump(m, m.restore(navPlace{kind: navThread, change: other.ov.ID, thread: "th_gh", github: true}))
	rv := viewOf[*responseView](m)
	if rv == nil || m.changeID != other.ov.ID {
		t.Fatalf("top %T change %q", m.top(), m.changeID)
	}
	o.mu.Lock()
	ids := append([]string(nil), o.ids...)
	o.mu.Unlock()
	if rv.waitOv || len(ids) != 1 || ids[0] != "th_gh" {
		t.Errorf("waitOv %v, origin reads %v", rv.waitOv, ids)
	}
}

// While a confirmation screen waits for what it approved, H, L and gh move nothing.
func TestMotionWaitsForAnApprovingScreen(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "enter", "d")
	fs := &ffView{busy: true}
	m.pushView(fs)
	for _, k := range []string{"H", "ctrl+o", "L"} {
		typ(m, k)
		if m.top() != view(fs) {
			t.Fatalf("%s: top %T", k, m.top())
		}
	}
	typ(m, "g", "h")
	if m.top() != view(fs) {
		t.Fatalf("gh: top %T", m.top())
	}
	fs.busy = false
	typ(m, "H")
	if m.top() == view(fs) {
		t.Errorf("H after it is done: still on the screen")
	}
}

// g then a key that makes no key of two: the second is a key of its own (? opens the help).
func TestMotionUnknownSecondKeyIsItsOwn(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "g", "?")
	if !m.help {
		t.Errorf("g ? did not open the help")
	}
}

// A first letter does not wait past a dialog: g, a dialog closed with a key, then h is no gh.
func TestMotionPrefixDoesNotOutliveADialog(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	typ(m, "g")
	m.help = true // a dialog came up under the first letter
	typ(m, "y", "h")
	if onTop[*historyView](m) {
		t.Errorf("h after the dialog opened the history")
	}
}

// ctrl+d/u/f/b page the overview, the thread list, a thread, the file list and the history.
func TestPagingKeysOnMoreScreens(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	m.height = 12
	typ(m, "enter")
	typ(m, "ctrl+d")
	if m.oview.off == 0 {
		t.Errorf("overview: ctrl+d did not scroll")
	}
	typ(m, "ctrl+u")
	if m.oview.off != 0 {
		t.Errorf("overview: ctrl+u off %d", m.oview.off)
	}
	for i := 0; i < 30; i++ {
		typ(m, "d", "esc")
	}
	typ(m, "g", "h")
	h := viewOf[*historyView](m)
	if h == nil {
		t.Fatalf("gh: top %T", m.top())
	}
	cur := h.cur
	typ(m, "ctrl+u")
	if h.cur >= cur-1 {
		t.Errorf("history: ctrl+u from %d to %d", cur, h.cur)
	}
	typ(m, "ctrl+f")
	if h.cur != min(cur-max(m.room(h.keys(m))/2, 1)+max(m.room(h.keys(m)), 1), len(m.nav.places)-1) {
		t.Errorf("history: ctrl+f to %d", h.cur)
	}
}

// The domain's words for linking name the old key: the TUI says B.
func TestLinkErrorsSayB(t *testing.T) {
	t.Parallel()
	q, _ := fakeFixture()
	m, _ := navModel(t, q)
	for _, err := range []error{review.ErrLinkUnverified, review.ErrLinkAwaiting, review.ErrLinkHeadLinked} {
		m.setErr(err)
		if !m.isErr || !strings.Contains(m.status, "B") || strings.Contains(m.status, " L ") {
			t.Errorf("%v: status %q", err, m.status)
		}
	}
}
