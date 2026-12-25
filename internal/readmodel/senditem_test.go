package readmodel

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/termsafe"
)

// The JSON of a draft on the confirmation screens: the names, their order and what is left
// out when empty (they differ between the two types).
func TestSendItemJSON(t *testing.T) {
	line := ReviewItem{ThreadID: "th", ReplyID: "rp", Label: "a.go:1", Path: "a.go", Side: "RIGHT", StartLine: 1, Line: 2,
		WrittenBy: "agent:cli", AuthorKind: "agent", Body: "<b>", Hidden: []termsafe.Text{"h"}, CanSend: true, Why: "w", Selected: true,
		Memo: true, Proposal: true, Aside: true, Capped: true, Suggested: &WithdrawSuggestion{Reason: "r", At: time.Unix(1, 0)}, Unpicked: true}
	reply := RespondItem{ThreadID: "th", NodeID: "N", Kind: "reply_thread", Label: "a.go:1", ReplyID: "rp",
		WrittenBy: "agent:cli", AuthorKind: "agent", Body: "<b>", Hidden: []termsafe.Text{"h"}, CanSend: true, Why: "w", Selected: true,
		CanResolve: true, Resolve: true, Mine: true, Memo: true, Proposal: true, Aside: true}
	for name, tc := range map[string]struct {
		v    any
		want string
	}{
		"a line": {line, `{"thread_id":"th","reply_id":"rp","label":"a.go:1","path":"a.go","side":"RIGHT","start_line":1,"line":2,` +
			`"written_by":"agent:cli","author_kind":"agent","body":"\u003cb\u003e","hidden":["h"],"can_send":true,"why":"w",` +
			`"selected":true,"memo":true,"proposal":true}`},
		"an empty line": {&ReviewItem{}, `{"thread_id":"","reply_id":"","label":"","written_by":"","author_kind":"","body":"",` +
			`"can_send":false,"selected":false}`},
		"a reply": {reply, `{"thread_id":"th","node_id":"N","kind":"reply_thread","label":"a.go:1","reply_id":"rp",` +
			`"written_by":"agent:cli","author_kind":"agent","body":"\u003cb\u003e","hidden":["h"],"can_send":true,"why":"w",` +
			`"selected":true,"can_resolve":true,"resolve":true,"mine":true,"memo":true,"proposal":true}`},
		"an empty reply": {[]RespondItem{{}}, `[{"thread_id":"","kind":"","label":"","can_send":false,"selected":false,` +
			`"can_resolve":false,"resolve":false,"mine":false}]`},
	} {
		b, err := json.Marshal(tc.v)
		if err != nil || string(b) != tc.want {
			t.Errorf("%s: %v\ngot  %s\nwant %s", name, err, b, tc.want)
		}
	}

	// Read back, it is the same but what the JSON never has (every field is set above, one
	// added later too: left out of the JSON, it would not come back).
	for _, v := range []any{line, reply} {
		rv := reflect.ValueOf(v)
		for _, f := range reflect.VisibleFields(rv.Type()) {
			if rv.FieldByIndex(f.Index).IsZero() {
				t.Errorf("%T.%s is not set in this test", v, f.Name)
			}
		}
	}
	var l ReviewItem
	var r RespondItem
	for in, out := range map[any]any{&line: &l, &reply: &r} {
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatal(err)
		}
	}
	line.Capped, line.Suggested, line.Unpicked, line.Aside, reply.Aside = false, nil, false, false, false
	if !reflect.DeepEqual(l, line) || !reflect.DeepEqual(r, reply) {
		t.Errorf("read back: %+v\n%+v", l, r)
	}
}
