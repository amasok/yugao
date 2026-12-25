// Command helpkeys writes the tables of docs/guide/keys.md and docs/en/guide/keys.md from
// the TUI's own key list (the texts ? shows, in internal/tui), so that the page never tells
// of a key the program has not. It reads the source with go/parser and runs nothing.
//
//	go run -C scripts/helpkeys .           # rewrite the tables after changing a key list
//	go run -C scripts/helpkeys . -check    # fail when the pages and the code differ (site.yml)
//
// Only what is between the two markers of a page is written; the rest is by hand.
package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	startMark = "<!-- helpkeys:start (go run -C scripts/helpkeys .) -->"
	endMark   = "<!-- helpkeys:end -->"
)

// pair is a text in Japanese and English.
type pair [2]string

// screen is one table of the page: its heading, the texts of the key list it is made of
// and how to read them.
type screen struct {
	title pair
	open  pair     // how one gets there
	texts []string // variables of internal/tui: texts, or a keyTable (which has no label)
	label pair     // the screen's name at the head of a line, dropped
	subs  []sub
	under map[string]pair // the texts whose lines are a part of this name
}

// sub is a part of a screen with keys of its own: name as the key list has it, for the rest
// of its line or, when whole, until the next one.
type sub struct {
	name  pair
	whole bool
}

var screens = []screen{
	{title: pair{"どこでも", "Anywhere"}, open: pair{"どの画面でも効きます。", "These work on every screen."},
		texts: []string{"tHelpAnywhere", "tHelpHistory"}},
	{title: pair{"動く (vim の動き)", "Moving (vim keys)"}, open: pair{"レビューの画面で効きます。", "These work on the review screens."},
		texts: []string{"tHelpVimMove", "tHelpVimJump", "tHelpVimDiff"}},
	{title: pair{"入力欄", "Text input"}, open: pair{"コメントなどを書いているとき。キーは設定の `[keys]` で変えられます。", "While you type a comment and the like. `[keys]` in the settings changes the keys."},
		texts: []string{"tHelpInput"}, label: pair{"入力欄", "Entries"}},
	{title: pair{"ダッシュボード", "Dashboard"}, open: pair{"`yugao` を開くと、初めに出る画面です。", "The first screen `yugao` shows."},
		texts: []string{"tCrossHelpAnywhere", "tDashHelpVim", "tDashHelpVim2", "tDashHelp1", "tDashHelp3", "tDashHelpCopy", "tDashHelpFilter", "tDashHelpMarks", "tDashHelpReviewed", "tDashHelpLane", "tDashHelpTabs", "tDashHelpLeft", "tDashHelpLeftX", "tDashHelpSec4", "tDashHelpSec4Keys", "tDashHelpSec4Group", "tDashHelp5", "tDashHelp4", "tDashHelp6"},
		label: pair{"ダッシュボード", "Dashboard"},
		under: map[string]pair{"tDashHelpSec4": sec4, "tDashHelpSec4Keys": sec4, "tDashHelpSec4Group": sec4},
		subs:  []sub{{name: pair{"⚠ の行", "a ⚠ row"}}}},
	{title: pair{"レビューの画面のタブ", "Tabs of the review screen"}, open: pair{"変更を開くと出る 5 つのタブです。", "The five tabs an open change has."},
		texts: []string{"tTabsHelp", "tTabsHelpCopy", "tTabsHelpStack", "tHelpAsk", "tHelpSend"}, label: pair{"タブ", "tabs"}},
	{title: pair{"概要", "Overview"}, open: pair{"変更を `enter` で開くと出ます (タブ `1`)。", "Shown when `enter` opens a change (tab `1`)."},
		texts: []string{"tOverviewHelp", "tOverviewOpenHelp"}, label: pair{"概要", "Overview"},
		subs: []sub{{name: pair{"PR を出した変更", "With a PR"}, whole: true}, {name: pair{"ほかの人の PR", "Others' PRs"}, whole: true}}},
	{title: pair{"コメント", "Comments"}, open: pair{"タブ `2`。", "Tab `2`."},
		texts: []string{"tComHelp"}, label: pair{"コメント", "Comments"}},
	{title: pair{"差分", "Diff"}, open: pair{"タブ `3`。概要の `d` でも開きます。", "Tab `3`, or `d` on the overview."},
		texts: []string{"tDiffHelp"}, label: pair{"差分", "Diff"}},
	{title: pair{"ファイル一覧", "File list"}, open: pair{"差分の `f` (木が出ていないとき)。", "`f` on the diff, when the tree is not shown."},
		texts: []string{"tFilesHelp"}, label: pair{"ファイル", "Files"}},
	{title: pair{"Markdown のプレビュー", "Markdown preview"}, open: pair{"差分で `.md` のファイルを見ているときの `p`。", "`p` on the diff of a `.md` file."},
		texts: []string{"tPreviewHelp"}, label: pair{"プレビュー", "Preview"}},
	{title: pair{"openspec", "openspec"}, open: pair{"タブ `4`。", "Tab `4`."},
		texts: []string{"tSpecHelp"}, label: pair{"openspec", "openspec"}},
	{title: pair{"agent (エージェントとの会話)", "agent (the talk with the agent)"}, open: pair{"タブ `5`。`A` でも開きます。", "Tab `5`, or `A`."},
		texts: []string{"agentKeys"}},
	{title: pair{"agent に頼む", "Ask the agent"}, open: pair{"概要かダッシュボードの行で `@`。", "`@` on the overview or on a row of the dashboard."},
		texts: []string{"tAskKeys", "tAskKeysTheirs"}},
	{title: pair{"artifacts (PR に付いた文書)", "Artifacts (documents on a pull request)"}, open: pair{"PR のある変更の概要で `a`。", "`a` on the overview of a change with a pull request."},
		texts: []string{"artifactsKeys"}},
	{title: pair{"artifact の本文", "An artifact's body"}, open: pair{"artifacts の一覧で `enter`。", "`enter` on the list of artifacts."},
		texts: []string{"artifactKeys"}},
	{title: pair{"スレッド", "Thread"}, open: pair{"ローカルのスレッドの上で `enter`。", "`enter` on a local thread."},
		texts: []string{"tThreadHelp"}, label: pair{"スレッド", "Thread"}},
	{title: pair{"対応の画面", "Responses"}, open: pair{"PR に届いた GitHub のスレッドの上で `enter`。", "`enter` on a GitHub thread of the pull request."},
		texts: []string{"tResponseHelp"}, label: pair{"対応の画面", "Responses"},
		subs: []sub{{name: pair{"受け入れ待ちの案では", "on a proposal waiting:"}}}},
	{title: pair{"題と本文", "Title and body"}, open: pair{"概要か PR を出す確認の画面で `c`。", "`c` on the overview or before opening the pull request."},
		texts: []string{"tBodyHelp"}, label: pair{"題と本文", "Title/body"},
		subs: []sub{{name: pair{"スレッドの上", "On a thread:"}}, {name: pair{"書き換え案の上", "On a rewrite:"}}}},
	{title: pair{"PR を出す確認の画面", "Before opening the pull request"}, open: pair{"まだ PR のない段が下にあるときの、概要の `P`。組の画面の件の `enter` でも開きます。", "`P` on the overview, with layers under it that have no pull request yet. `enter` on an item of a group opens it too."},
		texts: []string{"tPubHelp"}, label: pair{"確認の画面", "Confirm"}},
	{title: pair{"送るもの", "To send"}, open: pair{"変更のどのタブ・画面でも `S` (PR を出す前・自分の PR・ほかの人の PR)。push・PR・題と本文・レビュー・返信・解決・レビューの依頼・artifact を、1 つの一覧から `y` 1 回で送ります。概要の `P`・`E` でも、その行から開きます。", "`S` on any tab or screen of a change: before its pull request, with it, and on another's. One `y` sends the push, the pull request, the title and body, the review, replies, resolved threads, review requests and artifacts of one list. `P` and `E` on the overview open it on their row."},
		texts: []string{"toSendKeys"}},
	{title: pair{"送るものの中身", "The contents of one to send"}, open: pair{"「送るもの」の行で `enter`。", "`enter` on a row of the list to send."},
		texts: []string{"toSendItemKeys"}},
	{title: pair{"送る前の確認", "Before sending a review"}, open: pair{"組の画面の件の `enter`。", "`enter` on an item of a group."},
		texts: []string{"tSendAllHelp"}, label: pair{"送る前の確認", "Before sending"}},
	{title: pair{"merge", "Merge"}, open: pair{"概要の `M`。", "`M` on the overview."},
		texts: []string{"tMergeHelp"}, label: pair{"merge", "Merge"}},
	{title: pair{"題と本文の書き換え", "Rewriting a pull request's title and body"}, open: pair{"組の画面の、題と本文の件で `enter`。(1 件だけなら、概要の `E` で「送るもの」のその行が開きます。)", "`enter` on the title and body of a group. (For one alone, `E` on the overview opens its row of the list to send.)"},
		texts: []string{"tEditHelp"}, label: pair{"書き換え", "Rewrite"},
		subs: []sub{{name: pair{"開けないとき (案の後に GitHub で変わった):", "When it cannot open (GitHub changed after the proposal):"}}}},
	{title: pair{"早送り", "Fast-forward"}, open: pair{"概要の `F`。", "`F` on the overview."},
		texts: []string{"tFFHelp"}, label: pair{"早送り", "Fast-forward"}},
	{title: pair{"PR を結ぶ (取り込みの案)", "Linking a pull request"}, open: pair{"エージェントの取り込みの案があるとき、概要の `B`。", "`B` on the overview, when an agent proposed the link."},
		texts: []string{"tLinkHelp"}, label: pair{"取り込み", "Link"}},
	{title: pair{"つなぐ PR を選ぶ", "Choosing the pull request to link"}, open: pair{"PR を出す前の自分の変更で、概要の `B` (取り込みの案が無いとき)。", "`B` on the overview of a change of your own before its pull request (with no proposal of a link)."},
		texts: []string{"tLinkPickHelp"}, label: pair{"PR をつなぐ", "Link a PR"}},
	{title: pair{"つないでいる PR", "The pull request linked automatically"}, open: pair{"自動でつないだ PR があるとき、概要の `B`。", "`B` on the overview, when the pull request was linked automatically."},
		texts: []string{"tLinkedHelp"}, label: pair{"つないでいる PR", "Linked PR"}},
	{title: pair{"base を合わせる", "Aligning the base"}, open: pair{"GitHub で PR の base が変わったとき、概要かダッシュボードの `b`。", "`b` on the overview or the dashboard, when GitHub changed the pull request's base."},
		texts: []string{"tAlignHelp"}, label: pair{"base を合わせる", "Align the base"}},
	{title: pair{"積み直し", "Stacking again"}, open: pair{"PR の重なりで下の段が変わったとき、自分の段の概要・差分かダッシュボードの `b`。読むだけの画面です。", "`b` on the overview, the diff or the dashboard of a layer of your own, when a lower layer of the stack changed. It only reads."},
		texts: []string{"tRestackHelp"}, label: pair{"積み直し", "Stack again"}},
	{title: pair{"base を変える", "Changing the base"}, open: pair{"PR を出す前の自分の変更で、概要・差分かダッシュボードの `b`。", "`b` on the overview, the diff or the dashboard, on a change of your own before its pull request."},
		texts: []string{"tSetBaseHelp"}, label: pair{"base を変える", "Change the base"}},
	{title: pair{"組の画面", "Group of approvals"}, open: pair{"ダッシュボードの `4 承認待ち` の `◆ 組` の帯で `enter`。", "`enter` on a `◆ group` band in the dashboard's section 4."},
		texts: []string{"tGroupHelp", "tConfirmGroupHelp"}, label: pair{"組の画面", "Group"},
		subs: []sub{{name: pair{"組の件", "Group item"}}}},
	{title: pair{"一覧 (1 つのリポジトリ)", "List (one repository)"}, open: pair{"リポジトリの管理の行で `enter`。", "`enter` on a row of the repositories."},
		texts: []string{"tListHelp"}, label: pair{"一覧", "List"}},
	{title: pair{"リポジトリの管理", "Repositories"}, open: pair{"ダッシュボードの `R`。", "`R` on the dashboard."},
		texts: []string{"tReposHelpVim", "tReposHelp1", "tReposHelp2", "tReposHelpDash", "tReposHelp3", "tReposHelp4", "tReposHelp5", "tReposHelp6"},
		label: pair{"リポジトリの管理", "Repositories"}},
	{title: pair{"参照", "References"}, open: pair{"概要の `R`。", "`R` on the overview."},
		texts: []string{"tRefsKeys"}},
	{title: pair{"移動の履歴", "History"}, open: pair{"`gh`。", "`gh`."},
		texts: []string{"tHistoryHelp"}, label: pair{"移動の履歴", "history"}},
}

// notKeys are the texts of internal/tui named like a key list that are none.
var notKeys = map[string]bool{
	"tHelpSecAnywhere": true, "tHelpSecVim": true, "tHelpSecScreen": true, "tHelpHintNote": true,
	"tHelpTitle": true, "tDashTypeHelp": true, "tDashHelpTitle": true, "tDashHelpBack": true, "tReposHelpTitle": true, "tReposHelp": true,
}

// verbs fill the %s of a text: the keys [keys] has when nothing is set (settings), and what
// ? shows of A.
var verbs = map[string][]any{
	"tHelpInput":     {"ctrl+s", "ctrl+e", "ctrl+p"},
	"tHelpAsk":       {"A"},
	"tAskKeys":       {"ctrl+s"},
	"tAskKeysTheirs": {"ctrl+s"},
}

// prose are items that begin like a key and are not one.
var prose = []string{
	"2 の灰色の行は",
	"4 承認待ち: agent に",
	"4 approvals: the requests",
	"↓ 手元にない",
	"↓ not here",
}

// sec4 is the part of the dashboard's keys for its section 4.
var sec4 = pair{"4 承認待ち", "Section 4, approvals"}

// intro are words before an item that say nothing of it alone.
var intro = []string{"セクション: ", "sections: "}

// heads are items that only name what follows them.
var heads = map[string]bool{"相談": true, "Agent": true, "送る": true, "Sending": true}

// clearer has what an item does in more words, where the key list, short of room, says it
// in one. An item no longer in the list fails the run, so that none goes stale.
var clearer = [2]map[string]string{
	{
		"j/k 1 つ": "1 つ下・上へ",
		"O 設定したコマンドに PR を渡す ([open] command)": "設定した自分のコマンドに PR を渡す (設定 `[open] command` があるときだけ)",
		"gg/G 先頭・最後":                      "先頭へ・最後へ",
		"home/G 先頭・最後":                    "先頭へ・最後へ",
		"ctrl+d/ctrl+u 半画面":               "半画面ずつ下・上へ送る",
		"ctrl+f/ctrl+b 1 画面":              "1 画面ずつ下・上へ送る",
		"ctrl+d/ctrl+u・ctrl+f/ctrl+b 半画面": "半画面ずつ下・上へ送る",
		"1〜5・gt/gT タブ":                    "タブを番号で選ぶ・次と前のタブへ",
		"1〜4 セクション":                       "セクションを選ぶ",
		"1 レビュー待ち":                        "レビュー待ちのセクション (ほかの人の PR)",
		"2 自分の PR":                        "自分の PR のセクション",
		"3 ローカルの変更":                       "ローカルの変更のセクション (PR を出す前)",
		"4 承認待ち":                          "承認待ちのセクション",
		"ctrl+e $EDITOR":                  "エディター (`$EDITOR`) で書く",
		"ctrl+o 届いた先へ":                    "`yugao tui open` で届いた先へ移る",
		"V 範囲":                            "行の範囲を選ぶ",
		"C 全体のコメント":                       "変更全体へのコメントを書く",
		"d 差分":                            "差分を開く",
		"t コメント":                          "コメントのタブを開く",
		"enter スレッド":                      "スレッドを開く",
		"s 渡す":                            "エージェントに番を渡す",
		"T 取り戻す":                          "エージェントから番を取り戻す",
		"n 渡さない":                          "渡す・渡さないを切り替える",
		"ctrl+r 取り込む":                     "GitHub から PR の様子とレビューを取り込む",
		"e 直す (なければ書く)":                   "返信の下書きを直す (なければ書く)",
		"t Asana":                         "Asana のタスクのリンクを入れる / 外す",
		"a 足す":                            "レビューを頼む人を足す",
		"p 送り方":                           "送り方を切り替える (すぐ送る / GitHub の下書きのレビューに積む)",
		"v 種類":                            "レビューの種類を切り替える (コメント / 承認 / 変更を求める)",
		"tab 欄":                           "次の欄へ",
		"r/f/a 何を頼むか":                     "頼むことを選ぶ: `r` 返信の案 (PR を出す前はレビュー)・`f` 指摘を直す・`a` 一言で頼む",
		"v/a 何を頼むか":                       "ほかの人の PR で頼むことを選ぶ: `v` PR 全体のレビュー・`a` 一言で頼む",

		"c コメント (ほかの人の PR では GitHub に送る行の下書き)": "カーソルの行にコメントを書く (ほかの人の PR では GitHub に送る行の下書き)",
	},
	{
		"j/k one": "one down / up",
		"O hand the PR to your command ([open] command)": "hand the pull request to your own command (only with `[open] command` in the settings)",
		"gg/G top/end":                               "to the top / the end",
		"home/G first / last":                        "to the first / the last",
		"ctrl+d/ctrl+u half page":                    "half a page down / up",
		"ctrl+f/ctrl+b page":                         "a page down / up",
		"ctrl+d/ctrl+u half a screen":                "half a screen down / up",
		"ctrl+f/ctrl+b a screen":                     "a screen down / up",
		"ctrl+d/ctrl+u, ctrl+f/ctrl+b half a screen": "half a screen down / up",
		"1-5 gt/gT tabs":                             "pick a tab by number; next / previous tab",
		"1-4 section":                                "pick a section",
		"1 to review":                                "the section to review (others' PRs)",
		"2 my PRs":                                   "the section of my PRs",
		"3 local changes":                            "the section of local changes (no PR yet)",
		"4 approvals":                                "the section of approvals",
		"ctrl+e $EDITOR":                             "write it in your editor (`$EDITOR`)",
		"ctrl+o to arrival":                          "go to the place `yugao tui open` sent",
		"V range":                                    "select a range of lines",
		"C whole comment":                            "comment on the whole change",
		"d diff":                                     "open the diff",
		"t comments":                                 "open the comments' tab",
		"enter thread":                               "open the thread",
		"s hand":                                     "hand the turn to the agent",
		"T take back":                                "take the turn back from the agent",
		"n do not hand":                              "switch between handing it and not",
		"ctrl+r pull in":                             "read the PR and its reviews from GitHub",
		"ctrl+r take in":                             "read the PR and its reviews from GitHub",
		"e edit (or write)":                          "edit the reply draft (or write one)",
		"t Asana":                                    "put the Asana task's link in / take it out",
		"a add":                                      "add a reviewer",
		"p how to send":                              "switch how to send (now / to a pending review on GitHub)",
		"v kind":                                     "switch the kind of review (comment / approve / request changes)",
		"tab field":                                  "to the next field",
		"r/f/a what to ask":                          "pick what to ask: `r` drafts of the replies (before the PR: a review), `f` fix the comments, `a` ask in one line",
		"v/a what to ask":                            "on another person's PR, pick what to ask: `v` review the whole PR, `a` ask in one line",

		"c comment (another's PR: line draft to send to GitHub)": "comment on the line (on another's PR: a line draft to send to GitHub)",
	},
}

func main() {
	check := flag.Bool("check", false, "write nothing, and fail when a page is not what the code gives")
	root := flag.String("root", "../..", "the repository")
	flag.Parse()
	if err := run(*root, *check); err != nil {
		fmt.Fprintln(os.Stderr, "helpkeys:", err)
		os.Exit(1)
	}
}

func run(root string, check bool) error {
	texts, tables, err := readTexts(filepath.Join(root, "internal/tui"))
	if err != nil {
		return err
	}
	if left := missing(texts, tables); len(left) > 0 {
		return fmt.Errorf("key lists of internal/tui in no table of scripts/helpkeys (add them to screens, or to notKeys): %s", strings.Join(left, ", "))
	}
	for l, name := range pages {
		file := filepath.Join(root, name)
		old, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		out, err := page(string(old), texts, l)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if out == string(old) {
			continue
		}
		if check {
			return fmt.Errorf("%s is not what the TUI's key list says: run go run -C scripts/helpkeys . and commit it", name)
		}
		if err := os.WriteFile(file, []byte(out), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// pages are the files written, by the language's place in a pair.
var pages = [2]string{"docs/guide/keys.md", "docs/en/guide/keys.md"}

// page is old with the tables between the markers made again.
func page(old string, texts map[string]pair, l int) (string, error) {
	head, rest, ok := strings.Cut(old, startMark)
	_, tail, ok2 := strings.Cut(rest, endMark)
	if !ok || !ok2 {
		return "", fmt.Errorf("the markers are missing")
	}
	t, err := tables(texts, l)
	if err != nil {
		return "", err
	}
	return head + startMark + "\n\n" + t + endMark + tail, nil
}

// readTexts is every i18n.New("…", "…") held by a variable of the package in dir, and every
// keyTable as the text of its items; tables are the names of the latter.
func readTexts(dir string) (out map[string]pair, tables map[string]bool, err error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, nil, err
	}
	out, tables = map[string]pair{}, map[string]bool{}
	lits := map[string]*ast.CompositeLit{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, nil, err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			v, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for i, name := range v.Names {
				if i < len(v.Values) {
					if p, ok := newText(v.Values[i]); ok {
						out[name.Name] = p
					} else if t, ok := keyTable(v.Values[i]); ok {
						lits[name.Name] = t
					}
				}
			}
			return true
		})
	}
	for name, t := range lits { // (once every text is read)
		p, err := tableText(t, out)
		if err != nil {
			return nil, nil, fmt.Errorf("the key table %s: %w", name, err)
		}
		out[name], tables[name] = p, true
	}
	return out, tables, nil
}

// newText is the pair of a call of i18n.New.
func newText(e ast.Expr) (pair, bool) {
	c, ok := e.(*ast.CallExpr)
	if !ok || len(c.Args) != 2 {
		return pair{}, false
	}
	s, ok := c.Fun.(*ast.SelectorExpr)
	if !ok || s.Sel.Name != "New" {
		return pair{}, false
	}
	if x, ok := s.X.(*ast.Ident); !ok || x.Name != "i18n" {
		return pair{}, false
	}
	ja, ok1 := literal(c.Args[0])
	en, ok2 := literal(c.Args[1])
	return pair{ja, en}, ok1 && ok2
}

// literal is a string literal, or some of them added.
func literal(e ast.Expr) (string, bool) {
	switch e := e.(type) {
	case *ast.BasicLit:
		s, err := strconv.Unquote(e.Value)
		return s, err == nil && e.Kind == token.STRING
	case *ast.BinaryExpr:
		a, ok := literal(e.X)
		b, ok2 := literal(e.Y)
		return a + b, ok && ok2 && e.Op == token.ADD
	}
	return "", false
}

// row is a line of a table, or a note under it when it has no keys.
type row struct{ keys, does string }

// part is a table with its notes; name is a sub's, empty for the screen's own.
type part struct {
	name  string
	rows  []row
	notes []string
}

// tables is the generated part of a page.
func tables(texts map[string]pair, l int) (string, error) {
	var b strings.Builder
	head := [2]string{"| キー | すること |\n|---|---|\n", "| Key | What it does |\n|---|---|\n"}[l]
	used := map[string]bool{} // the items clearer has
	for _, s := range screens {
		parts, err := s.parts(texts, l, used)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "## %s\n\n%s\n\n", s.title[l], s.open[l])
		for _, p := range parts {
			if p.name != "" {
				fmt.Fprintf(&b, "**%s**\n\n", strings.TrimSuffix(p.name, ":"))
			}
			if len(p.rows) > 0 {
				b.WriteString(head)
				for _, r := range p.rows {
					fmt.Fprintf(&b, "| %s | %s |\n", cell(r.keys), cell(r.does))
				}
				b.WriteString("\n")
			}
			for _, n := range p.notes {
				fmt.Fprintf(&b, "- %s\n", safe(n))
			}
			if len(p.notes) > 0 {
				b.WriteString("\n")
			}
		}
	}
	for it := range clearer[l] {
		if !used[it] {
			return "", fmt.Errorf("the key list has no item %q any more (mend clearer in scripts/helpkeys)", it)
		}
	}
	return b.String(), nil
}

// cell keeps a table's cell in one, and safe has no HTML in it.
func cell(s string) string { return strings.ReplaceAll(safe(s), "|", `\|`) }

var tag = regexp.MustCompile("`[^`]*`|<")

func safe(s string) string {
	return tag.ReplaceAllStringFunc(s, func(m string) string {
		if m == "<" {
			return "&lt;"
		}
		return m
	})
}

// startsSub reports whether a line begins with the name of one of the screen's parts.
func (s screen) startsSub(line string, l int) bool {
	for _, u := range s.subs {
		if strings.HasPrefix(line, u.name[l]) {
			return true
		}
	}
	return false
}

// parts are the screen's tables; the items of clearer it meets are put in used.
func (s screen) parts(texts map[string]pair, l int, used map[string]bool) ([]part, error) {
	own := &part{}
	all := []*part{own}
	cur := own
	stay := own // where a new line goes on
	seen := map[row]bool{}
	for _, name := range s.texts {
		if u, ok := s.under[name]; ok && stay.name != u[l] {
			stay = &part{name: u[l]}
			all = append(all, stay)
		} else if !ok && len(s.under) > 0 {
			stay = own
		}
		t, ok := texts[name]
		if !ok {
			return nil, fmt.Errorf("internal/tui has no text %s (mend the table of scripts/helpkeys)", name)
		}
		text := t[l]
		if n := strings.Count(text, "%s"); n != len(verbs[name]) {
			return nil, fmt.Errorf("%s has %d %%s, not %d", name, n, len(verbs[name]))
		} else if n > 0 {
			text = fmt.Sprintf(text, verbs[name]...)
		}
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(line)
			if !s.startsSub(line, l) {
				line = strings.TrimSpace(strings.TrimPrefix(line, s.label[l]))
			}
			cur = stay
			for _, it := range items(line) {
				for _, u := range s.subs {
					rest, ok := strings.CutPrefix(it, u.name[l])
					if !ok || (rest != "" && rest[0] != ' ') {
						continue
					}
					cur = &part{name: u.name[l]}
					all = append(all, cur)
					if u.whole {
						stay = cur
					}
					it = strings.TrimSpace(rest)
				}
				if it == "" || heads[it] {
					continue
				}
				for _, p := range intro {
					it = strings.TrimPrefix(it, p)
				}
				keys, does := split(it)
				if c, ok := clearer[l][it]; ok {
					used[it] = true
					does = c
				}
				if keys == "" {
					cur.notes = append(cur.notes, does)
					continue
				}
				if r := (row{keys, does}); !seen[r] || cur != own {
					seen[r] = true
					cur.rows = append(cur.rows, r)
				}
			}
		}
	}
	var out []part
	for _, p := range all {
		if len(p.rows)+len(p.notes) > 0 {
			out = append(out, *p)
		}
	}
	return out, nil
}

// items are a line's, two spaces or more apart, those inside brackets left whole.
func items(line string) []string {
	var out []string
	depth, from := 0, 0
	r := []rune(line)
	for i := 0; i < len(r); i++ {
		switch r[i] {
		case '(':
			depth++
		case ')':
			depth = max(depth-1, 0)
		case ' ':
			if depth == 0 && i+1 < len(r) && r[i+1] == ' ' {
				if s := strings.TrimSpace(string(r[from:i])); s != "" {
					out = append(out, s)
				}
				from = i + 1
			}
		}
	}
	if s := strings.TrimSpace(string(r[from:])); s != "" {
		out = append(out, s)
	}
	return out
}

// oneKey is a key as the list writes it.
var oneKey = regexp.MustCompile(`^(ctrl\+[a-z]|[Ee]nter|[Ee]sc|[Tt]ab|space|home|gg|gh|gt|gT|[\]\[][a-z]|[{}]|:42|[↑↓]+|[0-9][〜-][0-9]|[A-Za-z0-9@?<>=+/-])$`)

// keyWord reports whether a word is keys: one, or some joined by ・ , or /.
func keyWord(w string) bool {
	w = strings.TrimSuffix(strings.TrimSuffix(w, ","), ":")
	if oneKey.MatchString(w) {
		return true
	}
	ps := strings.FieldsFunc(w, func(r rune) bool { return r == '・' || r == '/' || r == ',' })
	for _, p := range ps {
		if !oneKey.MatchString(p) {
			return false
		}
	}
	return len(ps) > 1
}

// split takes an item apart into its keys (each in code quotes) and what they do; an item
// with no key at its head is a note.
func split(it string) (keys, does string) {
	for _, p := range prose {
		if strings.HasPrefix(it, p) {
			return "", it
		}
	}
	ws := strings.Split(it, " ")
	n := 0
	for n < len(ws) {
		w := ws[n]
		if n == 0 {
			if !keyWord(w) {
				return "", it
			}
			n++
			continue
		}
		prev := ws[n-1]
		switch {
		case w == "or" && n+1 < len(ws) && keyWord(ws[n+1]):
			n += 2
			continue
		case !keyWord(w):
		case strings.HasSuffix(prev, ","), strings.HasSuffix(prev, "ctrl+w"), prev == "<", strings.Contains(w, "/") && len(w) > 1:
			n++
			continue
		}
		break
	}
	if n == len(ws) {
		return "", it
	}
	return quote(strings.Join(ws[:n], " ")), strings.Join(ws[n:], " ")
}

var joint = regexp.MustCompile(`ctrl\+w [a-z]|[^\s・/,]+|/`)

// quote puts each key of a run in code quotes.
func quote(keys string) string {
	keys = strings.TrimSuffix(keys, ":")
	if oneKey.MatchString(keys) {
		return "`" + keys + "`"
	}
	return joint.ReplaceAllStringFunc(keys, func(k string) string {
		switch {
		case k == "/":
			return " / "
		case k == "or":
			return k
		}
		return "`" + k + "`"
	})
}

// missing are the key lists of internal/tui (its keyTables, and the texts named like a
// list) the tables leave out, sorted.
func missing(texts map[string]pair, tables map[string]bool) []string {
	used := map[string]bool{}
	for _, s := range screens {
		for _, t := range s.texts {
			used[t] = true
		}
	}
	var out []string
	for name := range texts {
		if (tables[name] || strings.Contains(name, "Help")) && !used[name] && !notKeys[name] {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}
