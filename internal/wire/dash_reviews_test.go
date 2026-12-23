package wire

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
)

// The dashboard's reading of a store has the marks of the reviews, through the life of one:
// the agent's drafts (is:reviewed) while they wait, once taken, and gone once sent
// (openspec/changes/archive/2026-12-23-approval-marks design.md 3.1・7.1); the other readings of a store
// (yugao status, the planned branches) do not read them.
func TestPeekStoreReviews(t *testing.T) {
	t.Parallel()
	w, thread := drafted(t)
	id := w.reviewID(t)
	common := foundCommon(filepath.Join(w.repo.Dir, ".git"))
	read := func(when string) readmodel.ReviewMark {
		t.Helper()
		out, _, err := peekStoreWith(ctx, readmodel.CrossRepo{Name: "app"}, common, peekOpt{reviews: true})
		if err != nil || out.ReviewsFailed || out.ReviewsMore {
			t.Fatalf("%s: %+v, %v", when, out, err)
		}
		m, ok := out.Reviews[id]
		if !ok {
			t.Fatalf("%s: no marks: %+v", when, out.Reviews)
		}
		return m
	}
	want := func(when string, got readmodel.ReviewMark, event string, waiting, ready int, reviewed bool) {
		t.Helper()
		if got.Event != event || got.Waiting != waiting || got.Accepted != ready || got.Reviewed() != reviewed || !got.Listed || got.Mark != readmodel.MarkUser {
			t.Errorf("%s: %+v (reviewed %v)", when, got, got.Reviewed())
		}
	}
	want("drafted", read("drafted"), "", 1, 0, true)
	if out, err := peekStore(ctx, readmodel.CrossRepo{Name: "app"}, common); err != nil || out.Reviews != nil || out.ReviewsFailed {
		t.Errorf("peekStore read the reviews: %+v, %v", out.Reviews, err)
	}
	if _, err := w.s.Review.ProposeReview(ctx, agent, "", id, app.ProposeReviewInput{Event: review.EventApprove, Reason: "よい"}); err != nil {
		t.Fatal(err)
	}
	want("proposed", read("proposed"), review.EventApprove, 1, 0, true)
	if _, err := w.s.Review.AcceptSeen(ctx, user, thread, "名前が分かりにくい", 1); err != nil {
		t.Fatal(err)
	}
	want("taken", read("taken"), review.EventApprove, 0, 1, true)

	pv := w.prepareReview(t, id)
	pv.Lines[0].Selected, pv.Event = true, readmodel.ReviewComment
	if _, err := w.s.Publish.ApproveReview(ctx, user, pv); err != nil {
		t.Fatal(err)
	}
	if res := w.send(t); len(res.Reviewed) != 1 {
		t.Fatalf("send = %+v", res)
	}
	if m := read("sent"); m.Reviewed() || m.Event != "" || m.Waiting+m.Accepted != 0 {
		t.Errorf("sent: %+v", m)
	}
}

// The dashboard as opened reads the marks; the readings yugao status and the others make
// of a registration (registryPeeker without reviews) do not, nor the planned branches'.
func TestCrossReadsReviewsForTheDashboardOnly(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	id := w.reviewID(t)
	cs, err := OpenCrossHere(ctx, w.repo.Dir, w.s, WithEnv(tenv(t)), w.client())
	if err != nil {
		t.Fatal(err)
	}
	r := cs.Cross.Peek(ctx, cs.here.key)
	if m, ok := r.Reviews[id]; !ok || m.Waiting != 1 || m.Head != "fix" {
		t.Errorf("the dashboard: %+v (%s %s)", r.Reviews, r.Status, r.Reason)
	}
	p := registryPeeker{book: cs.book, clock: app.SystemClock{}, here: cs.here}
	if r, err := p.Peek(ctx, cs.here.key); err != nil || len(r.TheirsOpen) != 1 || r.Reviews != nil {
		t.Errorf("status: %+v, %v", r, err)
	}
	p.reviews = true
	if r, _, err := p.PeekHeads(ctx, cs.here.key, []string{"x"}); err != nil || len(r.TheirsOpen) != 1 || r.Reviews != nil {
		t.Errorf("the planned branches: %+v, %v", r, err)
	}
}

// Marks that cannot be read are said (ReviewsFailed), and the rest of the store is still
// shown.
func TestPeekStoreReviewsFailed(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	mustExec(t, w.rawDB(t), `ALTER TABLE review_proposals RENAME TO gone`)
	out, _, err := peekStoreWith(ctx, readmodel.CrossRepo{Name: "app"}, foundCommon(filepath.Join(w.repo.Dir, ".git")), peekOpt{reviews: true})
	if err != nil || !out.ReviewsFailed || len(out.Reviews) != 0 || len(out.TheirsOpen) != 1 {
		t.Errorf("failed %v, reviews %v, theirs %d, %v", out.ReviewsFailed, out.Reviews, len(out.TheirsOpen), err)
	}
}

// More changes than the list reads: the dashboard says so.
func TestPeekStoreReviewsMore(t *testing.T) {
	t.Parallel()
	w, _ := drafted(t)
	db := w.rawDB(t)
	id := w.reviewID(t)
	rows, err := db.Query(`SELECT name FROM pragma_table_info('changes')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var cols, vals []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, n)
		switch n {
		case "id":
			vals = append(vals, `printf('chg_01J00000000000000000%06d', i)`)
		case "number", "pr_number":
			vals = append(vals, "1000 + i")
		case "branch":
			vals = append(vals, `'b' || i`)
		default:
			vals = append(vals, n)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `WITH RECURSIVE k(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM k WHERE i <= 200)
  INSERT INTO changes (`+strings.Join(cols, ", ")+`) SELECT `+strings.Join(vals, ", ")+` FROM changes, k WHERE id = ?`, id)
	out, _, err := peekStoreWith(ctx, readmodel.CrossRepo{Name: "app"}, foundCommon(filepath.Join(w.repo.Dir, ".git")), peekOpt{reviews: true})
	if err != nil || out.ReviewsFailed || !out.ReviewsMore || len(out.Reviews) == 0 || len(out.Reviews) > review.MaxApprovalCandidates {
		t.Errorf("more %v, failed %v, %d marks, %v", out.ReviewsMore, out.ReviewsFailed, len(out.Reviews), err)
	}
}
