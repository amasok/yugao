package ghsync

import (
	"context"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Attacks on #42 (4): only a marker written as yugao writes it is not "hidden HTML".
func TestAttackOwnMarkerShapes(t *testing.T) {
	imp, _, pulls, link := newImporter(t)
	const tok = "ABCDEFGHIJKLMNOPQRSTUV"
	cases := []struct {
		name   string
		body   string
		hidden bool
	}{
		{"own", "ok <!-- yugao:op=" + tok + " -->", false},
		{"own with spaces and newlines around", " \n\tok\n\n<!-- yugao:op=" + tok + " -->\n \n", false},
		{"21 chars", "ok <!-- yugao:op=" + tok[:21] + " -->", true},
		{"23 chars", "ok <!-- yugao:op=" + tok + "W -->", true},
		{"dash in token", "ok <!-- yugao:op=ABCDEFGHIJKLMNOPQRS-UV -->", true},
		{"no spaces", "ok <!--yugao:op=" + tok + "-->", true},
		{"upper case", "ok <!-- YUGAO:op=" + tok + " -->", true},
		{"own plus other comment", "ok <!-- yugao:op=" + tok + " --> <!-- secret -->", true},
		{"nested", "ok <!-- <!-- yugao:op=" + tok + " --> -->", true},
		{"split around own", "ok <!<!-- yugao:op=" + tok + " -->-- evil -->", true},
		{"plain", "ok", false},
	}
	var cs []fakegithub.Comment
	for _, c := range cases {
		cs = append(cs, fakegithub.Comment{Author: "rev", Body: c.body})
	}
	pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.Comments = cs })
	got, _, err := imp.ReadPR(context.Background(), link)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Conversation) != len(cases) {
		t.Fatalf("conversation = %d, want %d", len(got.Conversation), len(cases))
	}
	for i, c := range cases {
		if got.Conversation[i].HiddenHTML != c.hidden {
			t.Errorf("%s: hidden = %v (%q)", c.name, got.Conversation[i].HiddenHTML, got.Conversation[i].Body)
		}
	}
}

// A review whose body is the marker with whitespace only around it is no conversation entry;
// one with a look-alike marker or other words is.
func TestAttackReviewBodyMarkerOnly(t *testing.T) {
	imp, _, pulls, link := newImporter(t)
	const m = "<!-- yugao:op=ABCDEFGHIJKLMNOPQRSTUV -->"
	pulls.EditReview(1, func(r *fakegithub.ReviewData) {
		r.Reviews = []fakegithub.Review{
			{Author: "me", Body: m},
			{Author: "me", Body: "\n  " + m + " \n\n"},
			{Author: "me", Body: m + m},
			{Author: "me", Body: "<!-- yugao:op=short -->"},
			{Author: "me", Body: "感想 " + m},
		}
	})
	got, _, err := imp.ReadPR(context.Background(), link)
	if err != nil {
		t.Fatal(err)
	}
	var bodies []string
	for _, c := range got.Conversation {
		bodies = append(bodies, strings.TrimSpace(c.Body))
	}
	if len(bodies) != 2 || !strings.HasPrefix(bodies[0], "<!-- yugao:op=short") || !strings.HasPrefix(bodies[1], "感想") {
		t.Errorf("conversation = %q", bodies)
	}
}
