package github

import (
	"context"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// A 202 is what was asked, taken: its id is enough, whatever else GitHub says or leaves out
// (only a 409 names a request that may be another's).
func TestAskMergeTakenWithTheIDOnly(t *testing.T) {
	t.Parallel()
	const uuid = "0a1b2c3d-0000-4000-8000-000000000009"
	for name, details := range map[string]string{
		"the id only":     `{"uuid":"` + uuid + `"}`,
		"another writing": `{"uuid":"` + uuid + `","merge_method":"SQUASH","merge_action":"default"}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, _, _, m := stackFake(t)
			m.NextAsk(fakegithub.StackFault{Status: 202, Body: `{"status":"pending","details":` + details + `}`})
			if got, err := c.AskMerge(context.Background(), ask2); err != nil || got.Status != MergePending || got.UUID != uuid {
				t.Errorf("%+v, %v", got, err)
			}
		})
	}
}
