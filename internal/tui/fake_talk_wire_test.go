package tui

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
)

// talkKind is errKind with the refusals of the talk's writes.
func talkKind(err error) string {
	for _, s := range []error{app.ErrThreadHasDrafts, app.ErrThreadNotShown, app.ErrThreadNotReachable} {
		if errors.Is(err, s) {
			return s.Error()
		}
	}
	return errKind(err)
}

// StartThread and Say on the fake leave what wire leaves (review-layout 段 3b): the same
// overview (threads, talk states, Reached) and the same kind of refusal after each step.
func TestFakeTalkMatchesWire(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFixture(t)
	q, c := fakeFixture()
	type side struct {
		w   Threads
		ag  Threads
		id  string
		ov  func() (any, error)
		ids map[string]string
	}
	real := &side{w: f.tui.Review, ag: f.other.Review, id: f.change, ids: map[string]string{}}
	fake := &side{w: q.writes(), ag: q.writes(), id: c.ov.ID, ids: map[string]string{}}
	steps := []struct {
		name string
		do   func(s *side) error
	}{
		{"start line", func(s *side) error {
			th, _, err := s.w.StartThread(ctx, me, app.CommentInput{Change: s.id, Path: "a.go", Line: 3, Body: "ここは?"})
			s.ids["line"] = string(th.ID)
			return err
		}},
		{"start whole", func(s *side) error {
			th, _, err := s.w.StartThread(ctx, me, app.CommentInput{Change: s.id, Body: "全体"})
			s.ids["whole"] = string(th.ID)
			return err
		}},
		{"start empty", func(s *side) error {
			_, _, err := s.w.StartThread(ctx, me, app.CommentInput{Change: s.id, Body: ""})
			return err
		}},
		{"start outside", func(s *side) error {
			_, _, err := s.w.StartThread(ctx, me, app.CommentInput{Change: s.id, Path: "a.go", Line: 99, Body: "x"})
			return err
		}},
		{"start nofile", func(s *side) error {
			_, _, err := s.w.StartThread(ctx, me, app.CommentInput{Change: s.id, Path: "z.go", Line: 1, Body: "x"})
			return err
		}},
		{"draft", func(s *side) error {
			th, err := s.w.AddComment(ctx, me, app.CommentInput{Change: s.id, Path: "a.go", Line: 4, Body: "下書き"})
			s.ids["draft"] = string(th.ID)
			return err
		}},
		{"say with a draft, no show", func(s *side) error {
			_, err := s.w.Say(ctx, me, app.SayInput{Change: s.id, Thread: s.ids["draft"], Body: "x"})
			return err
		}},
		{"say with a draft, show", func(s *side) error {
			_, err := s.w.Say(ctx, me, app.SayInput{Change: s.id, Thread: s.ids["draft"], Body: "渡す", Show: true})
			return err
		}},
		{"say on line", func(s *side) error {
			_, err := s.w.Say(ctx, me, app.SayInput{Change: s.id, Thread: s.ids["line"], Body: "続き"})
			return err
		}},
		{"say empty", func(s *side) error {
			_, err := s.w.Say(ctx, me, app.SayInput{Change: s.id, Thread: s.ids["line"], Body: ""})
			return err
		}},
		{"say unknown", func(s *side) error {
			_, err := s.w.Say(ctx, me, app.SayInput{Change: s.id, Thread: "th_none", Body: "x"})
			return err
		}},
		{"resolve then say reopens", func(s *side) error {
			if _, err := s.w.Resolve(ctx, me, s.ids["whole"]); err != nil {
				return err
			}
			_, err := s.w.Say(ctx, me, app.SayInput{Change: s.id, Thread: s.ids["whole"], Body: "やはり"})
			return err
		}},
		{"close", func(s *side) error { return s.w.Close(ctx, me, s.id) }},
		{"say closed", func(s *side) error {
			_, err := s.w.Say(ctx, me, app.SayInput{Change: s.id, Thread: s.ids["line"], Body: "遅い"})
			return err
		}},
		{"start closed", func(s *side) error {
			_, _, err := s.w.StartThread(ctx, me, app.CommentInput{Change: s.id, Body: "遅い"})
			return err
		}},
	}
	_ = review.TalkOpen
	for _, st := range steps {
		rerr, kerr := st.do(real), st.do(fake)
		if talkKind(rerr) != talkKind(kerr) {
			t.Errorf("%s: wire %v (%s), fake %v (%s)", st.name, rerr, talkKind(rerr), kerr, talkKind(kerr))
		}
		ro, err := f.tui.Query.Overview(ctx, me, real.id)
		if err != nil {
			t.Fatal(err)
		}
		ko, _ := q.Overview(ctx, me, fake.id)
		rj, _ := json.MarshalIndent(normOverview(ro), "", " ")
		kj, _ := json.MarshalIndent(normOverview(ko), "", " ")
		if string(rj) != string(kj) {
			t.Fatalf("%s: wire\n%s\nfake\n%s", st.name, rj, kj)
		}
	}
}
