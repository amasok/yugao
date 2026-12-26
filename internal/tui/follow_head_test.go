package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/testsupport/fakegithub"
)

// Bringing the branch here to GitHub's head, on the fakes (#419, openspec/changes/archive/2026-12-26-send-all
// design-follow.md 3・4 章). The way through the store and git is tested in internal/wire.

// touchModel is followModel with chg_1 on the list, linked.
func touchModel(t *testing.T) (*Model, *fakeHub) {
	t.Helper()
	m, h := followModel(t)
	m.board, m.boardOK = []readmodel.BoardItem{m.ov.BoardItem}, true
	return m, h
}

// touchedNow runs what followCmd starts, and gives back whose branch it asked for.
func touchedNow(m *Model, h *fakeHub) []string {
	n := len(h.touched)
	asks(m, h)
	return slices.Concat(h.touched[n:]...)
}

var (
	oidHere   = strings.Repeat("a", 40)
	oidGitHub = strings.Repeat("b", 40)
)

func stayed(why app.HeadStay) app.HeadFollowed {
	return app.HeadFollowed{ChangeID: "chg_1", Number: 1, Base: "main", From: oidHere, To: oidGitHub, Stay: why}
}

// Opening a change and ctrl+r have its branch looked at, once each, after the sync; the
// syncs TUI runs by itself have none.
func TestFollowHeadsOnlyWhenTouched(t *testing.T) {
	t.Parallel()
	m, h := touchModel(t)
	m.gotSync(syncMsg{id: "chg_1", res: readmodel.SyncResult{Fresh: true}})
	m.gotSync(syncMsg{id: "chg_1", res: readmodel.SyncResult{Fresh: true}, manual: true}) // (the list's)
	if got := touchedNow(m, h); got != nil {
		t.Fatalf("not touched: %v", got)
	}
	m.open("chg_1")
	m.gh.syncing["chg_1"] = true
	if got := touchedNow(m, h); got != nil {
		t.Fatalf("while it syncs: %v", got)
	}
	m.gotSync(syncMsg{id: "chg_1", res: readmodel.SyncResult{Fresh: true}})
	if got := touchedNow(m, h); !slices.Equal(got, []string{"chg_1"}) {
		t.Fatalf("opened: %v", got)
	}
	m.gotSync(syncMsg{id: "chg_1", res: readmodel.SyncResult{Fresh: true}})
	if got := touchedNow(m, h); got != nil {
		t.Errorf("the next sync: %v", got)
	}
	// A sync that failed takes the touch away.
	m.touch("chg_1")
	m.gotSync(syncMsg{id: "chg_1", err: errors.New("offline")})
	if got := touchedNow(m, h); got != nil {
		t.Errorf("a sync that failed: %v", got)
	}
	// So does GitHub's limit; another person's, or one with no pull request, has no touch.
	// The limit takes all away, though another change's sync met it.
	m.touch("chg_1")
	m.gotSync(syncMsg{id: "chg_2", err: &app.BackoffError{RetryAfter: time.Hour}})
	if got := touchedNow(m, h); got != nil {
		t.Errorf("GitHub's limit: %v", got)
	}
	m.gh.paused = time.Time{}
	m.gotSync(syncMsg{id: "chg_1", res: readmodel.SyncResult{Fresh: true}})
	if got := touchedNow(m, h); got != nil {
		t.Errorf("after GitHub's limit, by itself: %v", got)
	}
	// Opened before the list was read (another repository's, from the dashboard).
	items := m.board
	m.board, m.boardOK = nil, false
	m.open("chg_1")
	if got := touchedNow(m, h); got != nil {
		t.Errorf("no list yet: %v", got)
	}
	m.gotBoard(items)
	if got := touchedNow(m, h); len(got) != 1 {
		t.Errorf("the list read: %v", got)
	}
	for name, set := range map[string]func(it *readmodel.BoardItem){
		"theirs": func(it *readmodel.BoardItem) { it.Role = "theirs"; it.State = "open" },
		"no PR":  func(it *readmodel.BoardItem) { it.GH = nil },
		"broken": func(it *readmodel.BoardItem) { it.GH = &readmodel.GHBoard{LinkUnverified: true} },
	} {
		was := m.board[0]
		set(&m.board[0])
		m.touch("chg_1")
		if got := touchedNow(m, h); got != nil {
			t.Errorf("%s: touched", name)
		}
		m.board[0] = was
	}
	// Opened from outside, it waits for a key of the user's.
	m.touch("chg_1")
	m.unlooked = true
	m.followDueFor("chg_1", toMain, true)
	if got := touchedNow(m, h); got != nil || len(h.followed) != 1 {
		t.Errorf("no key pressed yet: %v (the bases: %v)", got, h.followed)
	}
	m.unlooked = false
	if got := touchedNow(m, h); len(got) != 1 {
		t.Errorf("after a key: %v", got)
	}
}

func TestFollowHeadsOnTheScreen(t *testing.T) {
	t.Parallel()
	q, c := fakeFixture()
	h := q.hub()
	id := c.ov.ID
	h.heads = func(ids []string) []app.HeadFollowed {
		if n := len(h.touched); n > 1 {
			return nil
		}
		h.q.write(id, func(c *fakeChange) {
			c.ov.Followed = []readmodel.AutoFollow{{ID: 1, Kind: string(review.FollowHead), From: "aaaaaaaaaa", To: "bbbbbbbbbb", Commits: 12, At: time.Now()}}
		})
		return []app.HeadFollowed{{ChangeID: ids[0], Number: 1, Base: "main", From: oidHere, To: oidGitHub, Moved: true, Commits: 12}}
	}
	h.publish(id)
	h.editReview(id, func(d *fakegithub.ReviewData) { d.HeadOID = oidGitHub })
	r := start(t, h.options())
	r.waitFor("feat/x → main")
	r.key("enter")
	r.waitFor("GitHub で main を取り込んだので、手元も進めました (12 コミット)")
	r.waitFor("yugao が合わせたもの")
	r.waitFor("head を aaaaaaa から bbbbbbb に (12 コミット)")
}

func TestHeadFollowWords(t *testing.T) {
	t.Parallel()
	moved := app.HeadFollowed{ChangeID: "chg_1", Number: 1, Base: "main", Moved: true, Commits: 1}
	warned := moved
	warned.Warnings = append(warned.Warnings, "読み直せませんでした")
	dirty, others, some := stayed(app.StayDirty), stayed(app.StayOthers), stayed(app.StayOthers)
	dirty.Files = 3
	others.Commits, others.Author = 2, "mona"
	some.Commits = 4
	at := func(x app.HeadFollowed, id string) app.HeadFollowed { x.ChangeID = id; return x }
	base := app.AutoFollowed{ChangeID: "chg_1", Number: 1, From: "a", To: "main", Aligned: true}
	for name, tc := range map[string]struct {
		bases  []app.AutoFollowed
		heads  []app.HeadFollowed
		ja, en string
	}{
		"moved":    {nil, []app.HeadFollowed{moved}, "GitHub で main を取り込んだので、手元も進めました (1 コミット)", "moved too (1 commit)"},
		"warned":   {nil, []app.HeadFollowed{warned}, "読み直せませんでした", "読み直せませんでした"},
		"agent":    {nil, []app.HeadFollowed{stayed(app.StayAgent)}, "agent の作業が終わったあと、ctrl+r で", "once the agent's work is done, ctrl+r"},
		"a fix":    {nil, []app.HeadFollowed{stayed(app.StayFix)}, "(捨ててから ctrl+r ・ F で見て取り込む)", "discard it and press ctrl+r"},
		"sending":  {nil, []app.HeadFollowed{stayed(app.StaySending)}, "送り終わっていないものがあるので", "not sent to the end"},
		"dirty":    {nil, []app.HeadFollowed{dirty}, "変更が 3 ファイルあるので、手元は動かしていません (F で見る)", "3 files here are not committed"},
		"dirty?":   {nil, []app.HeadFollowed{stayed(app.StayDirty)}, "コミットしていない変更があるので", "changes here not committed"},
		"diverged": {nil, []app.HeadFollowed{stayed(app.StayDiverged)}, "積み直しが要ります (@ で agent に頼む)", "stacked again (@ asks the agent)"},
		"others":   {nil, []app.HeadFollowed{others}, "GitHub に @mona のコミットが 2 つ増えています (F で見て取り込む)", "GitHub has 2 new commits of @mona"},
		"some":     {nil, []app.HeadFollowed{some}, "新しいコミットが 4 つあります (F で", "4 new commits"},
		"unknown":  {nil, []app.HeadFollowed{stayed(app.StayOthers)}, "GitHub に新しいコミットがあります (F で見て取り込む)", "GitHub has new commits (F"},
		"look":     {nil, []app.HeadFollowed{stayed(app.StayLook)}, "GitHub に新しいコミットがあります (F で見て取り込む)", "GitHub has new commits (F"},
		"half":     {nil, []app.HeadFollowed{stayed(app.StayHalf)}, "PR #1 の手元を進める途中で止まり", "stopped on the way"},
		"base too": {[]app.AutoFollowed{base}, []app.HeadFollowed{moved}, "手元も進めました", "moved too"},
		"all":      {nil, []app.HeadFollowed{moved, at(moved, "chg_2")}, "2 つの PR を GitHub に合わせました", "2 pull requests were aligned"},
		"one apart": {[]app.AutoFollowed{base}, []app.HeadFollowed{moved, at(moved, "chg_2"), at(moved, "chg_3"), at(stayed(app.StayDiverged), "chg_4")},
			"3 つの PR を GitHub に合わせました ・ 1 つは手元と分かれています", "with GitHub: 3 · diverged from here: 1"},
		"some left":   {nil, []app.HeadFollowed{moved, at(dirty, "chg_2"), at(stayed(app.StayDiverged), "chg_3")}, "1 つの PR を GitHub に合わせました ・ 2 つは合わせていません", "not aligned: 2"},
		"none":        {nil, []app.HeadFollowed{dirty, at(dirty, "chg_2")}, "2 つの PR が GitHub で変わりましたが、合わせていません", "2 pull requests changed"},
		"no head's":   {[]app.AutoFollowed{base}, nil, "base が main に変わったので合わせました", "was aligned"},
		"a long name": {nil, []app.HeadFollowed{{Moved: true, Base: "a\nb", Commits: 2}}, "取り込んだので", "took"},
	} {
		if s := followedWords(i18n.Ja, tc.bases, tc.heads); !strings.Contains(s, tc.ja) || strings.Contains(s, "\n") || strings.Contains(s, "%!") {
			t.Errorf("%s ja: %q, want %q", name, s, tc.ja)
		}
		if s := followedWords(i18n.En, tc.bases, tc.heads); !strings.Contains(s, tc.en) || strings.Contains(s, "\n") || strings.Contains(s, "%!") {
			t.Errorf("%s en: %q, want %q", name, s, tc.en)
		}
	}
}

// Why it stayed is kept on the head's line while the heads are those, and @ opens with the
// request to stack again when the branch diverged.
func TestHeadStaysOnTheOverview(t *testing.T) {
	t.Parallel()
	m, _ := touchModel(t)
	m.opt.FastForward = &fakeForward{}
	m.ov.HeadOID, m.ov.PR = oidHere, &readmodel.PRState{GitHubHeadOID: oidGitHub}
	m.gh.head = &app.HeadRelation{Known: true, GitHubOID: oidGitHub, LocalOID: oidHere, BehindUnknown: true}
	m.gh.headKey = m.headWant()
	say := func(x ...app.HeadFollowed) string {
		m.gotHeads([]string{"chg_1"}, x)
		a, b := m.headWords()
		return a + "\n" + b
	}
	dirty := stayed(app.StayDirty)
	dirty.Files = 3
	if s := say(dirty); !strings.Contains(s, "GitHub が先") || !strings.Contains(s, "3 ファイルあるので") {
		t.Errorf("dirty: %s", s)
	}
	if s := say(stayed(app.StayLook)); !strings.Contains(s, "GitHub に手元にないコミットがあります (F で取り込む)") {
		t.Errorf("look: %s", s)
	}
	if m.headApart() {
		t.Error("apart, only behind")
	}
	if s := say(stayed(app.StayDiverged)); !strings.Contains(s, "分かれた") || !strings.Contains(s, "@ で agent に頼む") || !strings.Contains(s, "git pull --rebase") {
		t.Errorf("diverged: %s", s)
	}
	m.opt.Review = &fakeReview{}
	m.openAsk("")
	v := m.top().(*askView)
	if s := v.ta.Value(); v.kind != review.RequestAsk || !strings.Contains(s, "載せ直してください") || !strings.Contains(s, oidGitHub[:7]) || v.busy {
		t.Fatalf("@ = %s %q", v.kind, s)
	}
	if screen := ansi.Strip(strings.Join(v.lines(m, 100, 40), "\n")); !strings.Contains(screen, "載せ直してください") {
		t.Errorf("the note is not shown:\n%s", screen)
	}
	// Another kind is without it; the user's own words stay.
	v.pick(m, review.RequestReply)
	if v.ta.Value() != "" {
		t.Errorf("r keeps %q", v.ta.Value())
	}
	v.pick(m, review.RequestAsk)
	if !strings.Contains(v.ta.Value(), "載せ直してください") {
		t.Error("a does not put it back")
	}
	v.ta.SetValue("mine")
	v.pick(m, review.RequestReply)
	if v.ta.Value() != "mine" {
		t.Errorf("the user's words are gone: %q", v.ta.Value())
	}
	m.drop(v)
	// The branch moved since: no longer said.
	m.ov.HeadOID = strings.Repeat("c", 40)
	m.gh.head.LocalOID = m.ov.HeadOID
	if a, b := m.headWords(); strings.Contains(a+b, "分かれ") || m.headApart() {
		t.Errorf("moved since: %s %s", a, b)
	}
	m.openAsk("")
	if v := m.top().(*askView); v.ta.Value() != "" || v.kind != review.RequestReply {
		t.Errorf("@ = %s %q", v.kind, v.ta.Value())
	}
}

// A move that left files shows them on F's screen, unless the user is elsewhere by then.
func TestFollowHeadsHalfMoved(t *testing.T) {
	t.Parallel()
	half := stayed(app.StayHalf)
	half.Half = &readmodel.FFPreview{ChangeID: "chg_1", PRNumber: 1, Branch: "feat/x", Guide: &readmodel.FFGuide{Text: "残っています: a.go"}}
	m, _ := touchModel(t)
	m.opt.FastForward = &fakeForward{}
	m.gotFollowed(followedMsg{asked: []string{"chg_1"}, heads: []app.HeadFollowed{half}})
	ff, ok := m.top().(*ffView)
	if !ok || !strings.Contains(strings.Join(ff.all(i18n.Ja, 100), "\n"), "a.go") {
		t.Fatalf("top = %T", m.top())
	}
	m, _ = touchModel(t)
	m.opt.FastForward = &fakeForward{}
	m.changeID = "chg_other"
	top := m.top()
	m.gotFollowed(followedMsg{asked: []string{"chg_1"}, heads: []app.HeadFollowed{half}})
	if m.top() != top || !strings.Contains(m.status, "PR #1") {
		t.Errorf("top = %T, status %q", m.top(), m.status)
	}
	m, _ = touchModel(t)
	m.opt.FastForward = &fakeForward{}
	m.pushView(&mergeView{pv: mergePreview("chg_1")})
	top = m.top()
	m.gotFollowed(followedMsg{asked: []string{"chg_1"}, heads: []app.HeadFollowed{half}})
	if m.top() != top {
		t.Errorf("over a screen to confirm: %T", m.top())
	}
}
