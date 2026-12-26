package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/amasok/yugao/internal/app"
	"github.com/amasok/yugao/internal/domain/outbox"
	"github.com/amasok/yugao/internal/domain/review"
	"github.com/amasok/yugao/internal/i18n"
	"github.com/amasok/yugao/internal/readmodel"
	"github.com/amasok/yugao/internal/termsafe"
)

// The places and states of design-screens.md 2 章 (key-hints stage 2) on the review
// screen's Model: the list, the overview, the openspec tab, the confirmation screens, the
// group, the history and @. TestKeyHintsTable runs them with those of 1 章.
func hintCases2() []hintCase {
	sample := []readmodel.DiffFile{sampleFile()}
	base := func(l i18n.Lang, w, h int, mod func(m *Model)) *Model {
		return hintDiff(l, w, h, sample, mod)
	}
	ov := func(mod func(m *Model)) func(t *testing.T, l i18n.Lang, w, h int) *Model {
		return func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := base(l, w, h, func(m *Model) {
				m.opt.Publish = &app.Publish{}
				if mod != nil {
					mod(m)
				}
			})
			m.stack[len(m.stack)-1] = m.newTabs(tabOverview)
			return m
		}
	}
	published := func(mod func(m *Model)) func(m *Model) {
		return func(m *Model) {
			m.ov.State, m.ov.PRNumber = "published", 7
			m.ov.GH = &readmodel.GHBoard{State: "OPEN"}
			if mod != nil {
				mod(m)
			}
		}
	}
	approved := func(m *Model) {
		m.ov.Merge = &readmodel.MergeState{Ready: true, State: "CLEAN"}
		m.ov.PR = &readmodel.PRState{State: "OPEN", ReviewDecision: "APPROVED",
			Reviewers: []readmodel.PRReviewer{{Login: "octocat", State: "APPROVED", Insider: true}}}
	}
	failed := func(approval string) []readmodel.PublishOp {
		return []readmodel.PublishOp{{ID: "op1", Approval: approval, Kind: "k", State: "failed"}}
	}
	push := func(v func() view, mod func(m *Model)) func(t *testing.T, l i18n.Lang, w, h int) *Model {
		return func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := base(l, w, h, mod)
			m.pushView(v())
			return m
		}
	}
	only := func(v func() view, mod func(m *Model)) func(t *testing.T, l i18n.Lang, w, h int) *Model {
		return func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := base(l, w, h, mod)
			m.stack = []view{v()}
			return m
		}
	}
	sync := func(m *Model) { m.opt.Sync = &app.Sync{} }
	plain := readmodel.PublishPreview{ChangeID: "chg_x", Repo: "octo/hello", Base: "main", Head: "feat/x", Title: "題"}
	theirs := func(m *Model) { m.ov.Role = "theirs" }
	// body is the title and body's screen, on line n (0: the title) after keys.
	body := func(n int, ths []readmodel.Thread, keys ...string) func(t *testing.T, l i18n.Lang, w, h int) *Model {
		return func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := base(l, w, h, func(m *Model) { m.ov.Threads = ths })
			setTexts(m, "題", "a\nb\nc")
			m.openBody("")
			if n >= 0 {
				onBody(t, m, n)
			}
			press(m, keys...)
			return m
		}
	}
	about := []readmodel.Thread{aboutThread("th_b", review.PartBody, 2, 2, "長い")}
	done := []readmodel.Thread{resolvedThread(about[0])}
	return []hintCase{
		// body-threads design-screens.md 2 章
		{"body, the title", body(0, nil), []string{"c", "?"}, []i18n.Text{tBodyKeyTitle}},
		{"body, a line", body(1, about), []string{"c", "V", "}", "?"}, []i18n.Text{tBodyKeyLine}},
		{"body, a range", body(1, about, "V"), []string{"j/k", "c", "esc", "?"}, []i18n.Text{tBodyKeyRange}},
		{"body, a thread", body(-1, about), []string{"r", "X", "z", "enter", "}/{", "?"}, nil},
		{"body, a folded thread", body(1, done, "}"), []string{"z", "enter", "}/{", "?"}, []i18n.Text{tKeyUnfold}},
		// 2.3
		{"list, pulling in", only(func() view { return &listView{} }, sync), []string{"enter", "N", "O", "r", "/", "?"}, nil},
		{"list", only(func() view { return &listView{} }, nil), []string{"enter", "/", "?"}, nil},
		{"list filtering", only(func() view { return &listView{filtering: true} }, nil), []string{"文字", "enter", "esc"}, []i18n.Text{tKeySet}},
		// 2.4
		{"overview, before the PR", ov(nil), []string{"P", "d", "t", "s", "C", "?"}, []i18n.Text{tKeyPublish}},
		{"overview, before the PR, stuck", ov(func(m *Model) { m.ov.Outbox = failed("publish_pr") }), []string{"P", "r", "x", "d", "t", "?"}, []i18n.Text{tKeyReapproveP}},
		{"overview, before the PR, the agent's", ov(func(m *Model) { m.ov.Turn = "agent" }), []string{"T", "d", "t", "C", "?"}, nil},
		{"overview, after the PR", ov(published(nil)), []string{"S", "enter", "d", "t", "s", "?"}, []i18n.Text{tKeySendReplies}},
		{"overview, after the PR, approved", ov(published(approved)), []string{"M", "d", "t", "o", "?"}, []i18n.Text{tKeyMerge}},
		{"overview, after the PR, approved, a line to paste", ov(published(func(m *Model) { approved(m); m.paste = map[string]string{m.ov.ID: "x"} })),
			[]string{"M", "d", "t", "c", "?"}, []i18n.Text{tKeyMerge}},
		{"overview, after the PR, approved, a reply to send", ov(published(func(m *Model) {
			approved(m)
			m.ov.Threads = sentThreads()
			m.ov.Threads[0].ReplyDraft = &readmodel.ReplyDraft{ID: "rd_1", Body: "x", AuthorKind: "user", State: "draft", Picked: true}
		})), []string{"M", "S", "d", "t", "?"}, []i18n.Text{tKeyMerge}},
		{"overview, after the PR, approved, not to be merged yet", ov(published(func(m *Model) { approved(m); m.ov.Merge = &readmodel.MergeState{Why: []termsafe.Text{"x"}} })),
			[]string{"S", "enter", "d", "t", "s", "?"}, []i18n.Text{tKeySendReplies}},
		{"overview, after the PR, sending", ov(published(func(m *Model) {
			m.ov.Outbox = []readmodel.PublishOp{{ID: "op1", Approval: "respond_pr", Kind: "k", State: "pending"}}
		})), []string{"enter", "d", "t", "s", "C", "?"}, []i18n.Text{tKeyWholeComment}},
		{"overview, after the PR, a line to paste", ov(published(func(m *Model) { m.paste = map[string]string{m.ov.ID: "x"} })),
			[]string{"S", "enter", "d", "t", "c", "?"}, []i18n.Text{tKeyCopyPaste}},
		{"overview, after the PR, stuck", ov(published(func(m *Model) { m.ov.Outbox = failed("respond_pr") })), []string{"S", "r", "x", "d", "t", "?"}, []i18n.Text{tKeyReapproveS}},
		{"overview, after the PR, merge stuck", ov(published(func(m *Model) { m.ov.Outbox = failed(string(outbox.ApprovalMerge)) })), []string{"M", "r", "x", "d", "t", "?"}, nil},
		{"overview, after the PR, the agent's", ov(published(func(m *Model) { m.ov.Turn = "agent" })), []string{"T", "enter", "d", "t", "o", "?"}, nil},
		{"overview, the PR closed", ov(published(func(m *Model) { m.ov.GH.State = "CLOSED" })), []string{"X", "d", "t", "o", "?"}, nil},
		{"overview, the link unverified", ov(published(func(m *Model) { m.ov.GH.LinkUnverified = true })), []string{"X", "B", "d", "t", "o", "?"}, nil},
		{"overview, another's PR", ov(func(m *Model) { theirs(m); sync(m) }), []string{"d", "t", "C", "s", "F", "?"}, []i18n.Text{tKeyNewPush}},
		{"overview, another's PR with threads", ov(func(m *Model) { theirs(m); sync(m); m.ov.Threads = sentThreads() }), []string{"d", "t", "C", "s", "enter", "?"}, []i18n.Text{tKeyOpenThread}},
		{"overview, another's PR with threads and a new push", ov(func(m *Model) {
			theirs(m)
			sync(m)
			m.ov.Threads, m.ov.GH = sentThreads(), &readmodel.GHBoard{FetchNeeded: true}
		}), []string{"d", "t", "C", "s", "F", "?"}, []i18n.Text{tKeyNewPush}},
		{"overview, another's PR, the agent's", ov(func(m *Model) { theirs(m); m.ov.Turn = "agent" }), []string{"d", "t", "C", "T", "?"}, nil},
		{"overview, closed", ov(func(m *Model) { m.ov.State = "closed" }), []string{"d", "t", "m", "?"}, nil},
		{"overview, merged, GitHub's branch stuck", ov(func(m *Model) {
			m.ov.State, m.ov.Outbox = "closed", failed(string(outbox.ApprovalMerge))
		}), []string{"r", "x", "d", "t", "m", "?"}, nil},
		// 2.5
		{"openspec", func(t *testing.T, l i18n.Lang, w, h int) *Model {
			m := base(l, w, h, nil)
			m.stack[len(m.stack)-1] = m.newTabs(tabSpec)
			return m
		}, []string{"enter", "tab", "m", "d", "?"}, nil},
		// 2.6
		{"publish", push(func() view { return &pubView{pv: plain} }, nil), []string{"y", "e", "c", "r", "esc", "?"}, nil},
		{"publish, unreviewed", push(func() view { p := plain; p.Unreviewed = 1; return &pubView{pv: p} }, nil), []string{"y", "e", "c", "d", "esc", "?"}, nil},
		{"publish, reviewers", push(func() view { return &pubView{pv: plain, revOn: true} }, nil), []string{"space", "a", "r", "?"}, nil},
		{"publish, a name", push(func() view { return &pubView{pv: plain, add: &nameInput{}} }, nil), []string{"enter", "esc"}, nil},
		{"publish, the diff", push(func() view { return &pubView{pv: plain, showDiff: true} }, nil), []string{"d", "esc", "?"}, nil},
		{"send, another's PR", push(func() view { return reviewSend(sendAllPV("chg_x")) }, nil), []string{"y", "space", "p", "v", "esc", "?"}, nil},
		{"send, one's PR", push(func() view { return respSend(respPV("chg_x")) }, nil), []string{"y", "space", "p", "e", "esc", "?"}, nil},
		{"send, stacked", push(func() view { pv := sendAllPV("chg_x"); pv.SendMode = readmodel.SendPending; return reviewSend(pv) }, nil),
			[]string{"y", "space", "p", "esc", "?"}, []i18n.Text{tSendKeysYStack}},
		{"send, the diff", push(func() view { v := respSend(respPV("chg_x")); v.showDiff = true; return v }, nil), []string{"d", "esc", "?"}, nil},
		{"send, a name", push(func() view { v := respSend(respPV("chg_x")); v.add = &nameInput{}; return v }, nil), []string{"enter", "esc"}, nil},
		{"edit", push(func() view { return &editView{} }, nil), []string{"y", "e", "c", "d", "x", "?"}, nil},
		{"edit, moved on GitHub", push(func() view { return &editView{blocked: &app.EditBlockedError{Moved: true}} }, nil), []string{"e", "?"}, nil},
		{"edit, blocked", push(func() view { return &editView{blocked: &app.EditBlockedError{}} }, nil), []string{"?"}, nil},
		{"link", push(func() view { return &linkView{} }, nil), []string{"y", "d", "?"}, nil},
		{"link, cannot", push(func() view { return &linkView{reasons: []string{"x"}} }, nil), []string{"d", "B", "?"}, nil},
		{"link, choose", push(func() view { return &linkPickView{got: oneChoice()} }, nil), []string{"y", "o", "esc", "?"}, nil},
		{"linked", push(func() view { return &linkedView{} }, nil), []string{"u", "?"}, nil},
		{"merge", push(func() view { return &mergeView{pv: mergePreview("chg_x")} }, nil), []string{"y", "1-3", "esc", "?"}, nil},
		{"merge, the cleanup", push(func() view { return mergeCleaning("chg_x", nil) }, nil), []string{"y", "1-3", "space", "esc", "?"}, nil},
		{"fast-forward", push(func() view { return &ffView{pv: ffPreview("chg_x")} }, nil), []string{"y", "esc", "?"}, nil},
		// 2.7・2.8
		{"history", push(func() view { return &historyView{} }, nil), []string{"enter", "?"}, nil},
		// 2.9
		{"ask, one's PR", push(func() view { return &askView{change: "chg_x", ta: newTextarea()} }, published(nil)), []string{"tab", "i/r/f/a", "space", "ctrl+s", "esc"}, nil},
		{"ask, another's PR", push(func() view { return &askView{change: "chg_x", ta: newTextarea()} }, func(m *Model) { theirs(m); m.ov.PRNumber = 9 }), []string{"tab", "i/v/a", "space", "ctrl+s", "esc"}, nil},
		{"ask, before the PR", push(func() view { return &askView{change: "chg_x", ta: newTextarea()} }, nil), []string{"tab", "i/r/f/a", "space", "ctrl+s", "esc"}, nil},
	}
}

// crossCase is a place and state of design-screens.md 2.1・2.2・2.10 on the dashboard or
// the repositories, and the keys its line shows.
type crossCase struct {
	name string
	make func(t *testing.T, w, h int) *CrossModel
	keys []string
	has  []i18n.Text
	// help is the page's own part of the key list (nil: a window ? does not open).
	help []i18n.Text
}

func crossCases() []crossCase {
	dash := func(mod func(t *testing.T, c *CrossModel)) func(t *testing.T, w, h int) *CrossModel {
		return func(t *testing.T, w, h int) *CrossModel {
			c := dashModel(t, w, h)
			if mod != nil {
				mod(t, c)
			}
			return c
		}
	}
	noPreview := func(t *testing.T, c *CrossModel) { c.dash.preview, c.dash.previewSet = false, true }
	withPreview := func(t *testing.T, c *CrossModel) { c.dash.preview, c.dash.previewSet = true, true }
	onRow := func(t *testing.T, c *CrossModel, ok func(r readmodel.DashRow) bool) {
		t.Helper()
		for _, r := range c.dashRows() {
			if ok(r) {
				c.dash.sel[c.dash.sec] = r.ID()
				return
			}
		}
		t.Fatalf("no such row among %d", len(c.dashRows()))
	}
	askable := func(t *testing.T, c *CrossModel) {
		onRow(t, c, func(r readmodel.DashRow) bool { _, _, ok := c.dashAskRow(r); return ok })
	}
	notAskable := func(t *testing.T, c *CrossModel) {
		onRow(t, c, func(r readmodel.DashRow) bool { _, _, ok := c.dashAskRow(r); return !ok })
	}
	sec4 := func(kind readmodel.DashKind) func(t *testing.T, w, h int) *CrossModel {
		return func(t *testing.T, w, h int) *CrossModel {
			c := approvalsModel(t, w, h)
			noPreview(t, c)
			onRow(t, c, func(r readmodel.DashRow) bool { return r.Kind == kind })
			return c
		}
	}
	repos := func(mod func(c *CrossModel)) func(t *testing.T, w, h int) *CrossModel {
		return func(t *testing.T, w, h int) *CrossModel {
			c := dashModel(t, w, h)
			rpress(c, "R")
			if mod != nil {
				mod(c)
			}
			return c
		}
	}
	return []crossCase{
		// 2.1
		{"dashboard", dash(func(t *testing.T, c *CrossModel) { noPreview(t, c); askable(t, c) }),
			[]string{"enter", "@", "p", "f", "R", "?"}, []i18n.Text{tDashKeyPreview}, dashHelpTexts},
		{"dashboard, not to ask", dash(func(t *testing.T, c *CrossModel) { noPreview(t, c); notAskable(t, c) }), // (#318: not imported)
			[]string{"enter", "p", "f", "R", "?"}, nil, dashHelpTexts},
		{"dashboard, filtered", dash(func(t *testing.T, c *CrossModel) {
			noPreview(t, c)
			askable(t, c)
			c.dash.filters[c.dash.sec] = dashFilter{is: []string{"new"}}
			askable(t, c)
		}), []string{"enter", "@", "p", "F", "R", "?"}, []i18n.Text{tKeyUnfilter}, dashHelpTexts},
		{"dashboard, the preview", dash(func(t *testing.T, c *CrossModel) { withPreview(t, c); askable(t, c) }),
			[]string{"enter", "@", "gt/gT", "p", "f", "?"}, []i18n.Text{tDashKeyHide}, dashHelpTexts},
		{"dashboard, typing", dash(func(t *testing.T, c *CrossModel) { rpress(c, "/") }), []string{"enter", "esc"}, nil, nil},
		{"dashboard, no row", dash(func(t *testing.T, c *CrossModel) {
			c.dash.filters[c.dash.sec] = dashFilter{is: []string{"closed"}}
			if len(c.dashRows()) != 0 {
				t.Fatalf("rows left: %d", len(c.dashRows()))
			}
		}), []string{"F", "R", "g", "?"}, []i18n.Text{tKeyUnfilter}, dashHelpTexts}, // the filter left none
		{"section 4, a request", sec4(readmodel.DashRequest), []string{"c", "}/{", "enter", "S", "?"}, []i18n.Text{tDashKeySend}, dashHelpTexts},
		{"section 4, an approval", sec4(readmodel.DashApproval), []string{"enter", "?"}, []i18n.Text{tDashKeyOpenSend}, dashHelpTexts},
		{"section 4, a review", func(t *testing.T, w, h int) *CrossModel {
			c := marksModel(t, w, h, marksRepos())
			rpress(c, "4")
			noPreview(t, c)
			onRow(t, c, func(r readmodel.DashRow) bool { return r.Kind == readmodel.DashTheirs })
			return c
		}, []string{"enter", "?"}, []i18n.Text{tDashKeyOpenSend}, dashHelpTexts},
		// 2.2
		{"repositories", repos(nil), []string{"enter", "/", "a", "x", "p", "?"}, nil, tReposHelp},
		{"repositories, typing", repos(func(c *CrossModel) { rpress(c, "/") }), []string{"enter", "esc"}, []i18n.Text{tKeyClearIt}, nil},
	}
}

// T1・T2 on the dashboard and the repositories (design-screens.md 2.1・2.2): one line of at
// most six items within 78 cells at 80, its keys as the table says, each in the page's
// part of its key list; "? all keys" only where ? opens it.
func TestCrossKeyHintsTable(t *testing.T) {
	t.Parallel()
	for _, tc := range crossCases() {
		for _, sz := range [][2]int{{80, 24}, {100, 30}} {
			for _, l := range []i18n.Lang{i18n.Ja, i18n.En} {
				label := fmt.Sprintf("%s %dx%d %v", tc.name, sz[0], sz[1], l)
				c := tc.make(t, sz[0], sz[1])
				c.lang = l
				frame := strings.Split(ansi.Strip(c.render()), "\n")
				line := strings.TrimRight(frame[len(frame)-1], " ")
				if w := cellWidth(line) - 1; w > sz[0]-2 {
					t.Errorf("%s: %d cells: %q", label, w, line)
				}
				keys := hintKeys(line)
				if !slices.Equal(keys, tc.keys) {
					t.Errorf("%s: keys %q, want %q (%q)", label, keys, tc.keys, line)
				}
				for _, h := range tc.has {
					if !strings.Contains(line, h.In(l)) {
						t.Errorf("%s: no %q in %q", label, h.In(l), line)
					}
				}
				if (tc.help != nil) != c.helpReachable() {
					t.Errorf("%s: ? reachable %v", label, c.helpReachable())
				}
				if l != i18n.Ja || tc.help == nil {
					continue
				}
				own := texts(i18n.Ja, tc.help...)
				all := append(append(slices.Clone(own), tCrossHelpAnywhere.In(i18n.Ja)), texts(i18n.Ja, tDashHelpVim, tDashHelpVim2, tReposHelpVim)...)
				for _, k := range keys {
					in := own
					if k3Keys[k] {
						in = all
					}
					if k != "?" && !headsHave(in, k) {
						t.Errorf("%s: %q is not in the page's key list", label, k)
					}
				}
				// ? opens the key list where the line says so.
				rpress(c, "?")
				if !c.help {
					t.Errorf("%s: ? did not open the key list", label)
				}
			}
		}
	}
}

// The dashboard's line says @ only on a row @ asks on (dashAskRow, as dashAsk), and S in
// section 4 only where it opens the confirmation (dashSendRow, as dashSend).
func TestDashKeysFollowTheKeys(t *testing.T) {
	t.Parallel()
	c := dashModel(t, 100, 30)
	c.dash.preview, c.dash.previewSet = false, true
	for _, sec := range []string{"1", "2", "3"} {
		rpress(c, sec)
		for _, r := range c.dashRows() {
			c.dash.sel[c.dash.sec] = r.ID()
			_, _, ok := c.dashAskRow(r)
			if got := slices.Contains(hintKeys(c.dashKeys()), "@"); got != ok {
				t.Errorf("section %s %s: @ on the line %v, dashAskRow %v", sec, r.ID(), got, ok)
			}
		}
	}
	for _, a := range []*CrossModel{approvalsModel(t, 100, 30), groupMarksModel(t, 100)} {
		for _, r := range a.dashRows() {
			a.dash.sel[a.dash.sec] = r.ID()
			key := "S"
			if approvalRow(r) {
				key = "enter" // (which opens the same)
			}
			if got := slices.Contains(hintKeys(a.dashKeys()), key); got != a.dashCanSend(r) && key == "S" || !got && key == "enter" {
				t.Errorf("section 4 %s: %s on the line %v, dashCanSend %v", r.ID(), key, got, a.dashCanSend(r))
			}
		}
	}
}
