package ghsync

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// Attacks on stage 6 of #46: FoundReviewer.Kind is set with every Why, in both languages,
// and a name that may be asked has no kind.
func TestLookupReviewersKinds(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		i18n.SetDefault(l)
		t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
		s, _, p := senderWithServer(t)
		p.AddUser("alice")
		p.AddTeam("core")
		got := s.LookupReviewers(context.Background(), "octo", rns(t, "alice", "ghost", "octo/core", "octo/none"))
		want := []review.FoundKind{review.FoundOther, review.FoundNoUser, review.FoundOther, review.FoundNoTeam}
		for i, g := range got {
			if g.Kind != want[i] {
				t.Errorf("%v %d (%s): kind %v, want %v (why %q)", l, i, g.Name, g.Kind, want[i], g.Why)
			}
			if g.OK() != (g.Kind == review.FoundOther && g.Why == "") {
				t.Errorf("%v %d: OK %v kind %v why %q", l, i, g.OK(), g.Kind, g.Why)
			}
		}
	}
}

// A team of another organization cannot be asked: its row has a reason, so it has a kind
// (reviewers.go sets Why from review.ErrReviewerOrg.Error() and no Kind).
func TestLookupReviewersOtherOrgHasAKind(t *testing.T) {
	s, _, _ := senderWithServer(t)
	got := s.LookupReviewers(context.Background(), "octo", rns(t, "other/team"))
	if got[0].Why == "" || got[0].Kind == review.FoundOther {
		t.Errorf("other org's team: kind %v why %q", got[0].Kind, got[0].Why)
	}
}

// Failures as a whole, too many names and a missing token are all "unconfirmed".
func TestLookupReviewersKindsOfFailures(t *testing.T) {
	i18n.SetDefault(i18n.En)
	t.Cleanup(func() { i18n.SetDefault(i18n.Ja) })
	s, f, p := senderWithServer(t)
	p.AddUser("alice")
	p.AddTeam("core")
	f.Fail("ReviewerUsers", 502, "bad gateway")
	f.Fail("ReviewerTeams", 502, "bad gateway")
	for _, g := range s.LookupReviewers(context.Background(), "octo", rns(t, "alice", "octo/core")) {
		if g.Kind != review.FoundUnconfirmed || g.Why != review.WhyUnconfirmed.In(i18n.En) {
			t.Errorf("%s: kind %v why %q", g.Name, g.Kind, g.Why)
		}
	}
	var names []string
	for i := 0; i < 60; i++ {
		names = append(names, "u"+strings.Repeat("x", i%5)+string(rune('a'+i%26))+string(rune('a'+i/26)))
	}
	for _, g := range s.LookupReviewers(context.Background(), "octo", rns(t, names...)) {
		if g.Why != "" && g.Kind == review.FoundOther {
			t.Errorf("%s: why %q without a kind", g.Name, g.Why)
		}
	}
}
