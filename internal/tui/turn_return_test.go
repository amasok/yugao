package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
)

// Taking the turn back to go on with P, S and s, and the notices of the turn coming back
// (#254, openspec/changes/archive/2026-12-24-turn-return design.md 1・4 章).

// turnPub makes the confirmation screens, counting them (err: none opens).
type turnPub struct {
	Publisher
	made []string
	err  error
}

func (p *turnPub) Prepare(_ context.Context, _ actor.Actor, id string, _ bool) (readmodel.PublishPreview, error) {
	p.made = append(p.made, "publish")
	return readmodel.PublishPreview{ChangeID: id}, p.err
}

func (p *turnPub) PrepareRespond(_ context.Context, _ actor.Actor, id string, _ bool) (readmodel.RespondPreview, error) {
	p.made = append(p.made, "respond")
	return readmodel.RespondPreview{ChangeID: id}, p.err
}

func (p *turnPub) SendList(_ context.Context, _ actor.Actor, id string) (readmodel.SendList, error) {
	p.made = append(p.made, "send")
	return readmodel.SendList{ChangeID: id}, p.err
}

func (p *turnPub) PrepareReview(_ context.Context, _ actor.Actor, id string, _ bool) (readmodel.ReviewPreview, error) {
	p.made = append(p.made, "review")
	return readmodel.ReviewPreview{ChangeID: id}, p.err
}

type turnFix struct {
	m   *Model
	q   *fakeQuery
	c   *fakeChange
	pub *turnPub
	th  string // the thread the agent has not answered
	now time.Time
}

// newTurnFix is the overview of a change on the agent's turn (round 1), handed over with one
// thread 12 minutes ago. edit is put on the change before it is read.
func newTurnFix(t *testing.T, l i18n.Lang, edit func(*fakeChange)) *turnFix {
	t.Helper()
	f := &turnFix{pub: &turnPub{}}
	f.m, f.c = viewModel(t, func(o *Options) {
		f.q = o.Query.(*fakeQuery)
		o.Review, o.Publish, o.Lang = f.q.writes(), f.pub, l
		o.Now = func() time.Time { return f.now }
	})
	th, _, err := f.q.writes().StartThread(context.Background(), me, app.CommentInput{Change: f.c.ov.ID, Body: "ここは?"})
	if err != nil {
		t.Fatal(err)
	}
	f.th = string(th.ID)
	r, err := f.q.writes().HandOff(context.Background(), me, f.c.ov.ID)
	if err != nil {
		t.Fatal(err)
	}
	f.now = r.HandedOffAt.Add(12*time.Minute + time.Second)
	if edit != nil {
		f.q.write(f.c.ov.ID, edit)
	}
	navPump(f.m, f.m.reload())
	if f.m.ov.Turn != "agent" || f.m.ov.Round != 1 {
		t.Fatalf("turn %s, round %d", f.m.ov.Turn, f.m.ov.Round)
	}
	return f
}

func (f *turnFix) turn() string { return f.q.fakeOverview(f.c.ov.ID).Turn }

func (f *turnFix) question() string {
	if f.m.confirm == nil {
		return ""
	}
	return f.m.confirm.text
}

// asState makes the fake's change one after its pull request, or another person's.
func asState(role, state string) func(*fakeChange) {
	return func(c *fakeChange) {
		c.ov.Role, c.ov.State, c.ov.PRNumber = role, state, 7
		ch := c.change()
		ch.Role, ch.State = "mine", "published" // (what the fake writes on)
		if role == "theirs" {
			ch.Role, ch.State = "theirs", "open"
			gh := askGHThread("th_gh", 3, "carol", "", false) // (GitHub's threads count here)
			gh.NeedsAgent = true
			c.ov.Threads = append(c.ov.Threads, gh)
		}
	}
}

func TestAskTakeBack(t *testing.T) {
	t.Parallel()
	const (
		jaP = "エージェントの番です (12 分前に渡した ・ 返事待ち 1)。取り戻して、PR を出す確認の画面を開きますか (y/N)"
		jaS = "エージェントの番です (12 分前に渡した ・ 返事待ち 1)。取り戻して、送る確認の画面を開きますか (y/N)"
	)
	for _, tc := range []struct {
		name, key, ask, screen string
		lang                   i18n.Lang
		edit                   func(*fakeChange)
	}{
		{"publish", "P", jaP, "send", i18n.Ja, nil},
		{"publish S", "S", jaP, "send", i18n.Ja, nil},
		{"publish en", "P", "it is the agent's turn (handed over 12m ago, 1 awaiting). Take it back and open the screen to publish? (y/N)", "send", i18n.En, nil},
		{"replies", "S", jaS, "send", i18n.Ja, asState("mine", "published")},
		{"replies en", "S", "it is the agent's turn (handed over 12m ago, 1 awaiting). Take it back and open the screen to send? (y/N)", "send", i18n.En, asState("mine", "published")},
		{"review", "S", jaS, "send", i18n.Ja, asState("theirs", "open")},
	} {
		for _, yes := range []string{"y", "Y"} {
			t.Run(tc.name+" "+yes, func(t *testing.T) {
				t.Parallel()
				f := newTurnFix(t, tc.lang, tc.edit)
				pumpKeys(f.m, tc.key)
				if got := f.question(); got != tc.ask {
					t.Fatalf("asked %q\nwant  %q", got, tc.ask)
				}
				if f.turn() != "agent" || len(f.pub.made) != 0 {
					t.Fatalf("before the answer: turn %s, screens %v", f.turn(), f.pub.made)
				}
				pumpKeys(f.m, yes)
				if f.turn() != "user" || !slices.Equal(f.pub.made, []string{tc.screen}) {
					t.Fatalf("turn %s, screens %v (%q)", f.turn(), f.pub.made, f.m.status)
				}
				if _, ok := f.m.top().(*overviewView); ok {
					t.Error("the confirmation screen is not on show")
				}
				if f.m.banner != "" {
					t.Errorf("its own taking back told of: %q", f.m.banner)
				}
			})
		}
		t.Run(tc.name+" no", func(t *testing.T) {
			t.Parallel()
			f := newTurnFix(t, tc.lang, tc.edit)
			pumpKeys(f.m, tc.key, "n")
			if f.turn() != "agent" || len(f.pub.made) != 0 || f.m.status != tCancelled.In(tc.lang) {
				t.Errorf("turn %s, screens %v, said %q", f.turn(), f.pub.made, f.m.status)
			}
		})
	}
}

// The whole question shows, folded where the screen is narrower than it, with the keys and
// the screen's height kept; a low screen keeps its end.
func TestAskTakeBackFolded(t *testing.T) {
	t.Parallel()
	for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
		for _, key := range []string{"P", "s", "S"} {
			for _, size := range [][2]int{{60, 24}, {80, 24}, {100, 30}, {200, 30}, {40, 9}, {40, 6}} {
				for _, mark := range []string{"", "g 別の変更"} {
					var edit func(*fakeChange)
					if key == "S" {
						edit = asState("mine", "published")
					}
					f := newTurnFix(t, l, edit)
					f.m.width, f.m.height = size[0], size[1]
					pumpKeys(f.m, key)
					f.m.remote.mark = mark
					f.m.confirmNote = tConfirmWait.In(l)
					want := oneLine(f.m.confirmNote + "  " + f.question())
					lines := strings.Split(ansi.Strip(f.m.render()), "\n")
					name := fmt.Sprint(l, " ", key, " ", size, " ", mark)
					if len(lines) != size[1] {
						t.Errorf("%s: %d lines", name, len(lines))
					}
					for _, line := range lines {
						if cellWidth(line) > size[0] {
							t.Errorf("%s: wider than the screen: %q", name, line)
						}
					}
					if !strings.HasPrefix(lines[len(lines)-1], " T ") {
						t.Errorf("%s: no keys: %q", name, lines[len(lines)-1])
					}
					if size[1] == 6 {
						continue // (one line only)
					}
					asked := f.m.questionLines()
					first := len(lines) - 1 - len(asked)
					shown := strings.Join(lines[first:len(lines)-1], "")
					if !strings.Contains(lines[len(lines)-2], "(y/N)") {
						t.Errorf("%s: no answers:\n%s", name, strings.Join(lines, "\n"))
					}
					squeeze := func(s string) string { return strings.ReplaceAll(s, " ", "") }
					if size[1] > 9 && !strings.HasPrefix(squeeze(shown), squeeze(want)) {
						t.Errorf("%s: %q, want %q", name, shown, want)
					}
				}
			}
		}
	}
}

// What stands in the way besides the turn is said without asking, the turn kept.
func TestAskTakeBackNotAsked(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, key, says string
		edit            func(*fakeChange)
	}{
		{"PR closed", "S", app.ErrPRNotOpen.Error(), func(c *fakeChange) {
			asState("mine", "published")(c)
			c.ov.GH = &readmodel.GHBoard{State: "CLOSED"}
		}},
		{"nothing to hand", "s", tOvHandNothing.In(i18n.Ja), func(c *fakeChange) { c.dom = nil }},
		{"hand, PR closed", "s", app.ErrPRNotOpen.Error(), func(c *fakeChange) {
			asState("mine", "published")(c)
			c.ov.GH = &readmodel.GHBoard{State: "CLOSED"}
		}},
		{"hand, closed", "s", tNotOpen.In(i18n.Ja), func(c *fakeChange) { c.ov.State, c.change().State = "closed", "closed" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newTurnFix(t, i18n.Ja, tc.edit)
			pumpKeys(f.m, tc.key)
			if f.question() != "" || f.m.status != tc.says || f.turn() != "agent" || len(f.pub.made) != 0 {
				t.Errorf("asked %q, said %q, turn %s, screens %v", f.question(), f.m.status, f.turn(), f.pub.made)
			}
		})
	}
}

// An approval not finished is followed, or given up, whoever's turn it is: S opens the list
// of what to send without asking, and the turn stays (send-all design-entry.md 1 章).
func TestAskTakeBackNotToFollow(t *testing.T) {
	t.Parallel()
	for _, state := range []string{"pending", "held"} {
		f := newTurnFix(t, i18n.Ja, func(c *fakeChange) {
			asState("mine", "published")(c)
			c.ov.Outbox = []readmodel.PublishOp{{Approval: string(outbox.ApprovalEdit), Kind: string(outbox.KindUpdatePR), State: state}}
		})
		pumpKeys(f.m, "S")
		if f.question() != "" || f.turn() != "agent" || !onTop[*sendView](f.m) {
			t.Errorf("%s: asked %q, turn %s, on %T (%q)", state, f.question(), f.turn(), f.m.top(), f.m.status)
		}
	}
	// Before the pull request, and on another person's.
	for name, edit := range map[string]func(*fakeChange){"P": nil, "S": asState("theirs", "open")} {
		f := newTurnFix(t, i18n.Ja, func(c *fakeChange) {
			if edit != nil {
				edit(c)
			}
			c.ov.Outbox = []readmodel.PublishOp{{Kind: "push_branch", State: "pending"}}
		})
		pumpKeys(f.m, name)
		if f.question() != "" || f.turn() != "agent" || !onTop[*sendView](f.m) {
			t.Errorf("%s: asked %q, turn %s, on %T (%q)", name, f.question(), f.turn(), f.m.top(), f.m.status)
		}
	}
}

// A screen asked for from outside, and an item of the agent's group, do not ask.
func TestAskTakeBackNotFromTheAgent(t *testing.T) {
	t.Parallel()
	f := newTurnFix(t, i18n.Ja, asState("mine", "published"))
	f.m.remoteConfirm = "外から開きました"
	pumpKeys(f.m, "S")
	if f.question() != "" || f.turn() != "agent" || !f.m.isErr || f.m.status != app.ErrAgentTurnRespond.Error() {
		t.Errorf("from outside: asked %q, said %q, turn %s", f.question(), f.m.status, f.turn())
	}
	f = newTurnFix(t, i18n.Ja, nil)
	f.m.opt.Sync = noAutoLink{}
	f.m.remoteConfirm = "外から開きました"
	pumpKeys(f.m, "P")
	if f.question() != "" || f.turn() != "agent" || f.m.status != app.ErrAgentTurnPublish.Error() || f.m.remoteConfirm != "" {
		t.Errorf("P from outside: asked %q, said %q, turn %s", f.question(), f.m.status, f.turn())
	}
	for _, tc := range []struct {
		kind string
		edit func(*fakeChange)
		says error
	}{
		{readmodel.ScreenPublish, nil, app.ErrAgentTurnPublish},
		{readmodel.ScreenRespond, asState("mine", "published"), app.ErrAgentTurnRespond},
	} {
		for _, open := range []bool{true, false} { // the change open already, or read first
			f := newTurnFix(t, i18n.Ja, tc.edit)
			f.m.opt.Sync = noAutoLink{} // (P looks for the head's pull request first)
			id := f.c.ov.ID
			g := &groupView{opened: map[int]bool{}, scr: &readmodel.GroupScreen{Items: []readmodel.GroupItemView{{N: 1, ChangeID: id, Kind: tc.kind}}}}
			if !open {
				f.m.changeID, f.m.ov = "", nil
			}
			navPump(f.m, g.enterItem(f.m))
			if f.question() != "" || f.turn() != "agent" || f.m.status != tc.says.Error() || f.m.fromGroup {
				t.Errorf("%s (open %v): asked %q, said %q, turn %s", tc.kind, open, f.question(), f.m.status, f.turn())
			}
			pumpKeys(f.m, readmodel.ScreenKey(tc.kind))
			if f.question() == "" {
				t.Errorf("%s: the user's own key does not ask after it", tc.kind)
			}
		}
	}
}

// What happened between the question and y: the turn came back (goes on, and the next
// request is told of), or it was handed over again (refused and read again).
func TestAskTakeBackMovedMeanwhile(t *testing.T) {
	t.Parallel()
	f := newTurnFix(t, i18n.Ja, nil)
	id := f.c.ov.ID
	pumpKeys(f.m, "P")
	f.q.agentSays(t, f.th)
	pumpKeys(f.m, "y")
	if !slices.Equal(f.pub.made, []string{"send"}) || len(f.m.tookBack) != 0 || f.m.isErr {
		t.Errorf("come back: screens %v, marks %v, said %q", f.pub.made, f.m.tookBack, f.m.status)
	}
	if ov := f.q.fakeOverview(id); !ov.Returned {
		t.Error("the round that came back by itself was written over")
	}

	f = newTurnFix(t, i18n.Ja, nil)
	pumpKeys(f.m, "P")
	w := f.q.writes()
	if err := w.TakeBack(context.Background(), me, id); err != nil {
		t.Fatal(err)
	}
	if _, err := w.HandOff(context.Background(), me, id); err != nil {
		t.Fatal(err)
	}
	pumpKeys(f.m, "y")
	if f.turn() != "agent" || len(f.pub.made) != 0 || f.m.status != app.ErrRoundMoved.Error() || f.m.ov.Round != 2 {
		t.Errorf("handed again: turn %s, screens %v, said %q, round %d", f.turn(), f.pub.made, f.m.status, f.m.ov.Round)
	}
}

// The screen that does not open leaves the turn the user's and says why; gone to another
// change, no screen opens.
func TestAskTakeBackNoScreen(t *testing.T) {
	t.Parallel()
	f := newTurnFix(t, i18n.Ja, nil)
	f.pub.err = errors.New("not logged in")
	pumpKeys(f.m, "P", "y")
	if f.turn() != "user" || !strings.Contains(f.m.status, "not logged in") {
		t.Errorf("turn %s, said %q", f.turn(), f.m.status)
	}

	f = newTurnFix(t, i18n.Ja, nil)
	pumpKeys(f.m, "P")
	cmd := keyCmd(f.m, "y")
	f.m.changeID = "chg_other"
	navPump(f.m, cmd)
	if f.turn() != "user" || len(f.pub.made) != 0 {
		t.Errorf("gone: turn %s, screens %v", f.turn(), f.pub.made)
	}
}

// Without the time of the hand-off the question leaves it out.
func TestAskTakeBackNoTime(t *testing.T) {
	t.Parallel()
	for key, want := range map[string]string{
		"P": "エージェントの番です (返事待ち 1)。取り戻して、PR を出す確認の画面を開きますか (y/N)",
		"s": "エージェントの番です。取り戻して、エージェントの返事を待つスレッド 1 件を渡し直しますか (y/N)",
	} {
		f := newTurnFix(t, i18n.Ja, nil)
		f.m.ov.HandedOffAt = time.Time{}
		keyCmd(f.m, key)
		if got := f.question(); got != want {
			t.Errorf("%s: %q", key, got)
		}
	}
}

// s hands over again after asking, with what is left out told as in the plain question.
func TestAskTakeBackHandAgain(t *testing.T) {
	t.Parallel()
	for l, want := range map[i18n.Lang]string{
		i18n.Ja: "エージェントの番です (12 分前に渡した)。取り戻して、エージェントの返事を待つスレッド 1 件を渡し直しますか (y/N)",
		i18n.En: "it is the agent's turn (handed over 12m ago). Take it back and hand over 1 thread awaiting the agent again? (y/N)",
	} {
		f := newTurnFix(t, l, nil)
		pumpKeys(f.m, "s")
		if got := f.question(); got != want {
			t.Errorf("asked %q\nwant  %q", got, want)
		}
		pumpKeys(f.m, "y")
		if ov := f.q.fakeOverview(f.c.ov.ID); ov.Turn != "agent" || ov.Round != 2 || f.m.status != tHandedOff.In(l) || f.m.banner != "" {
			t.Errorf("turn %s, round %d, said %q, banner %q", ov.Turn, ov.Round, f.m.status, f.m.banner)
		}
	}
	f := newTurnFix(t, i18n.Ja, func(c *fakeChange) {
		asState("mine", "published")(c)
		gh := askGHThread("th_gh", 3, "bot", "hold", false)
		gh.GitHub.Held, gh.GitHub.Hold, gh.GitHub.HoldReason = true, "auto", "bot"
		c.ov.Threads = append(c.ov.Threads, gh)
	})
	pumpKeys(f.m, "s")
	if got := f.question(); !strings.Contains(got, "(渡さない: bot 1 件。渡すならスレッドで n)") || !strings.HasPrefix(got, "エージェントの番です (12 分前に渡した)。") {
		t.Errorf("kept back: %q", got)
	}
}

// The two notices: the turn came back by itself, then the request; one's own taking back
// tells of neither and hides no later one.
func TestBannerReturned(t *testing.T) {
	t.Parallel()
	for l, want := range map[i18n.Lang][2]string{
		i18n.Ja: {"エージェントの返事待ちが無くなりました。あなたの番です (ラウンド 1) ─ feat/x", "エージェントがレビューを頼みました (ラウンド 1) ─ feat/x"},
		i18n.En: {"nothing awaits the agent any more; it is your turn (round 1) ─ feat/x", "the agent asked for a review (round 1) ─ feat/x"},
	} {
		f := newTurnFix(t, l, nil)
		f.q.agentSays(t, f.th)
		navPump(f.m, f.m.reload())
		if f.m.banner != want[0] || f.m.ov.Turn != "user" {
			t.Errorf("come back: %q", f.m.banner)
		}
		f.m.banner = ""
		navPump(f.m, f.m.reload())
		if f.m.banner != "" {
			t.Errorf("told twice: %q", f.m.banner)
		}
		f.q.requestReview(f.c.ov.ID, "答えました")
		navPump(f.m, f.m.reload())
		if f.m.banner != want[1] {
			t.Errorf("requested: %q", f.m.banner)
		}
	}
	f := newTurnFix(t, i18n.Ja, nil)
	pumpKeys(f.m, "P", "y", "esc", "s", "y")
	if f.m.banner != "" || f.turn() != "agent" {
		t.Fatalf("banner %q, turn %s (%q)", f.m.banner, f.turn(), f.m.status)
	}
	f.q.requestReview(f.c.ov.ID, "見て")
	navPump(f.m, f.m.reload())
	if !strings.HasPrefix(f.m.banner, "エージェントがレビューを頼みました") {
		t.Errorf("the request after a take-back: %q", f.m.banner)
	}
}

// agentSays is the agent's answer to thread id in the conversation.
func (q *fakeQuery) agentSays(t *testing.T, id string) {
	t.Helper()
	if _, err := q.writes().Say(context.Background(), agent, app.SayInput{Thread: id, Body: "答えます"}); err != nil {
		t.Fatal(err)
	}
}
