package wire

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
)

// Attacks on stage 3 of #46: LookupReviewer takes "cannot be confirmed" as an error by
// comparing the row's Why with WhyUnconfirmed in i18n.Default(); that must hold in English
// and must not take the other reasons for it.
// The error is written in the language asked for (i18n.Message), not in the default: the
// test is parallel.
func TestEnglishLookupReviewerUnconfirmedIsAnError(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.prepare(t) // the screen is opened: only then is a typed name looked up
	f.fake.Fail("ReviewerUsers", 502, "bad gateway")
	_, err := f.s.Publish.LookupReviewer(ctx, user, f.change, "octocat")
	if err == nil {
		t.Fatal("an unconfirmed name was taken")
	}
	got := i18n.Message(i18n.En, err)
	if want := review.WhyUnconfirmed.In(i18n.En) + ": octocat"; got != want {
		t.Errorf("err = %q, want %q", got, want)
	}
	if i18n.HasJapanese(got) {
		t.Errorf("Japanese in %q", got)
	}
}

func TestJapaneseLookupReviewerUnconfirmedIsAnError(t *testing.T) {
	t.Parallel()
	f := newPubFixture(t)
	f.prepare(t) // the screen is opened: only then is a typed name looked up
	f.fake.Fail("ReviewerUsers", 502, "bad gateway")
	_, err := f.s.Publish.LookupReviewer(ctx, user, f.change, "octocat")
	if want := review.WhyUnconfirmed.In(i18n.Ja) + ": octocat"; err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}

// A name GitHub does not know is a row with the reason (not an error), in English too.
func TestEnglishLookupReviewerUnknownNameIsARowWithAReason(t *testing.T) {
	inEnglish(t)
	f := newPubFixture(t)
	f.prepare(t) // the screen is opened: only then is a typed name looked up
	row, err := f.s.Publish.LookupReviewer(ctx, user, f.change, "ghost")
	if err != nil {
		t.Fatalf("unknown name: %v", err)
	}
	if row.CanPick() || !strings.Contains(row.Why, review.WhyNoUser.In(i18n.En)) || i18n.HasJapanese(row.Why) {
		t.Errorf("row = %+v", row)
	}
}
