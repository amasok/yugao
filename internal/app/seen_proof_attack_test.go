package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/readmodel"
)

// An item of the passkey's challenge is taken only when the page was given it: the only
// check of seeing for the approvals that queue nothing (align_base) or make no operation
// (link_pr).
func TestAttackNothingIsTakenOfWhatThePageWasNotGiven(t *testing.T) {
	t.Parallel()
	key := newSoftKey(t)
	for _, kind := range []string{readmodel.ScreenAlignBase, readmodel.ScreenLink, readmodel.ScreenMerge} {
		item := ChallengeItem{Change: "chg_1", Kind: kind, Fingerprint: strings.Repeat("a", 64)}
		for name, seen := range map[string]WebSeen{
			"nothing":            nil,
			"another repository": {"acme/other": {item}},
			"another kind":       {webTestScope: {{Change: item.Change, Kind: readmodel.ScreenPublish, Fingerprint: item.Fingerprint}}},
		} {
			proof := key.proofOf(t, seen, item)
			if _, _, err := proof.take(webTestScope, item.Change, kind); !errors.Is(err, ErrNotSeen) {
				t.Errorf("%s, %s: %v, want ErrNotSeen", kind, name, err)
			}
		}
		proof := key.proofOf(t, WebSeen{webTestScope: {item}}, item)
		if _, _, err := proof.take(webTestScope, item.Change, kind); err != nil {
			t.Errorf("%s given: %v", kind, err)
		}
	}
}
