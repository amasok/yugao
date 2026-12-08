package review

import "testing"

// #43 の 3: Holds says false only when the comments are known and the id is none of them.
func TestPendingReviewHolds(t *testing.T) {
	cases := []struct {
		name string
		p    PendingReview
		id   string
		want bool
	}{
		{"unknown comments", PendingReview{NodeID: "PRR_1"}, "PRRC_x", true},
		{"its own id (a review body)", PendingReview{NodeID: "PRR_1", CommentIDs: []string{}}, "PRR_1", true},
		{"a comment of it", PendingReview{NodeID: "PRR_1", CommentIDs: []string{"PRRC_a", "PRRC_b"}}, "PRRC_b", true},
		{"not among them", PendingReview{NodeID: "PRR_1", CommentIDs: []string{"PRRC_a"}}, "PRRC_z", false},
		{"known empty", PendingReview{NodeID: "PRR_1", CommentIDs: []string{}}, "PRRC_a", false},
		{"an empty id is not held", PendingReview{NodeID: "PRR_1", CommentIDs: []string{"PRRC_a"}}, "", false},
		{"case differs", PendingReview{NodeID: "PRR_1", CommentIDs: []string{"PRRC_a"}}, "prrc_a", false},
	}
	for _, c := range cases {
		if got := c.p.Holds(c.id); got != c.want {
			t.Errorf("%s: Holds(%q) = %v, want %v", c.name, c.id, got, c.want)
		}
	}
}
