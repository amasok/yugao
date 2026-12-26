package tui

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/actor"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/webauthn"
)

// Attacks on the writing screens' texts (#46 stages 9 and 11): the states the first tests
// do not reach (rewrite, link_pr, others' pull requests, the keys screen, the + line), the
// counts' singular and plural, the hand-off's status told by value, and the commands'
// goroutines not reading the model's language.

// enTheirsOverview is an English overview of another person's pull request.
func enTheirsOverview(w, h int, mod func(*readmodel.Overview)) *Model {
	m := enWriteModel(w, h)
	m.ov.Role = "theirs"
	m.ov.State = "open"
	m.ov.PRNumber = 12
	m.ov.PRURL = "https://github.com/octo/hello/pull/12"
	m.ov.PR = &readmodel.PRState{Number: 12, Author: &readmodel.PRAuthor{Login: "mallory", Insider: false},
		HiddenHTML: true, FetchNeeded: true}
	m.ov.GH = &readmodel.GHBoard{Awaiting: 2}
	if mod != nil {
		mod(m.ov)
	}
	return m
}

func TestEnglishOverviewLinesOfWriting(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	for _, sz := range [][2]int{{80, 24}, {120, 40}} {
		w, h := sz[0], sz[1]
		// Another person's pull request: an outsider, an insider, a bot, no author known.
		for name, a := range map[string]*readmodel.PRAuthor{
			"outsider": {Login: "mallory"}, "insider": {Login: "octocat", Insider: true},
			"bot": {Login: "dependabot", Bot: true}, "unknown": nil,
		} {
			m := enTheirsOverview(w, h, func(ov *readmodel.Overview) { ov.PR.Author = a })
			englishScreen(t, "theirs "+name, m.render(), w, true)
			if s := ansi.Strip(strings.Join(m.theirsLines(w), "\n")); !strings.Contains(s, "external") || !strings.Contains(s, "2 answered") {
				t.Errorf("theirs %s lacks its notes:\n%s", name, s)
			}
		}
		// One's own published pull request with a rewrite proposal (an agent's, the user's, stale)
		// and a link proposal.
		for _, p := range []*readmodel.PREditState{
			{Author: "agent:mcp:claude-code", AuthorKind: "agent", UpdatedAt: time.Date(2026, 12, 4, 11, 0, 0, 0, time.UTC)},
			{Author: "user:tui", AuthorKind: "user", UpdatedAt: time.Date(2026, 12, 4, 11, 59, 30, 0, time.UTC), Stale: true},
			{Author: "agent:cli", AuthorKind: "agent"},
		} {
			m := enWriteModel(w, h)
			m.ov.State = "published"
			m.ov.PRNumber = 7
			m.ov.PREdit = p
			englishScreen(t, "overview with a rewrite", m.render(), w, true)
			if l := ansi.Strip(m.editLine(w)); !strings.Contains(l, "a proposal of a rewrite") {
				t.Errorf("edit line = %q", l)
			}
		}
		m := enWriteModel(w, h)
		m.ov.LinkProposal = &readmodel.LinkProposalView{PRNumber: 9, Head: "feat/x", Base: "main", ProposedBy: "agent:cli",
			ProposedAt: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC), State: readmodel.LinkAwaitingApproval}
		englishScreen(t, "overview with a link proposal", m.render(), w, true)
		if l := m.linkLine(w); !strings.Contains(l, "proposal to take in: PR #9") {
			t.Errorf("link line = %q", l)
		}
	}
}

func TestEnglishRewriteScreens(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	pv := func(mod func(*readmodel.EditPreview)) readmodel.EditPreview {
		p := editPV()
		if mod != nil {
			mod(&p)
		}
		return p
	}
	for _, sz := range [][2]int{{80, 24}, {120, 40}} {
		w, h := sz[0], sz[1]
		views := map[string]*editView{
			"proposal":        {pv: pv(nil)},
			"proposal, whole": {pv: pv(nil), full: true},
			"proposal, busy":  {pv: pv(nil), busy: true},
			"again":           {pv: pv(func(p *readmodel.EditPreview) { p.Reapprove = true })},
			"title only": {pv: pv(func(p *readmodel.EditPreview) {
				p.SetBody, p.BodyDiff, p.Markers = false, nil, 0
				p.AfterTitle = "A new title"
			})},
			"no proposal": {pv: pv(func(p *readmodel.EditPreview) {
				p.HasProposal, p.SetBody, p.SetTitle, p.BodyDiff = false, false, false, nil
			})},
			"unchanged":           {pv: pv(func(p *readmodel.EditPreview) { p.Unchanged, p.HasProposal = true, true })},
			"crlf":                {pv: pv(func(p *readmodel.EditPreview) { p.CRLF = true })},
			"user's proposal":     {pv: pv(func(p *readmodel.EditPreview) { p.ProposedBy, p.ProposerKind = "user:tui", "user" })},
			"two markers":         {pv: pv(func(p *readmodel.EditPreview) { p.Markers = 2 })},
			"no read time":        {pv: pv(func(p *readmodel.EditPreview) { p.ReadAt = time.Time{}; p.ProposedAt = time.Time{} })},
			"blocked":             {blocked: &app.EditBlockedError{Reasons: []string{"the title changed on GitHub", "the body changed on GitHub"}}},
			"blocked, moved":      {blocked: &app.EditBlockedError{Reasons: []string{"the title changed on GitHub"}, Moved: true}},
			"blocked, no reasons": {blocked: &app.EditBlockedError{}},
		}
		for name, ev := range views {
			m := enWriteModel(w, h)
			m.ov.State = "published"
			m.pushView(ev)
			englishScreen(t, "rewrite "+name, m.render(), w, false)
			// The keys the screen shows are its own (the English ones), at both widths.
			if k := ev.keys(m); i18n.HasJapanese(k) {
				t.Errorf("rewrite %s: keys %q", name, k)
			}
		}
	}
}

// A rewrite's yugao markers: one is singular, two are plural, none say nothing.
func TestRewriteMarkersCount(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	for _, c := range []struct {
		n         int
		want, not string
	}{{1, "1 yugao marker is kept", "markers"}, {2, "2 yugao markers are kept", "marker is"}, {0, "", "yugao marker"}} {
		p := editPV()
		p.Markers = c.n
		m := enWriteModel(120, 40)
		ev := &editView{pv: p}
		m.pushView(ev)
		s := ansi.Strip(strings.Join(ev.lines(m, 120, 80), "\n"))
		if c.want != "" && !strings.Contains(s, c.want) {
			t.Errorf("%d markers: lacks %q:\n%s", c.n, c.want, s)
		}
		if strings.Contains(s, c.not) {
			t.Errorf("%d markers: has %q:\n%s", c.n, c.not, s)
		}
	}
}

func TestEnglishLinkScreens(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	at := time.Date(2026, 12, 4, 10, 2, 0, 0, time.UTC)
	base := readmodel.LinkPreview{ChangeID: "chg_x", Repo: "octo/hello", Number: 9, PRNodeID: "PR_n", Title: "Fix cache eviction",
		Head: "feat/x", Base: "main", HeadOID: strings.Repeat("a", 40), ProposedOID: strings.Repeat("a", 40), Author: "me", Viewer: "me",
		ProposedBy: "agent:mcp:claude-code", ProposedAt: at, Fingerprint: strings.Repeat("b", 64)}
	for _, sz := range [][2]int{{80, 24}, {120, 40}} {
		w, h := sz[0], sz[1]
		pushed := base
		pushed.Pushed, pushed.HeadOID = true, strings.Repeat("c", 40)
		other := base
		other.Author = "someone-else"
		noAuthor := base
		noAuthor.Author = ""
		views := map[string]*linkView{
			"proposal":         {pv: base},
			"pushed after":     {pv: pushed},
			"other author":     {pv: other},
			"no author":        {pv: noAuthor},
			"busy":             {pv: base, busy: true},
			"blocked":          {reasons: []string{"the pull request is not yours", "it is closed"}},
			"blocked, no why":  {},
			"unregistered why": {reasons: []string{"octo/hello is not registered"}},
		}
		for name, lv := range views {
			m := enWriteModel(w, h)
			m.pushView(lv)
			englishScreen(t, "link "+name, m.render(), w, false)
			if k := lv.keys(m); i18n.HasJapanese(k) {
				t.Errorf("link %s: keys %q", name, k)
			}
		}
	}
}

func TestEnglishOthersAndAsks(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	prs := []readmodel.OtherPR{
		{Repo: "octo/hello", Number: 3, Title: "Fix parser", Author: "octocat", Ask: "direct"},
		{Repo: "octo/hello", Number: 4, Title: "Add a flag", Author: "hubot", Ask: "team", TeamUnsure: true},
		{Repo: "octo/hello", Number: 5, Title: "Docs", Author: "?", Ask: "none", Draft: true},
	}
	for _, sz := range [][2]int{{80, 24}, {120, 40}, {80, 10}} {
		w, h := sz[0], sz[1]
		m := enWriteModel(w, h)
		m.others = &othersPick{prs: prs}
		englishScreen(t, "others", m.render(), w, false)
		if !strings.Contains(ansi.Strip(m.render()), "asks you") {
			t.Errorf("others lacks the direct mark:\n%s", ansi.Strip(m.render()))
		}
		// Every question the footer asks, and a status, in English within the width.
		for name, q := range map[string]string{
			"discard rewrite": tEditDiscardAsk.In(i18n.En), "discard link": tLinkDiscardAsk.In(i18n.En),
			"discard sends": tDiscardAsk.In(i18n.En), "start review": tTheirsStartAsk.F(i18n.En, "PR #3 (octocat: Fix parser)"),
			"settings": tTheirsSettings.F(i18n.En, "core.hooksPath"),
		} {
			m := enWriteModel(w, h)
			m.ask(q, func() tea.Cmd { return nil })
			englishScreen(t, "ask "+name, m.render(), w, false)
		}
	}
}

// The keys screen (W) in each of its states.
func TestEnglishWebKeysStates(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	k1, k2 := testKey(0x11), testKey(0x22)
	k2.AAGUID = nil // an authenticator that declares nothing
	for _, sz := range [][2]int{{80, 24}, {120, 40}, {80, 12}} {
		w, h := sz[0], sz[1]
		mk := func(mod func(*webKeys)) *webKeys {
			g := &webKeys{lang: i18n.En, ctx: context.Background(), now: func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) },
				opt: WebKeys{Enabled: true}, loaded: true, list: []webauthn.Credential{k1, k2}}
			if mod != nil {
				mod(g)
			}
			return g
		}
		reg := func(received bool, opened bool) *webReg {
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			r := &webReg{ctx: ctx, cancel: cancel}
			if opened {
				r.r = newFakeReg()
			}
			if received {
				c := k1
				r.cred, r.at = &c, time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
			}
			return r
		}
		states := map[string]*webKeys{
			"list":               mk(nil),
			"not loaded":         mk(func(g *webKeys) { g.loaded, g.list = false, nil }),
			"empty":              mk(func(g *webKeys) { g.list = nil }),
			"status":             mk(func(g *webKeys) { g.setStatus("added key abc") }),
			"error":              mk(func(g *webKeys) { g.setErr(i18n.Errorf(tWebNoBrowser, errTest("no display"))) }),
			"ask open":           mk(func(g *webKeys) { g.key("a") }),
			"ask remove":         mk(func(g *webKeys) { g.key("x") }),
			"ask last":           mk(func(g *webKeys) { g.list = g.list[:1]; g.key("x") }),
			"cancelled":          mk(func(g *webKeys) { g.key("a"); g.key("n") }),
			"opening":            mk(func(g *webKeys) { g.reg = reg(false, false) }),
			"waiting":            mk(func(g *webKeys) { g.reg = reg(false, true) }),
			"received":           mk(func(g *webKeys) { g.reg = reg(true, true) }),
			"received, settling": mk(func(g *webKeys) { g.reg = reg(true, true); g.reg.opened = g.now(); g.key("y") }),
			"busy":               mk(func(g *webKeys) { g.busy = true; g.key("esc") }),
		}
		for name, g := range states {
			m := enWriteModel(w, h)
			m.wk = g
			englishScreen(t, "keys "+name, m.render(), w, false)
		}
	}
}

// The + line (a reviewer's name typed) and the reviewers' section on both confirmation
// screens, in English: the name typed, why it was refused, while it is looked up.
func TestEnglishReviewerInputs(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	for _, sz := range [][2]int{{80, 24}, {120, 40}} {
		w, h := sz[0], sz[1]
		for name, in := range map[string]*nameInput{
			"empty": {}, "typed": {text: "octo/team-a"}, "busy": {text: "octocat", busy: true},
			"refused": {text: "nobody", err: "no such user: nobody"},
		} {
			m := enWriteModel(w, h)
			m.pushView(&pubView{pv: enPubPV("chg_x"), add: in})
			englishScreen(t, "publish + "+name, m.render(), w, false)

			p := respPV("chg_x")
			p.Replies[0].Body = "fixed"
			p.Reviewers = []readmodel.RespondReviewer{
				{ID: "U_1", Login: "octocat", State: "CHANGES_REQUESTED", Selected: true, Left: 1},
				{ID: "U_2", Login: "octo/team-a", Team: true, Source: readmodel.SourceAgent, Left: 2},
				{Login: "ghost", State: "APPROVED", Why: "cannot be asked"},
				{ID: "U_4", Login: "hubot", Requested: true},
			}
			m = enWriteModel(w, h)
			m.pushView(&sendAllView{resp: &p, add: in})
			englishScreen(t, "send + "+name, m.render(), w, false)
		}
		// The section's own state: the cursor in it, a row put out.
		m := enWriteModel(w, h)
		m.pushView(&pubView{pv: enPubPV("chg_x"), revOn: true})
		englishScreen(t, "publish reviewers", m.render(), w, false)
		m = enWriteModel(w, h)
		p := enPubPV("chg_x")
		p.Reviewers = nil
		m.pushView(&pubView{pv: p, revOn: true})
		englishScreen(t, "publish no reviewers", m.render(), w, false)
		m = enWriteModel(w, h)
		p = enPubPV("chg_x")
		p.PushURL, p.Reapprove = "", true
		p.Title = "A title with a very long first line that goes on and on past what an eighty column screen can hold at all"
		m.pushView(&pubView{pv: p, draft: true, taskOff: true})
		englishScreen(t, "publish long title", m.render(), w, false)
	}
}

// The counts that pick the English singular: 1 is singular, 0 and 2 plural, in each
// place the stage added.
func TestWritingCountsSingularAndPlural(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	l := i18n.En

	// A fast-forward done: the commits taken in, with the ones not listed.
	for _, c := range []struct {
		commits, more int
		want          string
	}{{1, 0, "took in 1 commit from GitHub"}, {2, 0, "took in 2 commits from GitHub"}, {1, 1, "took in 2 commits from GitHub"},
		{0, 0, "took in 0 commits from GitHub"}} {
		m := enWriteModel(100, 30)
		pv := ffPreview("chg_x")
		pv.Commits, pv.More = pv.Commits[:0], c.more
		for i := 0; i < c.commits; i++ {
			pv.Commits = append(pv.Commits, readmodel.FFCommit{OID: "2222222222", Headline: "x", Author: "octocat"})
		}
		ff := &ffView{pv: pv}
		m.pushView(ff)
		m.gotFFDone(ffDoneMsg{id: "chg_x", n: c.commits + c.more, res: readmodel.FFResult{Done: true}})
		if !strings.HasPrefix(m.status, c.want) {
			t.Errorf("%d+%d commits: status %q, want %q", c.commits, c.more, m.status, c.want)
		}
	}

	// The head line: unpushed commits, and GitHub's that are not here (with F and without).
	for _, c := range []struct {
		behind, ahead int
		ff            bool
		want, not     string
	}{
		{0, 1, false, "(1 commit ahead, not pushed)", "commits"},
		{0, 3, false, "(3 commits ahead, not pushed)", "1 commit"},
		{1, 0, true, "GitHub has 1 commit not here (F takes it in)", "commits"},
		{2, 0, true, "GitHub has 2 commits not here (F takes them in)", "1 commit"},
		{1, 0, false, "GitHub has 1 commit not here; run git pull", "commits"},
		{5, 0, false, "GitHub has 5 commits not here; run git pull", "1 commit"},
	} {
		m := enWriteModel(100, 30)
		m.ov.State = "published"
		if c.ff {
			m.opt.FastForward = fakeFF{}
		}
		m.gh.head = &app.HeadRelation{Known: true, GitHubOID: strings.Repeat("a", 40), LocalOID: strings.Repeat("b", 40),
			Ahead: c.ahead, Behind: c.behind}
		a, b := m.headWords()
		s := a + "\n" + b
		if !strings.Contains(s, c.want) || strings.Contains(s, c.not) || i18n.HasJapanese(s) {
			t.Errorf("behind %d ahead %d ff %v: %q, want %q, not %q", c.behind, c.ahead, c.ff, s, c.want, c.not)
		}
	}

	// New comments of a sync: the banner says how many came since the list last showed.
	for _, c := range []struct {
		from, to int
		want     string
	}{{0, 1, "has 1 new comment "}, {0, 2, "has 2 new comments "}, {1, 2, "has 1 new comment "}, {3, 3, ""}} {
		m := enModel(100, 30)
		it := item("c1", "feat/x", "user", "published", time.Time{})
		it.PRNumber = 5
		it.GH = &readmodel.GHBoard{NewComments: c.from}
		m.noticeNew([]readmodel.BoardItem{it})
		m.banner = ""
		it.GH = &readmodel.GHBoard{NewComments: c.to}
		m.noticeNew([]readmodel.BoardItem{it})
		if c.want == "" && m.banner != "" || c.want != "" && !strings.Contains(m.banner, c.want) {
			t.Errorf("%d -> %d: banner %q, want %q", c.from, c.to, m.banner, c.want)
		}
	}

	// The screen to send: the commits pushed with the replies, the threads left open.
	for _, c := range []struct {
		n    int
		want string
	}{{1, "(1 commit, fast-forward)"}, {2, "(2 commits, fast-forward)"}} {
		p := respPV("chg_x")
		p.Push, p.GitHubOID, p.LocalOID = true, "0000000000", "1111111111"
		p.Commits = nil
		for i := 0; i < c.n; i++ {
			p.Commits = append(p.Commits, readmodel.PublishCommit{OID: "1111111111", Subject: "fix"})
		}
		m := enWriteModel(120, 40)
		v := respSend(p)
		m.pushView(v)
		if s := ansi.Strip(strings.Join(v.lines(m, 120, 60), "\n")); !strings.Contains(s, c.want) {
			t.Errorf("%d commits pushed: lacks %q:\n%s", c.n, c.want, s)
		}
	}
	for _, c := range []struct {
		left int
		want string
	}{{1, "1 open thread is left"}, {2, "2 open threads are left"}} {
		p := respPV("chg_x")
		p.Reviewers = []readmodel.RespondReviewer{{ID: "U_1", Login: "octocat", State: "CHANGES_REQUESTED", Left: c.left}}
		m := enWriteModel(400, 40)
		v := respSend(p)
		m.pushView(v)
		if s := ansi.Strip(strings.Join(v.lines(m, 400, 60), "\n")); !strings.Contains(s, c.want) {
			t.Errorf("%d left: lacks %q:\n%s", c.left, c.want, s)
		}
	}
	// A single commit in the Japanese is the same word as many (no singular).
	if got := tEditMarkers.N(i18n.Ja, 1, 1); strings.Contains(got, "markers") || i18n.HasJapanese(got) == false {
		t.Errorf("ja = %q", got)
	}
	_ = l
}

// handFake is Options.Review of a hand-off that works.
type handFake struct{ Threads }

func (handFake) HandOff(context.Context, actor.Actor, string) (r review.Round, err error) {
	return r, nil
}

// The hand-off's status goes when the agent gives the change back, by the status the
// hand-off put and not by its words, in English too: an error, the news of another change
// and the same words put by something else stay.
func TestHandOffStatusGoesByValue(t *testing.T) {
	i18n.SetDefaultForTests(t, i18n.En)
	back := func(m *Model) {
		m.lastTurn["c1"] = "agent"
		m.gotBoard([]readmodel.BoardItem{{ChangeSummary: readmodel.ChangeSummary{ID: "c1", Turn: "user", State: "open", Round: 1, Head: "feat/x"}}})
	}
	handOff := func(t *testing.T) *Model {
		t.Helper()
		m := enWriteModel(100, 30)
		m.lastTurn, m.tookBack = map[string]string{"c1": "user"}, map[string]bool{}
		m.opt.Review = handFake{}
		m.ov.ID, m.ov.Turn, m.ov.Drafts = "c1", "user", 1
		if cmd := m.askHandOff(); cmd != nil || m.confirm == nil {
			t.Fatalf("no question: status %q", m.status)
		}
		cmd := m.confirmKey("y")
		if cmd == nil {
			t.Fatal("y did not write")
		}
		m.Update(cmd())
		return m
	}

	m := handOff(t)
	if m.status != "handed to the agent" || m.handedOff != m.status {
		t.Fatalf("after the hand-off: status %q, handedOff %q", m.status, m.handedOff)
	}
	back(m)
	if m.status != "" || m.handedOff != "" || m.banner == "" || i18n.HasJapanese(m.banner) {
		t.Errorf("the agent asked: status %q, handedOff %q, banner %q", m.status, m.handedOff, m.banner)
	}

	// Another status replaced it before: it stays, and the hand-off's mark is spent.
	m = handOff(t)
	m.setStatus("PR #3 made")
	back(m)
	if m.status != "PR #3 made" || m.handedOff != "" {
		t.Errorf("other news: status %q, handedOff %q", m.status, m.handedOff)
	}

	// An error stays even when its words are the hand-off's.
	m = handOff(t)
	m.status, m.isErr = m.handedOff, true
	back(m)
	if m.status != "handed to the agent" || !m.isErr {
		t.Errorf("an error with the same words: status %q isErr %v", m.status, m.isErr)
	}

	// Once the mark is spent, the same words from elsewhere stay.
	m = handOff(t)
	back(m)
	m.setStatus(tHandedOff.In(m.lang))
	back(m)
	if m.status != "handed to the agent" {
		t.Errorf("the same words, not the hand-off's, went: %q", m.status)
	}

	// A hand-off that failed puts no mark (an old mark is not kept either).
	m = handOff(t)
	back(m)
	m.Update(doneMsg{err: errTest("busy")})
	if m.handedOff != "" || !m.isErr {
		t.Errorf("a failed write: handedOff %q isErr %v", m.handedOff, m.isErr)
	}

	// The same hand-off in Japanese keeps its words in Japanese.
	m = handOff(t)
	m.lang = i18n.Ja
	if m.handedOff != "handed to the agent" {
		t.Errorf("the mark follows what was put: %q", m.handedOff)
	}
}

// The commands of the screens run off the UI's goroutine, so none reads the model's
// language (or anything else of the model's) inside: the text is made before, outside the
// closure (-race would see the change of the model meanwhile).
func TestCommandClosuresDoNotReadTheModelLanguage(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var bad []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.FuncLit)
			if !ok || !runsOffTheUI(lit) {
				return true
			}
			ast.Inspect(lit.Body, func(n ast.Node) bool {
				// A function given the model runs on the UI (withdrewMsg.fn,the after of a write).
				if in, ok := n.(*ast.FuncLit); ok && len(in.Type.Params.List) > 0 && exprString(in.Type.Params.List[0].Type) != "context.Context" {
					return false
				}
				if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "lang" {
					bad = append(bad, fset.Position(sel.Pos()).String())
				}
				return true
			})
			return true
		})
	}
	if len(bad) > 0 {
		t.Errorf("a goroutine's closure reads .lang:\n%s", strings.Join(bad, "\n"))
	}
}

// runsOffTheUI reports whether lit is a tea.Cmd (func() tea.Msg) or the function of
// Model.write (func(context.Context) error): both run on a goroutine of their own.
func runsOffTheUI(lit *ast.FuncLit) bool {
	t := lit.Type
	if t.Results == nil || len(t.Results.List) != 1 {
		return false
	}
	res := exprString(t.Results.List[0].Type)
	switch len(t.Params.List) {
	case 0:
		return res == "tea.Msg"
	case 1:
		return res == "error" && exprString(t.Params.List[0].Type) == "context.Context"
	}
	return false
}

func exprString(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return exprString(x.X) + "." + x.Sel.Name
	}
	return ""
}
