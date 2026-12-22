package app

import (
	"context"
	"errors"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// lcsLen is the length of a and b's longest common subsequence, the slow plain way.
func lcsLen(a, b []string) int {
	t := make([][]int, len(a)+1)
	for i := range t {
		t[i] = make([]int, len(b)+1)
	}
	for i := range a {
		for j := range b {
			if a[i] == b[j] {
				t[i+1][j+1] = t[i][j] + 1
			} else {
				t[i+1][j+1] = max(t[i][j+1], t[i+1][j])
			}
		}
	}
	return t[len(a)][len(b)]
}

// The script of myers makes a into b, as short as can be; one line short of what it needs
// is told apart.
func TestMyers(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(257, 1))
	text := func() []string {
		out := make([]string, r.IntN(14))
		for i := range out {
			out[i] = string(rune('a' + r.IntN(4)))
		}
		return out
	}
	for range 3000 {
		a, b := text(), text()
		need := len(a) + len(b) - 2*lcsLen(a, b)
		ops, ok := myers(a, b, need)
		if !ok {
			t.Fatalf("%q → %q: not within %d", a, b, need)
		}
		var before, after []string
		i, j, changed := 0, 0, 0
		for _, op := range ops {
			switch op {
			case '-':
				before, i, changed = append(before, a[i]), i+1, changed+1
			case '+':
				after, j, changed = append(after, b[j]), j+1, changed+1
			default:
				if a[i] != b[j] {
					t.Fatalf("%q → %q: %q keeps two lines not the same", a, b, ops)
				}
				before, after, i, j = append(before, a[i]), append(after, b[j]), i+1, j+1
			}
		}
		if strings.Join(before, "") != strings.Join(a, "") || strings.Join(after, "") != strings.Join(b, "") || changed != need {
			t.Fatalf("%q → %q: %q (%d changed, want %d)", a, b, ops, changed, need)
		}
		if _, ok := myers(a, b, need-1); ok && need > 0 {
			t.Fatalf("%q → %q: done within %d", a, b, need-1)
		}
	}
}

// versionOf is n lines, each its number after p.
func versionOf(p string, n int) string {
	out := make([]string, n)
	for i := range out {
		out[i] = p + strconv.Itoa(i)
	}
	return strings.Join(out, "\n")
}

// The limits of the diff of two versions: 2,000 lines each and 500 lines changed are drawn,
// one more is not; the largest texts are told at once.
func TestVersionLinesLimits(t *testing.T) {
	t.Parallel()
	long := versionOf("l", maxVersionLines)
	if ls, n, big := versionLines(long, long+"x"); big || n != 2 || len(ls) != maxVersionLines+1 {
		t.Errorf("2,000 lines: %d lines, %d changed, too big %v", len(ls), n, big)
	}
	for name, v := range map[string][2]string{
		"before too long": {long + "\n", "a"},
		"after too long":  {"a", long + "\n"},
		"64 KiB of lines": {strings.Repeat("a\n", 32<<10), strings.Repeat("b\n", 32<<10)},
		"501 changed":     {versionOf("a", 250), versionOf("b", 251)},
	} {
		if ls, n, big := versionLines(v[0], v[1]); !big || ls != nil || n != 0 {
			t.Errorf("%s: %d lines, %d changed, too big %v", name, len(ls), n, big)
		}
	}
	if _, n, big := versionLines(versionOf("a", 250), versionOf("b", 250)); big || n != 500 {
		t.Errorf("500 changed: %d, too big %v", n, big)
	}
	// One line of 64 KiB, as long as a text can be.
	if _, n, big := versionLines(strings.Repeat("a", 64<<10), strings.Repeat("a", 64<<10-1)); big || n != 2 {
		t.Errorf("a long line: %d changed, too big %v", n, big)
	}
	start := time.Now()
	versionLines(versionOf("a", maxVersionLines), versionOf("b", maxVersionLines))
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("the worst pair took %v", d)
	}
}

// VersionDiff compares a version with the one kept before it, of the kind asked, for the
// user only; the texts come terminal-safe.
func TestVersionDiff(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f, id := localTalk(t)
	if _, err := f.query.VersionDiff(ctx, pubUser, id, review.ProposalPlan, 1); !errors.Is(err, ErrNoVersionBefore) {
		t.Errorf("no plan: %v", err)
	}
	for _, body := range []string{"一\n二", "一\n三\x1b[2J", "一\n三\n四"} {
		if err := f.putPlan(t, pubMCP, id, body); err != nil {
			t.Fatal(err)
		}
	}
	got, err := f.query.VersionDiff(ctx, pubUser, id, review.ProposalPlan, 3)
	if err != nil || got.From != 2 || got.To != 3 || !got.Older || got.TooBig || got.Kind != "plan" {
		t.Fatalf("v3 = %+v %v", got, err)
	}
	got, err = f.query.VersionDiff(ctx, pubUser, id, review.ProposalPlan, 2)
	if err != nil || got.From != 1 || got.Older || got.Changed != 2 {
		t.Fatalf("v2 = %+v %v", got, err)
	}
	want := []readmodel.EditLine{{Op: " ", Text: "一"}, {Op: "-", Text: "二"}}
	if len(got.Lines) != 3 || got.Lines[0] != want[0] || got.Lines[1] != want[1] || got.Lines[2].Op != "+" ||
		!termsafe.Safe(got.Lines[2].Text.String()) || !strings.HasPrefix(got.Lines[2].Text.String(), "三") {
		t.Errorf("v2's lines = %+v", got.Lines)
	}
	for _, v := range []int{1, 4, 0, -1} {
		if _, err := f.query.VersionDiff(ctx, pubUser, id, review.ProposalPlan, v); !errors.Is(err, ErrNoVersionBefore) {
			t.Errorf("v%d: %v", v, err)
		}
	}
	if _, err := f.query.VersionDiff(ctx, pubUser, id, review.ProposalReply, 2); !errors.Is(err, ErrNoVersionBefore) {
		t.Errorf("the reply's: %v", err)
	}
	if _, err := f.query.VersionDiff(ctx, pubMCP, id, review.ProposalPlan, 2); !errors.Is(err, ErrThreadNotFound) {
		t.Errorf("an agent's: %v", err)
	}
	if _, err := f.query.VersionDiff(ctx, pubUser, "th_none", review.ProposalPlan, 2); !errors.Is(err, ErrThreadNotFound) {
		t.Errorf("no thread: %v", err)
	}
}

// A GitHub thread's talk as the screens tell of it (design-respond.md 3.6): the user's word
// is awaited until an agent answers it, and a request taken names its threads. Accepting its
// plan wakes the agent waiting on the conversation, as a local thread's does.
func TestGitHubThreadTalk(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	f.clock.tick = time.Second
	id := f.lineThread(t).ID
	want := func(when string, asked, working bool) {
		t.Helper()
		th := f.thread(t, id)
		if th.AskedAt.IsZero() == asked || th.AgentWorking != working {
			t.Errorf("%s: asked at %v, working %v; want %v, %v", when, th.AskedAt, th.AgentWorking, asked, working)
		}
		ov, err := f.query.Overview(ctx, pubUser, f.change)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range ov.Threads {
			if o.ID == id && (!o.AskedAt.Equal(th.AskedAt) || o.AgentWorking != working) {
				t.Errorf("%s: the overview's %v, %v", when, o.AskedAt, o.AgentWorking)
			}
		}
	}
	if _, err := f.review.HandOff(ctx, pubUser, f.change); err != nil {
		t.Fatal(err)
	}
	want("handed off", false, false)
	if _, err := f.review.Say(ctx, pubUser, SayInput{Change: f.change, Thread: id, Body: "どう直す?", Show: true}); err != nil {
		t.Fatal(err)
	}
	want("asked", true, false)
	if err := f.putPlan(t, pubMCP, id, "こう直します"); err != nil {
		t.Fatal(err)
	}
	want("a plan put", false, false)

	req, err := f.review.Request(ctx, pubUser, RequestInput{Change: f.change, Kind: string(review.RequestReply), Threads: []string{id}})
	if err != nil {
		t.Fatal(err)
	}
	want("requested", false, false)
	if _, err := f.review.Take(ctx, pubMCP, req.ID); err != nil {
		t.Fatal(err)
	}
	want("taken", false, true)
	if _, err := f.review.Cancel(ctx, pubUser, req.ID); err != nil {
		t.Fatal(err)
	}
	want("canceled", false, false)

	ms, err := f.query.Messages(ctx, pubMCP, f.change, "")
	if err != nil {
		t.Fatal(err)
	}
	ch := f.waitAsync(ms.Cursor, 10*time.Second)
	time.Sleep(200 * time.Millisecond)
	if _, err := f.review.AcceptPlan(ctx, pubUser, "", id, "こう直します", 1); err != nil {
		t.Fatal(err)
	}
	a := <-ch
	if a.err != nil || a.res.Status != readmodel.MessagesSaid || len(a.res.Messages) != 1 {
		t.Fatalf("wait = %+v %v", a.res, a.err)
	}
	if m := a.res.Messages[0]; m.Kind != "accepted" || m.Thread != id || m.ProposalKind != "plan" {
		t.Errorf("the record = %+v", m)
	}
	want("accepted", false, false)
}

// A proposal answers the user's word for good (3.6): thrown away, edited or sent, the word
// before it does not read as awaited again; a word after it does.
func TestGitHubThreadTalkProposalGone(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	f.clock.tick = time.Second
	id := f.lineThread(t).ID
	must := func(_ any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	want := func(when string, asked bool) {
		t.Helper()
		if th := f.thread(t, id); th.AskedAt.IsZero() == asked {
			t.Errorf("%s: asked at %v, want asked %v", when, th.AskedAt, asked)
		}
	}
	ask := func() {
		t.Helper()
		must(f.review.Say(ctx, pubUser, SayInput{Change: f.change, Thread: id, Body: "どう直す?", Show: true}))
		want("asked", true)
	}
	must(f.review.HandOff(ctx, pubUser, f.change))

	ask()
	must(nil, f.putPlan(t, pubMCP, id, "こう直します"))
	must(nil, f.review.DiscardPlan(ctx, pubUser, id, 1))
	want("the plan thrown away", false)

	ask()
	must(nil, f.putPlan(t, pubMCP, id, "別の直し方"))
	must(f.review.EditPlan(ctx, pubUser, "", id, 2, "直した案"))
	want("the plan edited", false)
	must(nil, f.review.DiscardAcceptedPlan(ctx, pubUser, id, 2))
	want("the plan edited thrown away", false)

	ask()
	must(f.review.DraftReply(ctx, pubMCP, id, "捨てる返信"))
	must(nil, f.review.Discard(ctx, pubUser, id, 1))
	want("the reply thrown away", false)

	ask()
	must(f.review.DraftReply(ctx, pubMCP, id, "直しました"))
	must(f.review.AcceptSeen(ctx, pubUser, id, "直しました", 2))
	want("the reply accepted", false)
	must(nil, f.review.TakeBack(ctx, pubUser, f.change))
	f.approveRespond(t, false)
	f.send(t)
	if th := f.thread(t, id); th.Draft() != nil || mineIn(th) != 1 {
		t.Fatalf("setup: not sent: %+v", th)
	}
	want("the reply sent", false)
	ask()
}

// Taking a proposal of before the user's word does not answer it (#274): the thread waits for
// the agent until the agent answers, whatever the user does to the proposal.
func TestGitHubThreadTalkOldProposalTaken(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := publishedReviewed(t, false)
	f.clock.tick = time.Second
	id := f.lineThread(t).ID
	must := func(_ any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	want := func(when string, asked bool) {
		t.Helper()
		if th := f.thread(t, id); th.AskedAt.IsZero() == asked {
			t.Errorf("%s: asked at %v, want asked %v", when, th.AskedAt, asked)
		}
	}
	ask := func() {
		t.Helper()
		must(f.review.Say(ctx, pubUser, SayInput{Change: f.change, Thread: id, Body: "なぜ?", Show: true}))
		want("asked", true)
	}
	must(f.review.HandOff(ctx, pubUser, f.change))

	must(f.review.DraftReply(ctx, pubMCP, id, "直しました"))
	ask()
	must(f.review.AcceptSeen(ctx, pubUser, id, "直しました", 1))
	want("the old reply accepted", true)
	must(f.review.Say(ctx, pubMCP, SayInput{Change: f.change, Thread: id, Body: "こういう訳です"}))
	want("the agent answered", false)

	must(nil, f.putPlan(t, pubMCP, id, "こう直します"))
	ask()
	must(f.review.EditPlan(ctx, pubUser, "", id, 1, "直した案"))
	want("the old plan edited", true)
}
