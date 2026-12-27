package webui

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// One pull request over one of the user's own in the browser, put in a stack of GitHub's with
// it or not (openspec/changes/archive/2026-12-26-stack-add-one design.md 6 章), through the real store and git
// and the fake GitHub.

// oneWeb is layeredWeb with feat/x published as #1; stacked: it is the stack 9.
func oneWeb(t *testing.T, stacked bool) *layersWeb { t.Helper(); return oneWebOf(t, stacked) }

func oneWebOf(t *testing.T, stacked bool, opts ...func(*Options)) *layersWeb {
	t.Helper()
	f := layeredWeb(t, opts...)
	id := ""
	for _, s := range f.screens().Screens {
		if s.Change == f.ids[0] && s.Screen.Kind == readmodel.ScreenPublish {
			id = s.ID
		}
	}
	f.approveAt(readmodel.ScreenPublish, id, 0)
	f.pulls.EditReview(1, func(r *fakegithub.ReviewData) { r.HeadOID = f.repo.OID("feat/x") })
	if stacked {
		f.pulls.SetStack(1, &fakegithub.Stack{Number: 9, Size: 1, Position: 1, Base: "main"})
	}
	f.hcRefresh()
	return f
}

// one is the screen's stack, of one layer.
func (f *layersWeb) one() *readmodel.WebPublishStack {
	f.t.Helper()
	sc := f.screen()
	if !sc.WebApprovable || sc.Screen.Choices == nil || sc.Screen.Choices.Publish == nil || len(sc.Screen.Choices.Publish.Layers) != 1 {
		f.t.Fatalf("screen = %+v", sc)
	}
	return sc.Screen.Choices.Publish
}

func (f *layersWeb) ask(choice string) {
	f.t.Helper()
	if _, err := f.s.Review.ProposeStack(bg, actor.AgentCLI, "", f.ids[1], app.ProposeStackInput{Choice: choice}); err != nil {
		f.t.Fatal(err)
	}
	f.hcRefresh()
}

// approveOne approves the screen at its picks: the dialog's answer and the result.
func (f *layersWeb) approveOne() (beginItem, result) {
	f.t.Helper()
	b := f.beginNow(f.screen())
	if b.Items[0].Publish == nil {
		f.t.Fatalf("the dialog has no stack: %+v", b.Items[0])
	}
	code, out := f.finish(b)
	if code != http.StatusOK || len(out.Results) != 1 || !out.Results[0].Approved {
		f.t.Fatalf("finish = %d %+v", code, out)
	}
	return b.Items[0], out.Results[0]
}

// In at first on top of a stack and out where one would be made, as in the TUI; the dialog
// and what GitHub is asked for are as picked.
func TestPublishOneInThePage(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		stacked, in, pick bool // GitHub has a stack; in at first; the user turns it
		sent              string
		asks              []fakegithub.StackMake
	}{
		"added":         {true, true, false, "送りました (PR #2。GitHub の stack にしました)", []fakegithub.StackMake{{AddTo: 9, Pulls: []int{2}}}},
		"taken out":     {true, true, true, "送りました (PR #2)", nil},
		"no new one":    {false, false, false, "送りました (PR #2)", nil},
		"a new one put": {false, false, true, "送りました (PR #2。GitHub の stack にしました)", []fakegithub.StackMake{{Pulls: []int{1, 2}}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := oneWeb(t, tc.stacked)
			ps := f.one()
			if !ps.CanStack || ps.Stack != tc.in || ps.AddTo > 0 != tc.stacked || !slices.Equal(ps.With, []int{1}) || ps.Size != 2 || ps.Advice != nil {
				t.Fatalf("stack = %+v", ps)
			}
			want := tc.in
			if tc.pick {
				want = !want
				before := f.screen()
				if code, out := f.pick(before.ID, before.Rev, map[string]any{"what": "stack", "on": want}); code != http.StatusOK || out.Screen.ApprovalFP == before.ApprovalFP {
					t.Fatalf("pick = %d %+v", code, out)
				}
			}
			it, r := f.approveOne()
			if it.Publish.Stack != want || it.Sends != 2 || !strings.Contains(r.Message, tc.sent) {
				t.Errorf("dialog %+v, result %+v", it.Publish, r)
			}
			asks := f.hub.Asks()
			if !slices.EqualFunc(asks, tc.asks, func(a, b fakegithub.StackMake) bool { return a.AddTo == b.AddTo && slices.Equal(a.Pulls, b.Pulls) }) {
				t.Errorf("asked %+v", asks)
			}
			if prs := f.pulls.List(); len(prs) != 2 || prs[1].Base != "feat/x" {
				t.Errorf("made %+v", prs)
			}
		})
	}
}

// An agent's proposal is the choice at first where it fits, and says why where it does not;
// the dialog has the same.
func TestPublishOneAsProposed(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		stacked  bool
		choice   string
		in, used bool
	}{
		"new":           {false, review.StackNew, true, true},
		"none":          {true, review.StackNone, false, true},
		"add":           {true, review.StackAdd, true, true},
		"add to none":   {false, review.StackAdd, false, false},
		"new where one": {true, review.StackNew, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := oneWeb(t, tc.stacked)
			f.ask(tc.choice)
			ps := f.one()
			if a := ps.Advice; a == nil || a.Choice != tc.choice || (a.Why == "") != tc.used || a.Kept || ps.Stack != tc.in {
				t.Fatalf("stack = %+v, advice %+v", ps, ps.Advice)
			}
			it, _ := f.approveOne()
			if a := it.Publish.Advice; a == nil || *a != *ps.Advice || it.Publish.Stack != tc.in {
				t.Errorf("dialog = %+v, %+v", it.Publish, a)
			}
			if n := len(f.hub.Asks()); (n == 1) != tc.in {
				t.Errorf("asked %d", n)
			}
		})
	}
}

// A proposal put, or a stack changed on GitHub, after the page drew the screen: what the user
// did not see is not approved.
func TestPublishOneChangedSinceShown(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(f *layersWeb){
		"a proposal": func(f *layersWeb) {
			if _, err := f.s.Review.ProposeStack(bg, actor.AgentCLI, "", f.ids[1], app.ProposeStackInput{Choice: review.StackNone}); err != nil {
				f.t.Fatal(err)
			}
		},
		// (of a choice the screen has already: only the words differ)
		"a proposal of the same": func(f *layersWeb) {
			if _, err := f.s.Review.ProposeStack(bg, actor.AgentCLI, "", f.ids[1], app.ProposeStackInput{Choice: review.StackAdd}); err != nil {
				f.t.Fatal(err)
			}
		},
		"the stack": func(f *layersWeb) { f.pulls.SetStack(1, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := oneWeb(t, true)
			sc := f.screen()
			change(f)
			f.now.add(RefreshGap)
			if _, b, body := f.beginAt(sc.Rev, sc.ID); b.Session != "" || len(b.Excluded) != 1 {
				t.Errorf("begin = %s", body)
			}
			if len(f.pulls.List()) != 1 || len(f.hub.Asks()) != 0 {
				t.Error("sent")
			}
		})
	}
}

// GitHub does not tell of the stack, in other words each time: the pull request is made all
// the same, and the screen says why it is not in one.
func TestPublishOneStackUnread(t *testing.T) {
	t.Parallel()
	f := oneWeb(t, true)
	f.fake.Fail("StackPulls", http.StatusBadGateway, "boom 1")
	f.hcRefresh()
	if ps := f.one(); ps.CanStack || ps.Stack || ps.Why.String() != "下の #1 の stack を GitHub から読めません" {
		t.Fatalf("stack = %+v", ps)
	}
	f.fake.Fail("StackPulls", http.StatusBadGateway, "boom 2")
	it, r := f.approveOne()
	if it.Publish.Stack || !strings.Contains(r.Message, "送りました (PR #2)") || len(f.pulls.List()) != 2 || len(f.hub.Asks()) != 0 {
		t.Errorf("dialog %+v, result %+v", it.Publish, r)
	}
}

// What kept the stack from being read is in the server's log, without what GitHub wrote.
func TestPublishOneStackUnreadLogged(t *testing.T) {
	t.Parallel()
	var buf syncBuf
	f := oneWebOf(t, true, func(o *Options) { o.Log = &buf })
	f.fake.Fail("StackPulls", http.StatusBadGateway, "secret-words")
	f.hcRefresh()
	f.one()
	if s := buf.String(); !strings.Contains(s, "stack を GitHub から読めません: github: HTTP 502") || strings.Contains(s, "secret-words") {
		t.Errorf("logged %q", s)
	}
}

// outsideError is an error in words of GitHub's, with what a log keeps of it.
type outsideError struct{}

func (outsideError) Error() string    { return "secret-words" }
func (outsideError) LogCause() string { return "github: HTTP 502" }

// The other lines of the log say what kept a screen from being made again, a link from being
// synced and an approval from being sent the same way; the page has the words.
func TestLogKeepsNoWordsFromOutside(t *testing.T) {
	t.Parallel()
	var buf syncBuf
	f, gh := silentFixture(t, func(o *Options) { o.Log = &buf })
	id := f.approvable(readmodel.ScreenPublish)
	gh.n.Store(1)
	if _, b := f.begin(id); b.Session != "" {
		t.Fatalf("begin = %+v", b)
	}
	// (the words have the address asked, or a proxy's)
	if s := buf.String(); !strings.HasSuffix(s, "): context deadline exceeded\n") || !strings.Contains(s, "画面を作り直せません") || strings.Contains(s, "http") {
		t.Errorf("made again: logged %q", s)
	}
	for name, tc := range map[string]struct {
		link       bool
		err        error
		line, page string
	}{
		"synced":      {true, &app.LinkedSyncError{Err: outsideError{}}, "取り込めません (acme/api feat/x): github: HTTP 502", "secret-words"},
		"sent":        {false, outsideError{}, "送れません: github: HTTP 502", "secret-words"},
		"the store's": {false, errors.New("store: /x/yugao.db is read-only"), "送れません: store: /x/yugao.db is read-only", "read-only"},
	} {
		var buf syncBuf
		c := newCross(t, func(o *Options) { o.Log = &buf })
		c.api.pub.link = tc.link
		c.api.pub.syncErr, c.api.pub.sendErr = tc.err, tc.err
		c.open("acme/api")
		_, b := c.begin(c.screenOf("acme/api").ID)
		_, out := c.finish(b)
		if r := resultOf(t, out, "acme/api"); !strings.Contains(r.Message, tc.page) {
			t.Errorf("%s: result = %+v", name, r)
		}
		if s := buf.String(); !strings.Contains(s, tc.line) || strings.Contains(s, "secret-words") {
			t.Errorf("%s: logged %q", name, s)
		}
	}
}

// The same of several layers published at once over that pull request, whose screen does not
// open then: as the list is read, and as one shown is approved.
func TestPublishLayersStackUnreadLogged(t *testing.T) {
	t.Parallel()
	var buf syncBuf
	f := oneWebOf(t, true, func(o *Options) { o.Log = &buf })
	f.repo.Git("checkout", "-q", "-b", "feat/z", "feat/y")
	f.repo.Write("z.txt", "a\n")
	f.repo.Commit("add z")
	f.repo.Git("checkout", "-q", "main")
	z, err := f.s.Review.StartReview(bg, actor.AgentCLI, app.StartInput{Head: "feat/z", Base: "feat/y", Title: "変更 z"})
	if err != nil {
		t.Fatal(err)
	}
	f.hcRefresh()
	sj := f.screens()
	sc := screenOf(t, sj, string(z.ID))
	if !sc.WebApprovable || sc.Screen.Choices.Publish == nil || len(sc.Screen.Choices.Publish.Layers) != 2 || sc.Screen.Choices.Publish.AddTo != 9 {
		t.Fatalf("screen = %+v", sc)
	}
	const line = "stack を GitHub から読めません: github: HTTP 502"
	f.fake.Fail("StackPulls", http.StatusBadGateway, "secret-words")
	f.now.add(RefreshGap)
	if _, b, body := f.beginAt(sc.Rev, sc.ID); b.Session != "" {
		t.Fatalf("begin = %s", body)
	}
	if s := buf.String(); strings.Count(s, line) != 1 {
		t.Errorf("approved: logged %q", s)
	}
	f.hcRefresh()
	if sc := screenOf(t, f.screens(), string(z.ID)); sc.Screen.Opens {
		t.Fatalf("screen = %+v", sc)
	}
	// (one of feat/y alone, one of both)
	if s := buf.String(); strings.Count(s, line) != 3 || strings.Contains(s, "secret-words") {
		t.Errorf("listed: logged %q", s)
	}
}

// Such a pull request is approved with others in a group, with its stack in the dialog.
func TestPublishOneInAGroup(t *testing.T) {
	t.Parallel()
	f, out, _ := groupOfTwo(t, nil)
	if asks := f.hub.Asks(); len(f.pulls.List()) != 3 || len(asks) != 1 || asks[0].AddTo != 9 {
		t.Errorf("made %+v, asked %+v", f.pulls.List(), asks)
	}
	for _, r := range out {
		if r.SentState != "sent" {
			t.Errorf("result = %+v", r)
		}
	}
}

// GitHub refuses the stack of one of two approved together: only its own result says that the
// stack is left, and the other's that it is sent.
func TestPublishOneInAGroupStackLeft(t *testing.T) {
	t.Parallel()
	_, out, at := groupOfTwo(t, func(f *layersWeb) { f.hub.Next(fakegithub.StackFault{Status: 422, Message: "no"}) })
	mine, other := out[at], out[1-at]
	if mine.SentState != "stopped" || !strings.Contains(mine.Message, "は出しました") || !strings.Contains(mine.Message, "TUI でその変更の S を開き") {
		t.Errorf("its own = %+v", mine)
	}
	if other.SentState != "sent" || strings.Contains(other.Message, "TUI") || strings.Contains(other.Message, "stack") || !strings.Contains(other.Message, "送りました") {
		t.Errorf("the other = %+v", other)
	}
}

// The same while GitHub only did not answer for now: the stack goes on with the next send.
func TestPublishOneInAGroupStackWaits(t *testing.T) {
	t.Parallel()
	_, out, at := groupOfTwo(t, func(f *layersWeb) {
		f.hub.Next(fakegithub.StackFault{Status: http.StatusBadGateway, Message: "bad gateway"})
	})
	mine, other := out[at], out[1-at]
	if mine.SentState != "stopped" || !strings.Contains(mine.Message, "は出しました") || strings.Contains(mine.Message, "TUI") {
		t.Errorf("its own = %+v", mine)
	}
	if other.SentState != "sent" || strings.Contains(other.Message, "stack") || !strings.Contains(other.Message, "送りました") {
		t.Errorf("the other = %+v", other)
	}
}

// Several layers approved with a pull request on main that has nothing to do with them, and
// GitHub refuses to make one of the layers': only their result says why it stopped, whichever
// goes first.
func TestPublishLayersStoppedWithAnother(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		refused, says string
		last          bool // the layers go last
	}{
		"none made":       {"feat/x", "途中で止まりました", false},
		"one made":        {"feat/y", "は出しました。途中で止まりました", false},
		"none made, last": {"feat/x", "途中で止まりました", true},
		"one made, last":  {"feat/y", "は出しました。途中で止まりました", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := layeredWeb(t)
			f.repo.Feature("feat/w", "w.go", "x\n")
			f.repo.Git("checkout", "-q", "main")
			w, err := f.s.Review.StartReview(bg, actor.AgentCLI, app.StartInput{Head: "feat/w", Title: "w の題", Body: "本文"})
			if err != nil {
				t.Fatal(err)
			}
			f.hcRefresh()
			sj := f.screens()
			ids := []string{screenOf(t, sj, f.ids[1]).ID, screenOf(t, sj, string(w.ID)).ID}
			if tc.last {
				slices.Reverse(ids)
			}
			_, b := f.begin(ids...)
			if len(b.Items) != 2 {
				t.Fatalf("begin = %+v", b)
			}
			f.pulls.Branches(func(head string) bool { return head != tc.refused })
			code, out := f.finish(b)
			if code != http.StatusOK || len(out.Results) != 2 {
				t.Fatalf("finish = %d %+v", code, out)
			}
			for _, r := range out.Results {
				if !r.Approved {
					t.Fatalf("result = %+v", r)
				}
				if r.Head == "feat/w" {
					if r.SentState != "sent" || strings.Contains(r.Message, "止まりました") || !strings.Contains(r.Message, "送りました") {
						t.Errorf("the other = %+v", r)
					}
				} else if r.SentState != "stopped" || !strings.Contains(r.Message, tc.says) || strings.Contains(r.Message, "stack の行") {
					t.Errorf("the layers' = %+v", r)
				}
			}
		})
	}
}

// Two pull requests on main approved together have each its own result: its number, and why it
// stopped only where it did. GitHub not reached, it is why the one not tried waits too, and
// not said of one that went before.
func TestPublishTwoEachItsOwn(t *testing.T) {
	t.Parallel()
	const stopped, offline = "途中で止まりました", "GitHub につながりません"
	for name, tc := range map[string]struct {
		refused       string // the head GitHub refuses the create of
		down          string // GitHub is not reached: from the start ("start"), or once this head's was made
		first, second string // what is said of feat/x, which goes first, and of feat/w
	}{
		"both":            {"", "", "PR #1", "PR #2"},
		"the first":       {"feat/x", "", stopped, "PR #1"},
		"the second":      {"feat/w", "", "PR #1", stopped},
		"not reached":     {"", "start", stopped, stopped},
		"not reached now": {"", "feat/x", "PR #1", stopped},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, gh := silentFixture(t)
			ids := []string{}
			for _, h := range []string{"feat/x", "feat/w"} {
				for _, s := range f.screens().Screens {
					if s.Head == h && s.Screen.Kind == readmodel.ScreenPublish {
						ids = append(ids, s.ID)
					}
				}
			}
			_, b := f.begin(ids...)
			if len(b.Items) != 2 {
				t.Fatalf("begin = %+v", b)
			}
			f.pulls.Branches(func(head string) bool {
				if head == tc.down {
					gh.down.Store(true)
				}
				return head != tc.refused
			})
			gh.down.Store(tc.down == "start")
			code, out := f.finish(b)
			if code != http.StatusOK || len(out.Results) != 2 {
				t.Fatalf("finish = %d %+v", code, out)
			}
			for i, want := range []string{tc.first, tc.second} {
				r := out.Results[i]
				state := "sent"
				if want == stopped {
					state = "stopped"
				}
				if !r.Approved || r.SentState != state || !strings.Contains(r.Message, want) || state == "sent" && strings.Contains(r.Message, stopped) {
					t.Errorf("%d: %+v, want %q", i+1, r, want)
				}
			}
			if r := out.Results[1]; tc.down != "" && !strings.Contains(r.Message, offline) {
				t.Errorf("the one not tried: %+v", r)
			}
		})
	}
}

// The merge of a part of a stack says why it stopped, not why layers approved with it did.
func TestStackWordsOfItsOwn(t *testing.T) {
	t.Parallel()
	it := sessionItem{preview: readmodel.MergePreview{Stack: &readmodel.MergeStack{Merging: 2,
		Layers: []readmodel.MergeStackLayer{{ChangeID: "a", Number: 1}, {ChangeID: "b", Number: 2}}}}}
	msg, _ := stackWords(i18n.Ja, it, readmodel.SendResult{Merged: []string{"a"}, Stopped: "no push", StoppedElse: "#2 stays"})
	if !strings.Contains(msg, "#2 stays") || strings.Contains(msg, "no push") {
		t.Errorf("merge = %q", msg)
	}
}

// How a send went is said of each change as it went for that one.
func TestWentWords(t *testing.T) {
	t.Parallel()
	made := []readmodel.PublishMade{{ChangeID: "a", Number: 2}, {ChangeID: "b", Number: 3}}
	left := func(unasked bool) []readmodel.StackLeft {
		return []readmodel.StackLeft{{Changes: []string{"a"}, Why: "no stack", Unasked: unasked}}
	}
	waits := []readmodel.StackLeft{{Changes: []string{"a"}, Why: "no stack", Unasked: true, Pending: true}}
	making := []readmodel.StackLeft{{Changes: []string{"a", "c"}, Why: "no push", Unasked: true, Making: true}}
	stops := []readmodel.SendStop{{Changes: []string{"b"}, Why: "no b"}, {Changes: []string{"b", "c"}, Why: "offline"}}
	for name, tc := range map[string]struct {
		res              readmodel.SendResult
		change           string
		state, says, not string
	}{
		"its own":           {readmodel.SendResult{Stopped: "no stack", StackLeft: left(false), Published: made[:1], PRNumber: 2}, "a", "stopped", "PR #2 は出しました。途中で止まりました: no stack", "依頼"},
		"not asked":         {readmodel.SendResult{Stopped: "no stack", StackLeft: left(true), Published: made[:1], PRNumber: 2}, "a", "stopped", "やめると依頼も送りません", ""},
		"goes on by itself": {readmodel.SendResult{Stopped: "no stack", StackLeft: waits, Published: made[:1], PRNumber: 2}, "a", "stopped", "PR #2 は出しました。途中で止まりました: no stack", "TUI"},
		"on the way":        {readmodel.SendResult{Stopped: "no push", StackLeft: making, Published: made[:1], PRNumber: 2}, "c", "stopped", "PR #2 は出しました。途中で止まりました: no push", "依頼"},
		"another of that":   {readmodel.SendResult{Stopped: "no push", StackLeft: making, Published: made, PRNumber: 3}, "b", "sent", "#3", "#2"},
		"another":           {readmodel.SendResult{Stopped: "no stack", StackLeft: left(false), Published: made[:1], PRNumber: 2}, "z", "sent", "送りました", "#2"},
		"another's own":     {readmodel.SendResult{Stopped: "no stack", StackLeft: left(false), Published: made, PRNumber: 3}, "b", "sent", "#3", "#2"},
		"another's stop":    {readmodel.SendResult{Stopped: "no stack", StackLeft: left(false), StoppedElse: "offline", Published: made[:1], PRNumber: 2}, "z", "stopped", "offline", "no stack"},
		"its own, of two":   {readmodel.SendResult{Stopped: "offline", StackLeft: left(false), StoppedElse: "offline", Published: made, PRNumber: 3}, "a", "stopped", "no stack", "offline"},
		"no stack is left":  {readmodel.SendResult{Stopped: "offline", StoppedElse: "offline", Published: made[:1], PRNumber: 2}, "a", "stopped", "offline", "TUI"},
		"alone":             {readmodel.SendResult{Created: made, PRNumber: 3}, "a", "sent", "PR #2", "#3"},
		"alone, stopped":    {readmodel.SendResult{Stopped: "no", Created: made[:1], PRNumber: 2, Stops: stops}, "b", "stopped", "no b", "#2"},
		"nothing of it":     {readmodel.SendResult{Stopped: "no", Created: made[:1], PRNumber: 2, Stops: stops}, "z", "sent", "送りました", "#2"},
		"its own first":     {readmodel.SendResult{Stopped: "x", Stops: stops, StoppedElse: "no signature"}, "b", "stopped", "no b", "offline"},
		"not told whose":    {readmodel.SendResult{Stopped: "x", Stops: stops, StoppedElse: "no signature"}, "z", "stopped", "no signature", "no b"},
		"another's stack":   {readmodel.SendResult{Published: []readmodel.PublishMade{{ChangeID: "a", Number: 2, InStack: true}, made[1]}, InStack: 2}, "b", "sent", "#3", "stack"},
	} {
		state, msg := wentWords(i18n.Ja, tc.res, []string{tc.change})
		if state != tc.state || !strings.Contains(msg, tc.says) || tc.not != "" && strings.Contains(msg, tc.not) {
			t.Errorf("%s: %s %q", name, state, msg)
		}
	}
}

// groupOfTwo approves in one group a pull request put in a stack and one on main, which has
// nothing to do with it; before is run right before they are sent. at is the first's result.
func groupOfTwo(t *testing.T, before func(*layersWeb)) (f *layersWeb, results []result, at int) {
	t.Helper()
	f = oneWeb(t, true)
	f.repo.Feature("feat/w", "w.go", "x\n")
	f.repo.Git("checkout", "-q", "main")
	w, err := f.s.Review.StartReview(bg, actor.AgentCLI, app.StartInput{Head: "feat/w", Title: "w の題", Body: "本文"})
	if err != nil {
		t.Fatal(err)
	}
	g, err := f.s.Review.GroupApprovals(bg, actor.AgentCLI, app.GroupInput{Reason: "2 つです",
		Items: []review.GroupItemIn{{Change: f.ids[1], Kind: readmodel.ScreenPublish}, {Change: string(w.ID), Kind: readmodel.ScreenPublish}}})
	if err != nil {
		t.Fatal(err)
	}
	f.hcRefresh()
	sj := f.screens()
	code, b := (&groupFixture{fixture: f.fixture}).beginGroup(g.GroupID, 0, screenOf(t, sj, f.ids[1]).ID, screenOf(t, sj, string(w.ID)).ID)
	if code != http.StatusOK || len(b.Items) != 2 || len(b.Excluded) != 0 {
		t.Fatalf("begin = %d %+v", code, b)
	}
	at = slices.IndexFunc(b.Items, func(it beginItem) bool { return it.Change == f.ids[1] })
	if at < 0 || b.Items[at].Publish == nil || !b.Items[at].Publish.Stack {
		t.Fatalf("the dialog does not say of the stack: %+v", b.Items)
	}
	if before != nil {
		before(f)
	}
	code, out := f.finish(b)
	if code != http.StatusOK || len(out.Results) != 2 || !out.Results[0].Approved || !out.Results[1].Approved {
		t.Fatalf("finish = %d %+v", code, out)
	}
	return f, out.Results, at
}

// GitHub is busy, or its answer was lost: the next send looks at it by itself, and the result
// does not send the user to settle it.
func TestPublishOneStackGoesOn(t *testing.T) {
	t.Parallel()
	f := oneWeb(t, true)
	f.hub.Next(fakegithub.StackFault{Status: http.StatusBadGateway, Message: "bad gateway"})
	_, r := f.approveOne()
	if r.SentState != "stopped" || !strings.Contains(r.Message, "PR #2 は出しました") || strings.Contains(r.Message, "TUI") {
		t.Errorf("result = %+v", r)
	}
	l, err := f.s.Publish.SendList(bg, actor.UserTUI, f.ids[1])
	if err != nil {
		t.Fatal(err)
	}
	if !l.Sending.Active || !slices.ContainsFunc(l.Sending.Ops, func(o readmodel.SendOp) bool { return o.Kind == readmodel.SendRowStack && o.State == "pending" }) {
		t.Errorf("sending = %+v", l.Sending)
	}
}

// Only the stack failed: the result says where it is decided, and approving another screen of
// the change in the browser neither waits for it nor throws it away.
func TestPublishOneStackLeft(t *testing.T) {
	t.Parallel()
	f := oneWeb(t, true)
	f.hub.Next(fakegithub.StackFault{Status: 422, Message: "no"})
	_, r := f.approveOne()
	if r.SentState != "stopped" || !strings.Contains(r.Message, "PR #2 は出しました") || !strings.Contains(r.Message, "TUI でその変更の S を開き") {
		t.Fatalf("result = %+v", r)
	}
	left := func() bool {
		// (as the TUI's S has it)
		l, err := f.s.Publish.SendList(bg, actor.UserTUI, f.ids[1])
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(l.Rows, func(r readmodel.SendRow) bool { return r.Kind == readmodel.SendRowStack && r.Op != nil })
	}
	if !left() {
		t.Fatal("nothing is left")
	}
	f.pulls.EditReview(2, func(r *fakegithub.ReviewData) { r.HeadOID = f.repo.OID("feat/y") })
	f.repo.Git("checkout", "-q", "feat/y")
	f.repo.Write("fix.txt", "b\n")
	f.repo.Commit("fix")
	f.repo.Git("checkout", "-q", "main")
	f.sync(f.ids[1])
	f.hcRefresh()
	for _, s := range f.screens().Screens {
		if s.Change != f.ids[1] || s.Screen.Kind != readmodel.ScreenRespond {
			continue
		}
		if !s.WebApprovable {
			t.Fatalf("respond = %+v", s)
		}
		// (nor is it told as this approval's own to do again)
		if s.Screen.Reapprove != nil && *s.Screen.Reapprove {
			t.Error("approved again, of what is left of the stack")
		}
		f.approveAt(readmodel.ScreenRespond, s.ID, s.Rev)
		if !left() {
			t.Error("what was left of the stack is gone")
		}
		return
	}
	t.Fatalf("no screen to respond: %+v", f.screens())
}
