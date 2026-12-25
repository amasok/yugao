package ghsync

import (
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
)

// The pending review is made on a commit GitHub has: the one the approval pushes, else
// GitHub's head when approved (the local head may not have been pushed, #419).
func TestRefOfRespondHead(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		push bool
		want string
	}{{"pushed", true, "local"}, {"not pushed", false, "github"}} {
		ref, ok := refOf(outbox.Op{Respond: &outbox.RespondPayload{HeadOID: "local", GitHubOID: "github", Push: c.push}})
		if !ok || ref.HeadOID != c.want {
			t.Errorf("%s: head = %q (%v), want %q", c.name, ref.HeadOID, ok, c.want)
		}
	}
}
