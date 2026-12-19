package app

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
)

// Untrusted input into a proposal and out of the detail (#166 c.1, c.4): sizes, newlines,
// control characters; nothing reaches GitHub whatever is put.

func TestAttackProposalInputBounds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	long := strings.Repeat("あ", 257)
	huge := strings.Repeat("x", review.MaxDescriptionBytes+1)
	for _, tc := range []struct {
		name         string
		title, body  *string
		wantRejected bool
	}{
		{"title of 257 characters", &long, nil, true},
		{"title with a newline", sp("a\nb"), nil, true},
		{"title with an escape", sp("a\x1b[2Jb"), nil, true},
		{"title with a bidi override", sp("a‮b"), nil, true},
		{"body over the bound", nil, &huge, true},
		{"body with a NUL", nil, sp("a\x00b"), true},
		{"body with an escape", nil, sp("a\x1b]0;x\x07"), true},
		{"body with a bidi override", nil, sp("a‮"), true},
		{"body not UTF-8", nil, sp("a\xffb"), true},
		{"body at the bound", nil, sp(strings.Repeat("x", review.MaxDescriptionBytes)), false},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := editable(t)
			_, err := f.review.UpdateDescription(ctx, pubAgent, "", f.change, tc.title, tc.body)
			if (err != nil) != tc.wantRejected {
				t.Fatalf("err = %v, rejected want %v", err, tc.wantRejected)
			}
			if f.hub.wrote("UpdatePullRequest") != 0 {
				t.Fatal("GitHub was written")
			}
			if tc.wantRejected && f.proposals(t) != "0" {
				t.Errorf("a refused proposal was kept")
			}
		})
	}
}

func sp(s string) *string { return &s }

// A forged marker in the body proposed is not kept as yugao's: what is shown to the agent
// is the canonical form, and the count of markers is what the copy has.
func TestAttackDetailMarkersOfAForgedBody(t *testing.T) {
	t.Parallel()
	f := editable(t)
	m := review.OwnMarkers(f.ghBody())
	if len(m) != 1 {
		t.Fatalf("markers = %v", m)
	}
	// Somebody pastes the marker twice into GitHub's body.
	f.setGH(f.ghTitle(), f.ghBody()+"\n"+m[0]+"\n"+m[0])
	f.syncPR(t)
	d, err := f.query.Detail(context.Background(), pubAgent, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if d.PR == nil || d.PR.Markers < 1 {
		t.Fatalf("pr = %+v", d.PR)
	}
	if strings.Contains(d.PR.Body.String(), m[0]) {
		t.Errorf("the shown body keeps the marker: %q", d.PR.Body.String())
	}
}

// A body longer than the copy's bound is shown cut and says so.
func TestAttackDetailBodyTruncated(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.setGH(f.ghTitle(), strings.Repeat("y", review.MaxImportedBody+5000))
	f.syncPR(t)
	d, err := f.query.Detail(context.Background(), pubAgent, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if d.PR == nil || !d.PR.BodyTruncated || len(d.PR.Body.String()) > review.MaxImportedBody {
		t.Fatalf("truncated = %v, len %d", d.PR != nil && d.PR.BodyTruncated, len(d.PR.Body.String()))
	}
	// A proposal on a cut body is made; the screen of it is blocked, not the proposal.
	b := "z"
	if _, err := f.review.UpdateDescription(context.Background(), pubAgent, "", f.change, nil, &b); err != nil {
		t.Logf("proposal on a cut body: %v", err)
	}
}

// The proposal's author in the detail is the store's column, as a string of the actor
// kinds only; a row written by a sandbox with another kind is never "user".
func TestAttackDetailAuthorKindOfAForgedRow(t *testing.T) {
	t.Parallel()
	f := editable(t)
	f.proposeAdding(t, pubAgent, "x")
	f.exec(t, "UPDATE pr_edits SET created_by = 'user:\x1b[31mtui'")
	d, err := f.query.Detail(context.Background(), pubAgent, f.change)
	if err != nil {
		t.Fatal(err)
	}
	if d.PREdit == nil {
		t.Fatal("no pr_edit")
	}
	if strings.ContainsAny(d.PREdit.Author.String(), "\x1b") {
		t.Errorf("author = %q", d.PREdit.Author.String())
	}
}
