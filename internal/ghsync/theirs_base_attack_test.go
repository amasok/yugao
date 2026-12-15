package ghsync

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/github"
)

// #191 attack: a base tip that is not an oid is refused, even when baseRefOid is fine; only
// an empty tip falls back to baseRefOid.
func TestAttackTheirsBaseTipOfAnyOtherFormIsRefused(t *testing.T) {
	good := strings.Repeat("a", 40)
	for _, bad := range []string{"main", "--upload-pack=x", strings.Repeat("A", 40), strings.Repeat("a", 39),
		strings.Repeat("a", 41), strings.Repeat("g", 40), " " + good[1:], good + "\n", "\x1b[2J", good + "\x00"} {
		if tr, err := theirsOf(github.PRDetail{BaseRefOID: good, BaseHeadOID: bad}, "me"); err == nil {
			t.Errorf("tip %q accepted (base %s)", bad, tr.BaseOID)
		}
	}
	// A bad baseRefOid is refused when it is what is taken.
	if _, err := theirsOf(github.PRDetail{BaseRefOID: "main"}, "me"); err == nil {
		t.Error("a bad baseRefOid with no tip accepted")
	}
	// A bad baseRefOid is not looked at when the tip is good.
	if tr, err := theirsOf(github.PRDetail{BaseRefOID: "main", BaseHeadOID: good}, "me"); err != nil || tr.BaseOID != good {
		t.Errorf("good tip, bad baseRefOid: %v, %+v", err, tr)
	}
}
