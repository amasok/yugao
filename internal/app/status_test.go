package app

import (
	"context"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/store"
)

// The status's reading (openspec/changes/archive/2026-12-05-status-jsondesign.md 2・3 章).

func newStatusPeeker(repos map[string]readmodel.CrossRepo) *fakePeeker {
	return &fakePeeker{repos: repos, fail: map[string]error{}, block: map[string]chan struct{}{}, calls: map[string]int{}}
}

// Every registered repository in order, with the status's own words; one that cannot be
// read (busy) is its status row, the others read.
func TestStatusReadsInOrder(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	p := newStatusPeeker(map[string]readmodel.CrossRepo{
		"a": {Name: "a", Status: readmodel.CrossOK, Rows: []readmodel.CrossRow{{Mark: readmodel.MarkUser}}, ReadAt: now},
		"b": {Name: "b", Status: readmodel.CrossOlder, Version: 3, Reason: "enter で移して開けます"},
		"c": {Name: "c", Status: readmodel.CrossNewer, Reason: "x"},
	})
	p.fail["d"] = store.ErrBusy
	reg := Registration{Repos: []RegisteredRepo{{Name: "a"}, {Name: "b"}, {Name: "c"}, {Name: "d"}}}
	st, err := NewStatus(readmodel.StatusFolder, &fakeFolders{reg: reg}, p, newClock(now)).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Repos) != 4 || st.Repos[0].Name != "a" || st.Repos[3].Name != "d" {
		t.Fatalf("repos = %+v", st.Repos)
	}
	if st.Repos[1].Reason.String() != statusOlder() || st.Repos[2].Reason.String() != statusNewer() || st.Repos[3].Status != readmodel.CrossUnreadable {
		t.Errorf("repos = %+v", st.Repos)
	}
	if st.Totals.NeedsYou != 1 || st.Totals.ReposUnread != 3 || st.Note != "" || !st.ReadAt.Equal(now) {
		t.Errorf("status = %+v", st)
	}
}

// A store that does not come back (a FIFO) is "時間切れ" after peekMax; the others are
// read.
func TestStatusDoesNotWaitForAHungStore(t *testing.T) {
	p := newStatusPeeker(map[string]readmodel.CrossRepo{"a": {Name: "a", Status: readmodel.CrossOK}})
	hang := make(chan struct{})
	defer close(hang)
	p.block["fifo"] = hang
	s := NewStatus(readmodel.StatusFolder, &fakeFolders{reg: Registration{Repos: []RegisteredRepo{{Name: "fifo"}, {Name: "a"}}}}, p, SystemClock{})
	s.peekMax = 50 * time.Millisecond
	start := time.Now()
	st, err := s.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("waited %v", time.Since(start))
	}
	if st.Repos[0].Status != readmodel.CrossUnreadable || st.Repos[0].Reason.String() != statusTimeout() || st.Repos[1].Status != readmodel.CrossOK {
		t.Errorf("repos = %+v", st.Repos)
	}
}

// All of them are bounded too: what is not read by allMax is "時間切れ".
func TestStatusBoundsTheWhole(t *testing.T) {
	p := newStatusPeeker(nil)
	hang := make(chan struct{})
	defer close(hang)
	var reg Registration
	for _, n := range []string{"a", "b", "c", "d", "e", "f"} {
		p.block[n] = hang
		reg.Repos = append(reg.Repos, RegisteredRepo{Name: n})
	}
	s := NewStatus(readmodel.StatusFolder, &fakeFolders{reg: reg}, p, SystemClock{})
	s.allMax = 100 * time.Millisecond
	start := time.Now()
	st, _ := s.Read(context.Background())
	if time.Since(start) > 5*time.Second || len(st.Repos) != 6 {
		t.Fatalf("waited %v, repos %+v", time.Since(start), st.Repos)
	}
	for _, r := range st.Repos {
		if r.Status != readmodel.CrossUnreadable || r.Reason.String() != statusTimeout() || r.Rows == nil {
			t.Errorf("repo = %+v", r)
		}
	}
}

// A folder: nothing registered is a note; a registration that may not be used is its
// reason, and nothing is read.
func TestStatusNotes(t *testing.T) {
	t.Parallel()
	p := newStatusPeeker(map[string]readmodel.CrossRepo{"a": {Name: "a", Status: readmodel.CrossOK}})
	st, _ := NewStatus(readmodel.StatusFolder, &fakeFolders{}, p, SystemClock{}).Read(context.Background())
	if st.Note.String() != statusNoRepos() || len(st.Repos) != 0 {
		t.Errorf("status = %+v", st)
	}
	refused := Registration{Repos: []RegisteredRepo{{Name: "a"}}, Refused: "設定のフォルダが、開いたフォルダの中にあります"}
	st, _ = NewStatus(readmodel.StatusFolder, &fakeFolders{reg: refused}, p, SystemClock{}).Read(context.Background())
	if st.Note.String() != refused.Refused || len(st.Repos) != 0 || p.calls["a"] != 0 {
		t.Errorf("status = %+v, calls %v", st, p.calls)
	}
}
