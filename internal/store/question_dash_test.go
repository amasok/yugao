//go:build !windows

package store

import (
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// A question only thread on another person's pull request counts by its talk, and what an
// older yugao drafted on it counts nowhere: not on the dashboard nor among the drafts of the
// review to approve (openspec/changes/chrome-ask design.md 3.2).
func TestDashCountsQuestion(t *testing.T) {
	t.Parallel()
	c := gitDir(t, true)
	const asked, draft = "th_01J0000000000000000000000Q", "th_01J0000000000000000000000D"
	line := func(id string, question string) string {
		return `INSERT INTO threads (id, change_id, state, path, side, start_line, line, commit_oid, created_by, created_at, updated_at, origin, question)
  VALUES ('` + id + `','` + apC1 + `','open','a.go','RIGHT',3,3,'` + oid("a") + `','user:chrome','` + apAt + `','` + apAt + `','local',` + question + `)`
	}
	reply := func(id, th string) string {
		return `INSERT INTO gh_replies (id, change_id, thread_id, body, written_by, picked, state, created_at, updated_at)
  VALUES ('` + id + `','` + apC1 + `','` + th + `','b','user:tui',1,'draft','` + apAt + `','` + apAt + `')`
	}
	rawExec(t, c, theirsStmt(apC1, "42"), line(asked, "1"), line(draft, "0"), reply("rp_q", asked), reply("rp_d", draft),
		`INSERT INTO thread_plans (thread_id, change_id, body, written_by, version, state, created_at, updated_at)
  VALUES ('`+asked+`','`+apC1+`','p','agent:cli',1,'waiting','2026-12-02T00:00:00.000000000Z','2026-12-02T00:00:00.000000000Z')`,
		`INSERT INTO agent_messages (id, change_id, author, kind, body, thread_id, created_at) VALUES ('`+msgID(1)+`','`+apC1+
			`','user:chrome','say','なぜ?','`+asked+`','`+apAt+`')`)
	s := attackSummary(t, c)
	if len(s.TheirsOpen) != 1 {
		t.Fatalf("summary = %+v", s)
	}
	if ch := s.TheirsOpen[0]; ch.States.Waiting != 1 || ch.States.Unreplied != 0 || ch.Drafts != 1 || ch.Proposals != 0 {
		t.Errorf("states %+v, drafts %d, proposals %d", ch.States, ch.Drafts, ch.Proposals)
	}
	one := readCandidates(t, c)[apC1].Drafts
	rawExec(t, c, `DELETE FROM gh_replies WHERE id = 'rp_q'`)
	if alone := readCandidates(t, c)[apC1].Drafts; one != alone || one == (review.ReviewDrafts{}) {
		t.Errorf("drafts of the review %+v, without the question's %+v", one, alone)
	}
}
