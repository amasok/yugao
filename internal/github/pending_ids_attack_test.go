package github

import (
	"encoding/json"
	"strings"
	"testing"
)

func idsOf(t *testing.T, comments string) []string {
	t.Helper()
	var n pendingNode
	if err := json.Unmarshal([]byte(`{"comments":`+comments+`}`), &n); err != nil {
		t.Fatal(err)
	}
	return pendingCommentIDs(&n)
}

func nodesJSON(n int) string {
	var s []string
	for i := 0; i < n; i++ {
		s = append(s, `{"id":"PRRC_`+strings.Repeat("a", 1)+itoa(i)+`"}`)
	}
	return "[" + strings.Join(s, ",") + "]"
}

func itoa(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}

// #43 の 3: attacks on what counts as "all comment ids were read".
func TestPendingCommentIDsAttack(t *testing.T) {
	if got := idsOf(t, `{"totalCount":100,"nodes":`+nodesJSON(100)+`}`); len(got) != 100 {
		t.Errorf("exactly 100: %d ids", len(got))
	}
	if got := idsOf(t, `{"totalCount":101,"nodes":`+nodesJSON(100)+`}`); got != nil {
		t.Errorf("101 comments, 100 read: %d ids, want nil", len(got))
	}
	if got := idsOf(t, `{"totalCount":1,"nodes":`+nodesJSON(2)+`}`); got != nil {
		t.Errorf("more nodes than the count: %v, want nil", got)
	}
	if got := idsOf(t, `{"totalCount":-1,"nodes":[]}`); got != nil {
		t.Errorf("negative count: %v", got)
	}
	if got := idsOf(t, `{"totalCount":2,"nodes":[{"id":"PRRC_1"},null]}`); got != nil {
		t.Errorf("a null among nodes: %v", got)
	}
	if got := idsOf(t, `{"totalCount":2,"nodes":[{"id":"PRRC_1"},{"id":""}]}`); got != nil {
		t.Errorf("an empty id: %v", got)
	}
	if got := idsOf(t, `{"totalCount":1,"nodes":[{"id":"PRRC_1\u001b[31m"}]}`); got != nil {
		t.Errorf("an id with an escape: %v", got)
	}
	if got := idsOf(t, `{"totalCount":1,"nodes":[{"id":"`+strings.Repeat("A", 5000)+`"}]}`); got != nil {
		t.Errorf("a huge id kept")
	}
	// totalCount 0 and nodes null: nothing there, and known (empty), not "unknown".
	if got := idsOf(t, `{"totalCount":0,"nodes":null}`); got == nil || len(got) != 0 {
		t.Errorf("zero comments, null nodes: %v", got)
	}
	// No nodes key but a count: not known.
	if got := idsOf(t, `{"totalCount":2}`); got != nil {
		t.Errorf("count without nodes: %v", got)
	}
}
