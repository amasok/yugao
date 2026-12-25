package github

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// A 409 whose values are of another type names no request that can be taken over, and the
// merge is not known to be refused.
func TestAskMergeAttackTypes(t *testing.T) {
	t.Parallel()
	const uuid = `"0a1b2c3d-0000-4000-8000-0000000000aa"`
	same := `"uuid":` + uuid + `,"expected_head_sha":"` + asyncHead2 + `","merge_method":"squash","merge_action":"direct_merge"`
	for name, body := range map[string]string{
		"bypass as a string": `{"details":{` + same + `,"bypass_rules":"false"}}`,
		"bypass as a number": `{"details":{` + same + `,"bypass_rules":0}}`,
		"an id as a number":  `{"details":{"uuid":5,"merge_method":"squash"}}`,
		"details as a list":  `{"details":[{` + same + `}]}`,
		"details as words":   `{"details":"` + asyncHead2 + `"}`,
		"a list":             `[{` + same + `}]`,
		"two answers":        `{"details":{` + same + `}}{"details":{}}`,
	} {
		c, _, _, m := stackFake(t)
		m.NextAsk(fakegithub.StackFault{Status: http.StatusConflict, Body: body})
		_, err := c.AskMerge(context.Background(), ask2)
		var e *MergeInProgressError
		if errors.As(err, &e) && e.UUID != "" {
			t.Errorf("%s: taken over", name)
		}
		if e == nil && DeliveryOf(err) != Unknown {
			t.Errorf("%s: %v (%v)", name, err, DeliveryOf(err))
		}
	}
}

// An answer past the bound is not read, and the merge may be on its way.
func TestAskMergeAttackHugeAnswer(t *testing.T) {
	t.Parallel()
	c, _, _, m := stackFake(t)
	m.NextAsk(fakegithub.StackFault{Status: http.StatusAccepted, Body: `{"status":"pending","x":"` + strings.Repeat("a", MaxResponse) + `"}`})
	if _, err := c.AskMerge(context.Background(), ask2); !errors.Is(err, ErrTooLarge) || DeliveryOf(err) != Unknown {
		t.Errorf("%v", err)
	}
	if n := len(m.Asks()); n != 1 {
		t.Errorf("asked %d times", n)
	}
}
