package ghsync

import (
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// A marker that is not exactly yugao's, at the very end, is not the create's; one with
// only white space after it is.
func TestAttackFindMarkerForms(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		found      bool
	}{
		{"end", "x\n\n" + outbox.Marker(tok), true},
		{"trailing CRLF", "x\r\n\r\n" + outbox.Marker(tok) + "\r\n", true},
		{"middle", "x " + outbox.Marker(tok) + " y", false},
		{"in a code span after", outbox.Marker(tok) + "\n`code`", false},
		{"upper case", strings.ToUpper(outbox.Marker(tok)), false},
		{"no space", "<!--yugao:op=" + tok + "-->", false},
		{"short token", "<!-- yugao:op=" + tok[:21] + " -->", false},
		{"long token", "<!-- yugao:op=" + tok + "X -->", false},
		{"another change's token", outbox.Marker(otherTok), false},
		{"twice, ours last", outbox.Marker(otherTok) + "\n" + outbox.Marker(tok), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, p := sender(t)
			p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Body: tc.body, State: "CLOSED"})
			got := s.Find(ctx, vf(t, createOp()), []string{tok}, time.Time{})
			if (got.Found != nil) != tc.found {
				t.Errorf("find = %+v", got)
			}
		})
	}
}

// A merged or closed pull request of ours is still ours; one of a fork, or by another
// account, or by nobody (a deleted account), is not.
func TestAttackFindWhoseAndState(t *testing.T) {
	s, p := sender(t)
	p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Body: outbox.Marker(tok), AuthorID: "", AuthorLogin: "ghost", State: "MERGED"})
	p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Body: outbox.Marker(tok), AuthorID: "U_other", AuthorLogin: "me", State: "OPEN"})
	if got := s.Find(ctx, vf(t, createOp()), []string{tok}, time.Time{}); got.Found != nil {
		t.Fatalf("someone else's: %+v", got)
	}
	m := p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Body: outbox.Marker(tok), State: "MERGED"})
	got := s.Find(ctx, vf(t, createOp()), []string{tok}, time.Time{})
	if got.Found == nil || got.Found.Number != m.Number {
		t.Errorf("a merged one of ours: %+v", got)
	}
}

// Another account is the viewer of the approval: a pull request of the first is not found.
func TestAttackFindOtherViewer(t *testing.T) {
	s, p := sender(t)
	p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Body: outbox.Marker(tok)})
	o := createOp()
	o.Viewer = outbox.Viewer{ID: "U_someone", Login: "someone"}
	if got := s.Find(ctx, vf(t, o), []string{tok}, time.Time{}); got.Found != nil {
		t.Errorf("find = %+v", got)
	}
	o.Viewer = outbox.Viewer{}
	if got := s.Find(ctx, vf(t, o), []string{tok}, time.Time{}); got.Found != nil {
		t.Errorf("a viewer without an id: %+v", got)
	}
}

// A marker the description brought is not kept, in whatever form; ours is once, at the end.
func TestAttackWithMarkerStripsForgeries(t *testing.T) {
	for _, body := range []string{
		outbox.Marker(otherTok),
		"a\n<!-- YUGAO:OP=" + otherTok + " -->\nb",
		"a <!--\nyugao : op = " + otherTok + "\n--> b",
		"a <!-- yugao:op=" + otherTok + " -->\n\n" + outbox.Marker(otherTok),
		"",
	} {
		got := outbox.WithMarker(body, tok)
		tk, ok := outbox.MarkerAtEnd(got)
		if !ok || tk != tok || strings.Count(strings.ToLower(got), "yugao") != 1 {
			t.Errorf("WithMarker(%q) = %q", body, got)
		}
	}
}
