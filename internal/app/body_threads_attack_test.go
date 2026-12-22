package app

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// lineDiffBefore is lineDiff as it was before #253 moved its table to anchor.TextHunks.
func lineDiffBefore(before, after string) (out []readmodel.EditLine, added, removed int) {
	a, b := strings.Split(before, "\n"), strings.Split(after, "\n")
	line := func(op, s string) readmodel.EditLine { return readmodel.EditLine{Op: op, Text: termsafe.TextOf(s)} }
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	for _, s := range a[:pre] {
		out = append(out, line(" ", s))
	}
	ma, mb := a[pre:len(a)-suf], b[pre:len(b)-suf]
	if len(ma)*len(mb) > 1<<20 {
		for _, s := range ma {
			out = append(out, line("-", s))
		}
		for _, s := range mb {
			out = append(out, line("+", s))
		}
		removed, added = len(ma), len(mb)
	} else {
		n, m := len(ma), len(mb)
		t := make([]int32, (n+1)*(m+1))
		at := func(i, j int) *int32 { return &t[i*(m+1)+j] }
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				switch {
				case ma[i] == mb[j]:
					*at(i, j) = *at(i+1, j+1) + 1
				case *at(i+1, j) >= *at(i, j+1):
					*at(i, j) = *at(i+1, j)
				default:
					*at(i, j) = *at(i, j+1)
				}
			}
		}
		i, j := 0, 0
		for i < n || j < m {
			switch {
			case i < n && j < m && ma[i] == mb[j]:
				out = append(out, line(" ", ma[i]))
				i, j = i+1, j+1
			case j >= m || (i < n && *at(i+1, j) >= *at(i, j+1)):
				out = append(out, line("-", ma[i]))
				removed++
				i++
			default:
				out = append(out, line("+", mb[j]))
				added++
				j++
			}
		}
	}
	for _, s := range a[len(a)-suf:] {
		out = append(out, line(" ", s))
	}
	return out, added, removed
}

// The rewrite's screen shows the same lines and counts as before the diff was moved.
func TestLineDiffIsAsBeforeTextHunks(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(3, 4))
	text := func() string {
		ls := make([]string, r.IntN(14))
		for i := range ls {
			ls[i] = []string{"a", "b", "c", "", "d\r"}[r.IntN(5)]
		}
		return strings.Join(ls, "\n")
	}
	cases := [][2]string{{"", ""}, {"", "a\n"}, {"a\n", ""}, {"x", "x\n"}, {"\n\n", "\n"}}
	for range 5000 {
		cases = append(cases, [2]string{text(), text()})
	}
	// Past the bound, and just under it, with a common start and end.
	for _, n := range []int{1023, 1025, 3000} {
		cases = append(cases, [2]string{"s\n" + strings.Repeat("o\nk\n", n/2) + "e", "s\n" + strings.Repeat("n\nk\n", n/2) + "e"})
	}
	for _, c := range cases {
		got, ga, gr := lineDiff(c[0], c[1])
		want, wa, wr := lineDiffBefore(c[0], c[1])
		if !slices.Equal(got, want) || ga != wa || gr != wr {
			t.Fatalf("%.80q to %.80q: +%d -%d, was +%d -%d\n%.300v\n%.300v", c[0], c[1], ga, gr, wa, wr, got, want)
		}
	}
}

// Threads made at the same time through two openings of the store, while the body is
// rewritten through them: each is made or refused as moved, and every one made is on the
// lines it was made on, or marked.
func TestBodyThreadStartsRaceRewritings(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	words := []string{"l0", "l1", "l2", "l3", "l4", "l5", "l6", "l7"}
	f.setBody(t, pubUser, strings.Join(words, "\n"))
	first := f.review
	f.reopen(t)
	second := f.review
	query := f.query

	var mu sync.Mutex
	made := map[string]string{} // thread: the line it was made on
	var wg sync.WaitGroup
	for w, rv := range []*Review{first, second, first, second} {
		wg.Go(func() {
			for i := range 8 {
				ov, err := query.Overview(ctx, pubUser, f.change)
				if err != nil {
					t.Error(err)
					return
				}
				ls := strings.Split(ov.TextBody.String(), "\n")
				n := 1 + (w*7+i*3)%len(ls)
				th, _, err := rv.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "x", About: review.PartBody, Line: n, Base: ov.TextBase})
				switch {
				case errors.Is(err, review.ErrBodyMoved):
				case err != nil:
					t.Error(err)
				default:
					mu.Lock()
					made[string(th.ID)] = ls[n-1]
					mu.Unlock()
				}
			}
		})
	}
	wg.Go(func() {
		for i := range 8 {
			body := "top" + strconv.Itoa(i) + "\n" + strings.Join(words, "\n")
			if _, err := second.UpdateDescription(ctx, pubUser, "", f.change, nil, &body); err != nil {
				t.Error(err)
			}
		}
	})
	wg.Wait()
	if len(made) == 0 {
		t.Fatal("none made")
	}
	// Whatever the timing was: one more rewriting and one more thread write all the places.
	_, body, _ := f.texts(t)
	f.setBody(t, pubUser, "zero\n"+body)
	f.aboutBody(t, 0, 1)
	_, body, _ = f.texts(t)
	ls := strings.Split(body, "\n")
	for id, on := range made {
		a := f.place(t, id)
		if a.Line < 1 || a.Line > len(ls) {
			t.Fatalf("line %d of %d", a.Line, len(ls))
		}
		// "top<i>" lines are rewritten by each rewriting; the others are only moved.
		if strings.HasPrefix(on, "l") && (ls[a.Line-1] != on || a.Changed) {
			t.Errorf("made on %q, now on %q (changed %v)", on, ls[a.Line-1], a.Changed)
		}
		if strings.HasPrefix(on, "top") && on != ls[1] && !a.Changed {
			t.Errorf("made on %q, rewritten, not marked", on)
		}
	}
	if n := f.countRows(t, `SELECT count(*) FROM body_texts`); n != 1 {
		t.Errorf("%d rows of texts", n)
	}
}

// The threads' bound counts these too, and a refusal at it moves nothing.
func TestBodyThreadAtTheThreadsBound(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.setBody(t, pubUser, "一\n二")
	f.aboutBody(t, 0, 2)
	f.exec(t, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < `+strconv.Itoa(review.MaxThreadsPerChange-2)+`)
  INSERT INTO threads (id, change_id, state, created_by, created_at, updated_at)
  SELECT printf('th_01J%023d', i), (SELECT id FROM changes), 'open', 'user:tui', t.created_at, t.updated_at FROM n, (SELECT created_at, updated_at FROM threads LIMIT 1) t`)
	f.setBody(t, pubUser, "零\n一\n二")
	f.aboutBody(t, 0, 1) // the last one there is room for
	f.setBody(t, pubUser, "零\n零\n一\n二")
	_, _, base := f.texts(t)
	before := f.dumpDB(t)
	_, _, err := f.review.StartThread(ctx, pubUser, CommentInput{Change: f.change, Body: "x", About: review.PartBody, Line: 1, Base: base})
	if !errors.Is(err, review.ErrTooManyThreads) {
		t.Fatalf("past the bound: %v", err)
	}
	if f.dumpDB(t) != before {
		t.Error("the refusal wrote something")
	}
}

// Talking, drafting, resolving, reopening, deleting a draft and reading the change again
// leave the row's place, part, quote and mark as they were.
func TestBodyThreadOperationsKeepThePlace(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.setBody(t, pubUser, "一\n二\n三")
	id := f.aboutBody(t, 2, 3)
	f.setBody(t, pubUser, "一\n弐\n三")
	f.aboutBody(t, 0, 1) // writes the mark
	const row = `SELECT about || start_line || '-' || line || ' ' || outdated || ' ' || about_quote || coalesce(path, '') FROM threads WHERE id = ?`
	want := f.query1(t, row, id)
	if !strings.HasPrefix(want, "body") || !strings.Contains(want, " 1 ") {
		t.Fatalf("row = %q", want)
	}
	f.setBody(t, pubUser, "零\n一\n弐\n三")
	check := func(step string) {
		t.Helper()
		if got := f.query1(t, row, id); got != want {
			t.Errorf("%s: row = %q, was %q", step, got, want)
		}
	}
	if _, err := f.review.Say(ctx, pubUser, SayInput{Thread: id, Body: "続き"}); err != nil {
		t.Fatal(err)
	}
	check("say")
	c, err := f.review.Reply(ctx, pubUser, id, "下書き")
	if err != nil {
		t.Fatal(err)
	}
	check("a draft")
	if deleted, err := f.review.DeleteDraft(ctx, pubUser, string(c.ID)); err != nil || deleted {
		t.Fatalf("delete draft: %v, %v", deleted, err)
	}
	check("the draft deleted")
	if _, err := f.review.Resolve(ctx, pubUser, id); err != nil {
		t.Fatal(err)
	}
	check("resolve")
	if _, err := f.review.Reopen(ctx, pubUser, id); err != nil {
		t.Fatal(err)
	}
	check("reopen")
	if _, err := f.review.MarkAddressed(ctx, pubMCP, id, nil, "直しました"); err != nil {
		t.Fatal(err)
	}
	check("addressed")
	if err := f.review.MarkSeen(ctx, pubUser, id); err != nil {
		t.Fatal(err)
	}
	check("seen")
	if _, err := f.review.Refresh(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	check("refresh")
	// Rewritten lines: the thread points at the one line where the rewriting ends.
	if a := f.place(t, id); a.StartLine != 3 || a.Line != 3 || !a.Changed {
		t.Errorf("read after all: %+v", a)
	}
}

// No draft for GitHub is put on such a thread, before the pull request or after it.
func TestBodyThreadTakesNoGitHubReply(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	id := f.aboutBody(t, 0, 1)
	for _, step := range []string{"before", "after"} {
		for _, by := range []actor.Actor{pubUser, pubMCP} {
			if _, err := f.review.DraftReply(ctx, by, id, "GitHub へ"); err == nil {
				t.Errorf("%s the pull request, a reply of %s was drafted", step, by)
			}
		}
		if step == "before" {
			f.published(t)
			f.syncPR(t)
		}
	}
	if n := f.countRows(t, `SELECT count(*) FROM gh_replies`); n != 0 {
		t.Errorf("%d replies", n)
	}
}

// Rows another writer of the store put there (no use case writes them) are read without a
// panic, within the body, and terminal safe.
func TestBodyThreadRowsWrittenByHand(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newSendFix(t)
	f.setBody(t, pubUser, "一\n二")
	id := f.aboutBody(t, 0, 2)
	for _, q := range []string{
		`UPDATE threads SET start_line = -5, line = 9223372036854775807`,
		`UPDATE threads SET start_line = 9223372036854775807, line = -9223372036854775808`,
		`UPDATE threads SET start_line = NULL, line = NULL`,
		`UPDATE threads SET about_quote = 'q' || char(27) || '[2J', outdated = 1`,
		`UPDATE body_texts SET body = '', title = ''`,
		`UPDATE body_texts SET body = replace(hex(zeroblob(32000)), '00', char(10))`,
		`DELETE FROM body_texts`,
	} {
		f.exec(t, q)
		a := f.place(t, id)
		if strings.Contains(string(a.Quote), "\x1b") {
			t.Errorf("%s: %q", q, a.Quote)
		}
		for _, by := range []actor.Actor{pubUser, pubMCP} {
			if _, err := f.query.Threads(ctx, by, f.change, ThreadFilter{State: "all"}); err != nil {
				t.Errorf("%s: %v", q, err)
			}
		}
		// With stored texts gone or other than now, the lines read are the body's; with
		// none stored, what is stored is clamped to it.
		if a.Line > 2 || a.StartLine > a.Line || a.Line < 0 {
			t.Errorf("%s: read %d-%d of 2 lines", q, a.StartLine, a.Line)
		}
	}
}

// A large body rewritten whole, over and over: the lines stay inside it.
func TestBodyThreadLargeBody(t *testing.T) {
	t.Parallel()
	f := newSendFix(t)
	big := func(word string) string { return strings.Repeat(word+"\n", review.MaxDescriptionBytes/(len(word)+1)) }
	f.setBody(t, pubUser, big("a"))
	n := review.BodyLines(big("a"))
	id := f.aboutBody(t, 1, n)
	if q := f.place(t, id).Quote; len(q) > review.MaxQuoteBytes {
		t.Errorf("a quote of %d bytes", len(q))
	}
	f.setBody(t, pubUser, big("bbbbbbbbb"))
	a := f.place(t, id)
	if !a.Changed || a.Line < 1 || a.Line > review.BodyLines(big("bbbbbbbbb")) {
		t.Errorf("%d-%d %v", a.StartLine, a.Line, a.Changed)
	}
	f.aboutBody(t, 0, 1)
	f.setBody(t, pubUser, "x")
	if a := f.place(t, id); a.Line != 1 || a.StartLine != 1 {
		t.Errorf("shrunk to one line: %d-%d", a.StartLine, a.Line)
	}
}
