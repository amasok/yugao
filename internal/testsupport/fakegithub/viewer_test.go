package fakegithub

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func requestBody(pr string, users ...string) string {
	b, _ := json.Marshal(map[string]any{
		"query":     "mutation RequestReviews($p: ID!) { requestReviews(input: {}) { pullRequest { id } } }",
		"variables": map[string]any{"p": pr, "u": users, "t": []string{}},
	})
	return string(b)
}

// The author a review request drops is the pull request's, not "U_me" (#43): with
// SetViewer the viewer makes the pull request and is dropped by id, and "U_me" is asked; a
// pull request a test gave only the login of its author drops that login.
func TestRequestReviewsDropsTheAuthorNotMe(t *testing.T) {
	s := New(t)
	p := s.ServePulls("octo", "hello")
	p.AddUser("me")
	p.AddUser("other")
	p.AddUser("alice")
	p.SetViewer("U_other", "other")
	mine := p.Add(PR{Head: "a", Base: "main"})
	if mine.AuthorID != "U_other" {
		t.Fatalf("Add's author = %q, want the viewer U_other", mine.AuthorID)
	}
	theirs := p.Add(PR{Head: "b", Base: "main", AuthorLogin: "alice"})
	for _, tt := range []struct {
		pr   PR
		want []string
	}{
		{mine, []string{"me", "alice"}},
		{theirs, []string{"me", "other"}},
	} {
		if _, body := post(t, s, requestBody(tt.pr.ID, "U_me", "U_other", "U_alice")); strings.Contains(body, "errors") {
			t.Fatalf("request = %s", body)
		}
		if got := p.ReviewOf(tt.pr.Number).Requested; !slices.Equal(got, tt.want) {
			t.Errorf("PR %d (author %q %q) requested %v, want %v", tt.pr.Number, tt.pr.AuthorID, tt.pr.AuthorLogin, got, tt.want)
		}
	}
}
