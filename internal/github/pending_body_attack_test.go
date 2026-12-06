package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// #37: what the client sends and reads to match GitHub.

// capture serves answer to every request and keeps the request bodies.
func capture(t *testing.T, answer string) (*Client, *[]map[string]any) {
	t.Helper()
	var got []map[string]any
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		got = append(got, m)
		fmt.Fprint(w, answer)
	})
	return c, &got
}

const pendingAnswer = `{"data":{"addPullRequestReview":{"pullRequestReview":{"id":"PRR_x1","state":"PENDING"}}}}`

func TestAttackAddPendingReviewBodyOnlyWhenGiven(t *testing.T) {
	oid := strings.Repeat("a", 40)
	c, got := capture(t, pendingAnswer)
	if _, _, err := c.AddPendingReview(context.Background(), "PR_1", oid, ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.AddPendingReview(context.Background(), "PR_1", oid, "本文 <!-- yugao:op=abc -->"); err != nil {
		t.Fatal(err)
	}
	if len(*got) != 2 {
		t.Fatalf("requests = %d", len(*got))
	}
	q0, _ := (*got)[0]["query"].(string)
	v0, _ := (*got)[0]["variables"].(map[string]any)
	if strings.Contains(q0, "body:") || strings.Contains(q0, "$b") {
		t.Errorf("empty body sent a body: %s", q0)
	}
	if _, ok := v0["b"]; ok {
		t.Errorf("variables = %v", v0)
	}
	q1, _ := (*got)[1]["query"].(string)
	v1, _ := (*got)[1]["variables"].(map[string]any)
	if !strings.Contains(q1, "body: $b") || v1["b"] != "本文 <!-- yugao:op=abc -->" || v1["p"] != "PR_1" || v1["c"] != oid {
		t.Errorf("query %s vars %v", q1, v1)
	}
	if strings.Contains(q1, "updatePullRequestReview") || strings.Contains(q0, "updatePullRequestReview") {
		t.Error("updatePullRequestReview is sent")
	}
}

func TestAttackAddPendingReviewBadInput(t *testing.T) {
	oid := strings.Repeat("a", 40)
	c, got := capture(t, pendingAnswer)
	for name, body := range map[string]string{"too long": strings.Repeat("a", MaxBody+1), "bad utf8": "x\xffy"} {
		if _, _, err := c.AddPendingReview(context.Background(), "PR_1", oid, body); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if len(*got) != 0 {
		t.Errorf("sent %d requests", len(*got))
	}
}

func TestAttackAddThreadReplyReadsReviewState(t *testing.T) {
	for name, tc := range map[string]struct{ review, want string }{
		"pending":   {`{"state":"PENDING"}`, "PENDING"},
		"submitted": {`{"state":"COMMENTED"}`, ""},
		"null":      {`null`, ""},
		"absent":    {``, ""},
		"lowercase": {`{"state":"pending"}`, ""},
	} {
		extra := ""
		if tc.review != "" {
			extra = `,"pullRequestReview":` + tc.review
		}
		c, got := capture(t, `{"data":{"addPullRequestReviewThreadReply":{"comment":{"id":"PRRC_1","url":"https://github.com/o/n/pull/1#r1","createdAt":"2026-12-06T00:00:00Z"`+extra+`}}}}`)
		pc, err := c.AddThreadReply(context.Background(), "PRRT_1", "返事", "")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if pc.State != tc.want || pc.ID != "PRRC_1" || pc.Body != "返事" {
			t.Errorf("%s: %+v", name, pc)
		}
		q, _ := (*got)[0]["query"].(string)
		if !strings.Contains(q, "pullRequestReview { state }") {
			t.Errorf("%s: the query does not ask the review's state: %s", name, q)
		}
	}
}
