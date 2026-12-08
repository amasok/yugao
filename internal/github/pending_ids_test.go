package github

import (
	"encoding/json"
	"slices"
	"testing"
)

// #43 の 3: a pending review's comment ids are kept only when all were read, each of a
// node id's form; otherwise nil (not known, not taken as missing).
func TestPendingCommentIDs(t *testing.T) {
	cases := []struct {
		name, js string
		want     []string
	}{
		{"all", `{"totalCount":2,"nodes":[{"id":"PRRC_1"},{"id":"PRRC_2"}]}`, []string{"PRRC_1", "PRRC_2"}},
		{"none", `{"totalCount":0,"nodes":[]}`, []string{}},
		{"some not read", `{"totalCount":3,"nodes":[{"id":"PRRC_1"},{"id":"PRRC_2"}]}`, nil},
		{"more than read", `{"totalCount":101,"nodes":[]}`, nil},
		{"bad id", `{"totalCount":1,"nodes":[{"id":"a b"}]}`, nil},
		{"null node", `{"totalCount":1,"nodes":[null]}`, nil},
	}
	for _, c := range cases {
		var n pendingNode
		if err := json.Unmarshal([]byte(`{"comments":`+c.js+`}`), &n); err != nil {
			t.Fatal(err)
		}
		got := pendingCommentIDs(&n)
		if (got == nil) != (c.want == nil) || !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if pendingCommentIDs(&pendingNode{}) != nil {
		t.Error("no comments field: not nil")
	}
}
