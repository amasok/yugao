package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// Attacks on GitHub's news of events --follow --reviews (#197 stage 3, tasks.md 3.6,
// design-reviews.md): what a reading that read only some of the ranges must not print
// again, the bounds of the lines, and the watch's waiting.

func hostileRune(r rune) bool {
	return unicode.IsControl(r) || (r >= 0xE0000 && r <= 0xE007F) || (r >= 0x202A && r <= 0x202E) ||
		(r >= 0x2066 && r <= 0x2069) || r == 0x200E || r == 0x200F
}

// The three ways a reading is partial, each for what each kind of line is made from.
func partialReadings() map[string]func(o *readmodel.Others, all []readmodel.OtherPR) {
	return map[string]func(o *readmodel.Others, all []readmodel.OtherPR){
		"owner cut": func(o *readmodel.Others, _ []readmodel.OtherPR) {
			o.ReadRepos = map[string]bool{}
			o.Notes = []readmodel.RepoNote{{Kind: readmodel.NoteOwnerCut, Scope: "acme"}}
		},
		"searches failed": func(o *readmodel.Others, all []readmodel.OtherPR) {
			// The list is read; what the searches say of the requests is not.
			for _, p := range all {
				p.Ask = "none"
				o.PRs = append(o.PRs, p)
			}
			o.DirectNote, o.TeamNote, o.MineNote = "x", "x", "x"
			o.DirectNoteKind, o.TeamNoteKind = readmodel.NoteFailed, readmodel.NoteFailed
		},
		"beyond what was read": func(o *readmodel.Others, _ []readmodel.OtherPR) {
			o.DirectMore, o.TeamMore, o.MinePartial = 3, 3, true
			o.Notes = []readmodel.RepoNote{{Kind: readmodel.NoteMore, Scope: "acme/api"}}
		},
		"list unreadable": func(o *readmodel.Others, all []readmodel.OtherPR) {
			// Only the searches of the requests found them.
			for _, p := range all {
				if p.Ask != "none" {
					o.PRs = append(o.PRs, p)
				}
			}
			o.Mine = []readmodel.MinePR{{Scope: "acme/api", Number: 3, Title: "mine", Reviews: 2, Comments: 5}}
			o.Notes = []readmodel.RepoNote{{Kind: readmodel.NoteUnreadable, Scope: "acme/api"}}
		},
	}
}

// Every kind of line is held back for a PR that comes back after each partial reading,
// whether the PR was asked of the viewer, only opened, or the viewer's own with counts.
func TestAttackDiffReviewsComeBackAfterPartialAllKinds(t *testing.T) {
	t.Parallel()
	mine := func(r, c int) []readmodel.MinePR {
		return []readmodel.MinePR{{Scope: "acme/api", Number: 3, Title: "mine", Reviews: r, Comments: c}}
	}
	full := func() readmodel.Others {
		return othersOf([]readmodel.OtherPR{otherPR("acme/api", 1, "direct"), otherPR("acme/api", 2, "none"), otherPR("acme/api", 4, "team")},
			mine(2, 5), "acme/api")
	}
	_, seen := diffReviews(newSeenSet(), full())
	for name, mk := range partialReadings() {
		t.Run(name, func(t *testing.T) {
			p := othersOf(nil, nil, "acme/api")
			mk(&p, full().PRs)
			_, s := diffReviews(seen, p)
			// The same as before: nothing again, for any kind.
			if lines, _ := diffReviews(s, full()); len(lines) != 0 {
				t.Fatalf("came back as %v", lineKinds(lines))
			}
			// Back with more reviews: only the difference from before the partial reading.
			cur := full()
			cur.Mine = mine(3, 5)
			lines, _ := diffReviews(s, cur)
			if len(lines) != 1 || lines[0].Kind != "my_pr_activity" || *lines[0].Reviews != 1 || *lines[0].Comments != 0 {
				t.Fatalf("more reviews = %+v", lines)
			}
		})
	}
}

// A partial reading twice in a row, then back: still not printed again.
func TestAttackDiffReviewsPartialTwiceThenBack(t *testing.T) {
	t.Parallel()
	base := othersOf([]readmodel.OtherPR{otherPR("acme/api", 7, "direct")}, nil, "acme/api")
	_, seen := diffReviews(newSeenSet(), base)
	for name, mk := range partialReadings() {
		p := othersOf(nil, nil, "acme/api")
		mk(&p, base.PRs)
		_, s := diffReviews(seen, p)
		_, s = diffReviews(s, p)
		if lines, _ := diffReviews(s, base); len(lines) != 0 {
			t.Errorf("%s: came back as %v", name, lineKinds(lines))
		}
	}
}

// A PR newer than any seen is new even when the range was only partly read.
func TestAttackDiffReviewsNewerThanSeenIsNewInPartial(t *testing.T) {
	t.Parallel()
	_, seen := diffReviews(newSeenSet(), othersOf([]readmodel.OtherPR{otherPR("acme/api", 7, "none")}, nil, "acme/api"))
	cur := othersOf([]readmodel.OtherPR{otherPR("acme/api", 8, "none")}, nil, "acme/api")
	cur.DirectMore, cur.Notes = 3, []readmodel.RepoNote{{Kind: readmodel.NoteMore, Scope: "acme/api"}}
	lines, _ := diffReviews(seen, cur)
	if got := strings.Join(lineKinds(lines), ","); got != "pr_opened" {
		t.Fatalf("lines = %s", got)
	}
}

// Fewer reviews or comments print nothing; one more of one kind prints only that kind.
func TestAttackDiffReviewsDecreaseIsSilent(t *testing.T) {
	t.Parallel()
	mk := func(r, c int) readmodel.Others {
		return othersOf(nil, []readmodel.MinePR{{Scope: "acme/api", Number: 3, Reviews: r, Comments: c}}, "acme/api")
	}
	_, seen := diffReviews(newSeenSet(), mk(3, 3))
	if lines, _ := diffReviews(seen, mk(1, 0)); len(lines) != 0 {
		t.Fatalf("decrease = %v", lineKinds(lines))
	}
	lines, _ := diffReviews(seen, mk(2, 4))
	if len(lines) != 1 || *lines[0].Reviews != 0 || *lines[0].Comments != 1 {
		t.Fatalf("mixed = %+v", lines)
	}
	// Negative counts (a bad answer) are not read as a drop and a rise.
	if lines, _ := diffReviews(seen, mk(-5, -5)); len(lines) != 0 {
		t.Fatalf("negative = %v", lineKinds(lines))
	}
}

// A PR that closes and one that is opened again with the same number are not told twice
// within a reading, and an own PR first seen later is only taken in.
func TestAttackDiffReviewsOwnFirstSeenIsBase(t *testing.T) {
	t.Parallel()
	_, seen := diffReviews(newSeenSet(), othersOf(nil, nil, "acme/api"))
	cur := othersOf(nil, []readmodel.MinePR{{Scope: "acme/api", Number: 3, Reviews: 4, Comments: 9}}, "acme/api")
	lines, seen := diffReviews(seen, cur)
	if len(lines) != 0 {
		t.Fatalf("first seen = %v", lineKinds(lines))
	}
	cur.Mine[0].Reviews = 5
	if lines, _ = diffReviews(seen, cur); len(lines) != 1 {
		t.Fatalf("one more = %v", lineKinds(lines))
	}
}

// 100 lines of one reading are printed whole; the 101st is only counted.
func TestAttackDiffReviewsHundredBoundary(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]string{99: "", 100: "", 101: "more"} {
		_, seen := diffReviews(newSeenSet(), othersOf(nil, nil, "acme/api"))
		var prs []readmodel.OtherPR
		for i := 1; i <= n; i++ {
			prs = append(prs, otherPR("acme/api", i, "none"))
		}
		lines, _ := diffReviews(seen, othersOf(prs, nil, "acme/api"))
		if want == "" {
			if len(lines) != n || (n > 0 && lines[len(lines)-1].Kind == "more") {
				t.Errorf("%d: %d lines", n, len(lines))
			}
			continue
		}
		if len(lines) != 101 || lines[100].Kind != "more" || *lines[100].Count != 1 {
			t.Errorf("%d: %d lines, last %+v", n, len(lines), lines[len(lines)-1])
		}
	}
}

// A hundred lines that are over a hundred in kinds mixed: the more counts them all.
func TestAttackDiffReviewsMoreCountsEveryKind(t *testing.T) {
	t.Parallel()
	_, seen := diffReviews(newSeenSet(), othersOf(nil, []readmodel.MinePR{{Scope: "acme/api", Number: 1}}, "acme/api"))
	var prs []readmodel.OtherPR
	for i := 10; i < 10+70; i++ {
		prs = append(prs, otherPR("acme/api", i, "direct"))
	}
	var mine []readmodel.MinePR
	for i := 1; i <= 50; i++ {
		mine = append(mine, readmodel.MinePR{Scope: "acme/api", Number: i, Reviews: 1})
	}
	_, seen = diffReviews(seen, othersOf(nil, mine[:], "acme/api"))
	for i := range mine {
		mine[i].Reviews = 2
	}
	lines, _ := diffReviews(seen, othersOf(prs, mine, "acme/api"))
	if len(lines) != 101 || lines[100].Kind != "more" || *lines[100].Count != 70+50-100 {
		t.Fatalf("lines = %d, more = %+v", len(lines), lines[len(lines)-1])
	}
}

// What GitHub gives for a title and names is bounded and made of one safe line.
func TestAttackDiffReviewsTextsHostile(t *testing.T) {
	t.Parallel()
	_, seen := diffReviews(newSeenSet(), othersOf(nil, nil, "acme/api"))
	evil := "a\r\nb\x1b[31m\x1b]0;x\x07‮⁦\U000E0041\x00tail"
	titles := []string{
		strings.Repeat("a", 199), strings.Repeat("a", 200), strings.Repeat("a", 201),
		strings.Repeat("あ", 67), strings.Repeat("あ", 68), strings.Repeat("😀", 51),
		evil, strings.Repeat(evil, 50), "",
	}
	names := []string{strings.Repeat("n", 100), strings.Repeat("n", 101), strings.Repeat("ん", 34), strings.Repeat("ん", 400), evil}
	for _, title := range titles {
		for _, name := range names {
			p1 := otherPR("acme/api", 1, "team")
			p1.Title, p1.Author = termsafe.Text(title), termsafe.Text(name)
			p1.ViewerTeams = []termsafe.Text{termsafe.Text(name)}
			p2 := otherPR("acme/api", 2, "direct")
			p2.Title, p2.Author = termsafe.Text(title), termsafe.Text(name)
			p3 := otherPR("acme/api", 3, "none")
			p3.Title, p3.Author = termsafe.Text(title), termsafe.Text(name)
			cur := othersOf([]readmodel.OtherPR{p1, p2, p3}, nil, "acme/api")
			lines, _ := diffReviews(seen, cur)
			if len(lines) != 3 {
				t.Fatalf("lines = %d", len(lines))
			}
			for _, l := range lines {
				if len(l.Title) > 200 || len(l.Author) > 100 || len(l.Team) > 100 {
					t.Errorf("%s: title %d, author %d, team %d bytes", l.Kind, len(l.Title), len(l.Author), len(l.Team))
				}
				b, err := json.Marshal(l)
				if err != nil {
					t.Fatal(err)
				}
				if !utf8.Valid(b) {
					t.Errorf("not utf-8: %q", b)
				}
				for _, s := range []string{string(l.Title), string(l.Author), string(l.Team)} {
					if !utf8.ValidString(s) {
						t.Errorf("cut in a rune: %q", s)
					}
					if strings.IndexFunc(s, hostileRune) >= 0 {
						t.Errorf("hostile rune in %q", s)
					}
				}
			}
		}
	}
	// Exactly 200 bytes are kept whole.
	p := otherPR("acme/api", 1, "none")
	p.Title = termsafe.Text(strings.Repeat("a", 200))
	lines, _ := diffReviews(seen, othersOf([]readmodel.OtherPR{p}, nil, "acme/api"))
	if len(lines[0].Title) != 200 {
		t.Errorf("200 bytes became %d", len(lines[0].Title))
	}
}

// The viewer's own PR's title is bounded in the same way.
func TestAttackDiffReviewsMyActivityTitleHostile(t *testing.T) {
	t.Parallel()
	m := readmodel.MinePR{Scope: "acme/api", Number: 3, Title: termsafe.Text("x\ny\x1b[2J" + strings.Repeat("あ", 300))}
	_, seen := diffReviews(newSeenSet(), othersOf(nil, []readmodel.MinePR{m}, "acme/api"))
	m.Comments = 1
	lines, _ := diffReviews(seen, othersOf(nil, []readmodel.MinePR{m}, "acme/api"))
	if len(lines) != 1 || len(lines[0].Title) > 200 || strings.IndexFunc(string(lines[0].Title), hostileRune) >= 0 {
		t.Fatalf("lines = %+v", lines)
	}
}

// A wait that lasts is one line, and GitHub is not asked while it lasts: one reading per
// sleep, each sleep as long as GitHub said.
func TestAttackReviewsWatchWaitLastsOneLineNoReadsInBetween(t *testing.T) {
	t.Parallel()
	limited := func() (readmodel.Others, error) {
		return readmodel.Others{}, &AgentLimitError{RetryAfter: 40 * time.Minute}
	}
	waitErr := func() (readmodel.Others, error) { return readmodel.Others{}, &WaitError{RetryAfter: 50 * time.Minute} }
	ok := func() (readmodel.Others, error) { return othersOf(nil, nil, "acme/api"), nil }
	src := &fakeReviewsSource{queries: []int{1}, reads: []func() (readmodel.Others, error){limited, waitErr, limited, ok, limited}}
	lines, slept := runWatch(t, src, 5)
	if got := strings.Join(lineKinds(lines), ","); got != "wait,wait" {
		t.Fatalf("lines = %s", got)
	}
	if src.n != 5 || len(slept) != 5 {
		t.Fatalf("reads %d, sleeps %d", src.n, len(slept))
	}
	want := []time.Duration{40 * time.Minute, 50 * time.Minute, 40 * time.Minute, ReviewsIntervalDefault, 40 * time.Minute}
	for i, w := range want {
		if slept[i] != w {
			t.Errorf("sleep %d = %v, want %v", i, slept[i], w)
		}
	}
	if lines[0].RetryAfterSec != 2400 {
		t.Errorf("wait = %+v", lines[0])
	}
}

// A wait shorter than the interval does not shorten the pause.
func TestAttackReviewsWatchShortWaitKeepsInterval(t *testing.T) {
	t.Parallel()
	limited := func() (readmodel.Others, error) { return readmodel.Others{}, &WaitError{RetryAfter: time.Second} }
	src := &fakeReviewsSource{queries: []int{1}, reads: []func() (readmodel.Others, error){limited}}
	lines, slept := runWatch(t, src, 2)
	// The line says when GitHub is read again: the interval, longer than the wait.
	if len(lines) != 1 || lines[0].RetryAfterSec != int(ReviewsIntervalDefault/time.Second) || slept[0] != ReviewsIntervalDefault {
		t.Fatalf("lines %+v, slept %v", lines, slept)
	}
}

// The interval requested is held within 2 to 60 minutes whatever is given, and a count of
// queries that fails to load does not stop the watch.
func TestAttackReviewsWatchRequestedClamped(t *testing.T) {
	t.Parallel()
	ok := func() (readmodel.Others, error) { return othersOf(nil, nil, "acme/api"), nil }
	for in, want := range map[time.Duration]time.Duration{-time.Hour: 2 * time.Minute, 0: 2 * time.Minute, time.Second: 2 * time.Minute, 90 * time.Minute: time.Hour} {
		src := &fakeReviewsSource{queries: []int{0}, reads: []func() (readmodel.Others, error){ok}}
		ctx, cancel := context.WithCancel(context.Background())
		w := NewReviewsWatch(src, in, fixedClock{reviewsAt})
		var got time.Duration
		w.sleep = func(_ context.Context, d time.Duration) error { got = d; cancel(); return context.Canceled }
		_ = w.Run(ctx, func(readmodel.EventLine) error { return nil }, func(termsafe.Text) {})
		cancel()
		if got != want {
			t.Errorf("requested %v: slept %v, want %v", in, got, want)
		}
	}
}

// An error of the writer ends the watch with it, even in the middle of a reading's lines.
func TestAttackReviewsWatchEmitErrorEnds(t *testing.T) {
	t.Parallel()
	base := othersOf(nil, nil, "acme/api")
	var prs []readmodel.OtherPR
	for i := 1; i <= 5; i++ {
		prs = append(prs, otherPR("acme/api", i, "none"))
	}
	src := &fakeReviewsSource{queries: []int{1}, reads: []func() (readmodel.Others, error){
		func() (readmodel.Others, error) { return base, nil },
		func() (readmodel.Others, error) { return othersOf(prs, nil, "acme/api"), nil }}}
	w := NewReviewsWatch(src, ReviewsIntervalDefault, fixedClock{reviewsAt})
	w.sleep = func(context.Context, time.Duration) error { return nil }
	boom := errors.New("pipe closed")
	n := 0
	err := w.Run(context.Background(), func(readmodel.EventLine) error {
		n++
		if n == 2 {
			return boom
		}
		return nil
	}, func(termsafe.Text) {})
	if !errors.Is(err, boom) || n != 2 {
		t.Fatalf("err = %v after %d lines", err, n)
	}
}

// A reading that fails (other than the limit) between good ones: a warning once while it
// lasts, and what was seen before it is kept (nothing printed again).
func TestAttackReviewsWatchErrorKeepsSeen(t *testing.T) {
	t.Parallel()
	good := func() (readmodel.Others, error) {
		return othersOf([]readmodel.OtherPR{otherPR("acme/api", 7, "direct")}, nil, "acme/api"), nil
	}
	bad := func() (readmodel.Others, error) {
		return readmodel.Others{}, errors.New("HTTP 502\nbad\x1b[31m gateway")
	}
	src := &fakeReviewsSource{queries: []int{1}, reads: []func() (readmodel.Others, error){good, bad, bad, good}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := NewReviewsWatch(src, ReviewsIntervalDefault, fixedClock{reviewsAt})
	n := 0
	w.sleep = func(context.Context, time.Duration) error {
		if n++; n >= 4 {
			return context.Canceled
		}
		return nil
	}
	var warned []termsafe.Text
	var lines []readmodel.EventLine
	_ = w.Run(ctx, func(l readmodel.EventLine) error { lines = append(lines, l); return nil }, func(t termsafe.Text) { warned = append(warned, t) })
	if len(lines) != 0 || len(warned) != 1 {
		t.Fatalf("lines %v, warned %v", lineKinds(lines), warned)
	}
	if strings.IndexFunc(string(warned[0]), func(r rune) bool { return r == '\x1b' }) >= 0 {
		t.Errorf("warning has an escape: %q", warned[0])
	}
}
