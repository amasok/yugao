package ghsync

import (
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Every look read right before a send gives the base GitHub has now (#367,
// openspec/changes/archive/2026-12-25-stacked-prs design-base.md 3 章), and a base it does not give as a
// branch's name is given as none ("": never equal to the link's, so nothing is sent).

// baseLooks are the looks of pull request pr, thread being one of its review threads.
func baseLooks(t *testing.T, s *Sender, pr fakegithub.PR, thread string) map[string]func() (string, bool) {
	t.Helper()
	respond := func(kind outbox.Kind) outbox.Op {
		return outbox.Op{ID: "op_1", ApprovalKind: outbox.ApprovalRespond, Kind: kind, Viewer: me,
			Respond: &outbox.RespondPayload{Owner: "octo", Name: "hello", Number: pr.Number, PRNodeID: pr.ID, ThreadNodeID: thread}}
	}
	reviewOp := func(kind outbox.Kind) outbox.Op {
		return outbox.Op{ID: "op_2", ApprovalKind: outbox.ApprovalReview, Kind: kind, Viewer: me,
			Review: &outbox.ReviewPayload{Owner: "octo", Name: "hello", Number: pr.Number, PRNodeID: pr.ID}}
	}
	seen := func(got outbox.Seen) (string, bool) { return got.BaseBranch, got.Failed == nil && got.Found }
	return map[string]func() (string, bool){
		"thread":         func() (string, bool) { return seen(s.Look(ctx, vf(t, respond(outbox.KindReply)))) },
		"resolve":        func() (string, bool) { return seen(s.Look(ctx, vf(t, respond(outbox.KindResolve)))) },
		"comment":        func() (string, bool) { return seen(s.Look(ctx, vf(t, respond(outbox.KindComment)))) },
		"review body":    func() (string, bool) { return seen(s.Look(ctx, vf(t, respond(outbox.KindReviewBody)))) },
		"pull request":   func() (string, bool) { return seen(s.LookPR(ctx, vf(t, respond(outbox.KindPush)))) },
		"pending review": func() (string, bool) { return seen(s.LookPR(ctx, vf(t, respond(outbox.KindPendingReview)))) },
		"linked": func() (string, bool) {
			o := outbox.Op{ID: "op_3", ApprovalKind: outbox.ApprovalPublish, Kind: outbox.KindRequest, Viewer: me,
				Request: &outbox.RequestPayload{Owner: "octo", Name: "hello"}}
			return seen(s.LookLinked(ctx, vf(t, o), pr.ID))
		},
		"submit review": func() (string, bool) { return seen(s.LookReview(ctx, vf(t, reviewOp(outbox.KindSubmitReview)))) },
		"review thread": func() (string, bool) { return seen(s.LookReview(ctx, vf(t, reviewOp(outbox.KindReviewThread)))) },
		"text": func() (string, bool) {
			got := s.PullRequestText(ctx, vf(t, editOp(pr, "a", "b")))
			return got.BaseBranch, got.Failed == nil && got.Found
		},
	}
}

// The sync keeps and shows GitHub's base: one not of a branch's form is not taken.
func TestAttackImporterRefusesABadBase(t *testing.T) {
	imp, _, pulls, link := newImporter(t)
	for _, base := range []string{"-x", "a b", "a\nb", "a\tb", "x\x1b]0;t\x07", "a\u202eb", "a\x00", strings.Repeat("b", 300), "\xff"} {
		pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.BaseRef = base })
		if got, _, err := imp.ReadPR(ctx, link); err == nil {
			// JSON cannot carry invalid UTF-8 as it is: what arrives is then a plain name.
			if base != "\xff" {
				t.Errorf("%q read: snapshot base %q", base, got.Snapshot.BaseBranch)
			}
		}
	}
}

func TestAttackLooksGiveGitHubsBase(t *testing.T) {
	s, p := sender(t)
	pr := p.Add(fakegithub.PR{Head: "feat/x", Base: "main", Title: "T", Body: "a"})
	p.EditReview(pr.Number, func(r *fakegithub.ReviewData) {
		r.Threads = append(r.Threads, fakegithub.Thread{ID: "PRRT_1", Path: "a.go", Line: 1,
			Comments: []fakegithub.Comment{{Author: "rev", Body: "x"}}})
	})
	looks := baseLooks(t, s, pr, "PRRT_1")
	for _, tc := range []struct{ set, want string }{
		{"main", "main"},
		{"release/1.0", "release/1.0"},
		{"", ""},
		{"-delete", ""},
		{"a b", ""},
		{"main ", ""},
		{"main\n", ""},
		{"x\x1b[31m", ""},
		{"a\x00b", ""},
		{"a..b", ""},
		{"refs:heads", ""},
		{"a\u202eb", ""},
		{strings.Repeat("b", 300), ""},
	} {
		p.SetBase(pr.Number, tc.set)
		for name, look := range looks {
			got, ok := look()
			if !ok {
				t.Errorf("%q: %s not read", tc.set, name)
			} else if got != tc.want {
				t.Errorf("%q: %s base = %q, want %q", tc.set, name, got, tc.want)
			}
		}
	}
}
