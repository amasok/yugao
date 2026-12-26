package tui

import (
	"context"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/readmodel"
)

// lateHeads answers the heads of a change with its id as GitHub's.
type lateHeads struct {
	noAutoLink
	err  error
	read []string
}

func (s *lateHeads) HeadRelation(_ context.Context, id string) (app.HeadRelation, error) {
	s.read = append(s.read, id)
	return app.HeadRelation{Known: true, GitHubOID: id}, s.err
}

// The heads read for another change, or for another head of the same, are not shown: those
// of the change on show are read instead, once its overview is there.
func TestHeadsOfAnotherChangeAreDropped(t *testing.T) {
	t.Parallel()
	other := func(id, oid string) *readmodel.Overview {
		ov := &readmodel.Overview{ID: id, PR: &readmodel.PRState{GitHubHeadOID: "g1"}}
		ov.HeadOID = oid
		return ov
	}
	for _, tc := range []struct {
		name  string
		move  func(m *Model)
		taken bool
		again string // the change read again
	}{
		{"here", func(*Model) {}, true, ""},
		{"another change, not read yet", func(m *Model) { m.enter("chg_other") }, false, ""},
		{"another change", func(m *Model) { m.enter("chg_other"); m.ov = other("chg_other", "h1") }, false, "chg_other"},
		{"another head", func(m *Model) { m.ov = other("chg_x", "h2") }, false, "chg_x"},
	} {
		for _, fail := range []bool{false, true} {
			s := &lateHeads{}
			if fail {
				s.err = errors.New("offline")
			}
			m := lateReadModel(false)
			m.opt.Sync = s
			m.ov = other("chg_x", "h1")
			got := msgsOf(m.loadHead(false))
			if len(got) != 1 {
				t.Fatalf("%d messages", len(got))
			}
			tc.move(m)
			s.read = nil
			_, cmd := m.Update(got[0])
			if shown := m.gh.head != nil || m.gh.headErr != ""; shown != tc.taken {
				t.Errorf("%s, fail %v: shown %v (%+v, %q)", tc.name, fail, shown, m.gh.head, m.gh.headErr)
			}
			again := msgsOf(cmd)
			if want := tc.again != ""; (len(s.read) == 1) != want || want && s.read[0] != tc.again {
				t.Errorf("%s, fail %v: read again %v", tc.name, fail, s.read)
			}
			hand(m, again)
			if tc.again != "" && !fail && (m.gh.head == nil || m.gh.head.GitHubOID != tc.again) {
				t.Errorf("%s: then %+v", tc.name, m.gh.head)
			}
			if m.gh.headBusy != "" {
				t.Errorf("%s, fail %v: still being read", tc.name, fail)
			}
		}
	}
}
