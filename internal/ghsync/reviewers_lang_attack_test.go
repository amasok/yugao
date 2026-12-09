package ghsync

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// Attacks on stage 3 of #46: the reasons a name cannot be asked are written in i18n.Default()
// when it was looked up, and the callers compare them with the same words.
func TestEnglishLookupReviewersReasons(t *testing.T) {
	i18n.SetDefault(i18n.En)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	s, f, p := senderWithServer(t)
	p.AddUser("alice")
	p.AddTeam("core")
	got := s.LookupReviewers(context.Background(), "octo", rns(t, "alice", "ghost", "octo/none", "other/team"))
	if !got[0].OK() {
		t.Errorf("alice = %+v", got[0])
	}
	if got[1].Why != review.WhyNoUser.In(i18n.En) {
		t.Errorf("ghost = %q", got[1].Why)
	}
	if !strings.HasPrefix(got[2].Why, review.WhyNoTeam.In(i18n.En)) {
		t.Errorf("none = %q", got[2].Why)
	}
	if got[3].Why != i18n.Message(i18n.En, review.ErrReviewerOrg) || got[3].Why != "not a team of this organization" {
		t.Errorf("other org = %q", got[3].Why)
	}
	for _, g := range got {
		if g.Why != "" && i18n.HasJapanese(g.Why) {
			t.Errorf("Japanese in %q", g.Why)
		}
	}

	// A lookup that fails as a whole says "cannot be confirmed" in English, the words the
	// caller compares with.
	f.Fail("ReviewerUsers", 502, "bad gateway")
	f.Fail("ReviewerTeams", 502, "bad gateway")
	got = s.LookupReviewers(context.Background(), "octo", rns(t, "alice", "octo/core"))
	for _, g := range got {
		if g.Why != review.WhyUnconfirmed.In(i18n.En) {
			t.Errorf("why = %q", g.Why)
		}
	}
}
