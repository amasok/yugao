package fakegithub

import (
	"encoding/json"
	"strings"
	"testing"
)

func submitBody(pr, event, body string, threads []any) string {
	b, _ := json.Marshal(map[string]any{
		"query":     "mutation SubmitReview($p: ID!) { addPullRequestReview(input: {}) { pullRequestReview { id } } }",
		"variables": map[string]any{"p": pr, "c": "", "e": event, "b": body, "t": threads},
	})
	return string(b)
}

// A comment or a request for changes with neither a body nor a line comment is refused, as
// GitHub does (#41); with only a body, and an approval alone, a review is made.
func TestSubmitReviewNeedsBodyOrLine(t *testing.T) {
	s := New(t)
	p := s.ServePulls("octo", "hello")
	pr := p.Add(PR{Number: 2, Head: "fix", Base: "main", AuthorID: "U_octocat", AuthorLogin: "octocat"})
	for _, ev := range []string{"COMMENT", "REQUEST_CHANGES"} {
		if _, body := post(t, s, submitBody(pr.ID, ev, " \n", nil)); !strings.Contains(body, "UNPROCESSABLE") {
			t.Errorf("%s empty = %s", ev, body)
		}
		if _, body := post(t, s, submitBody(pr.ID, ev, "全体として", nil)); strings.Contains(body, "errors") {
			t.Errorf("%s with a body = %s", ev, body)
		}
	}
	line := []any{map[string]any{"path": "b.go", "line": 1, "body": "x"}}
	if _, body := post(t, s, submitBody(pr.ID, "COMMENT", "", line)); strings.Contains(body, "errors") {
		t.Errorf("a line only = %s", body)
	}
	if _, body := post(t, s, submitBody(pr.ID, "APPROVE", "", nil)); strings.Contains(body, "errors") {
		t.Errorf("approve alone = %s", body)
	}
}
