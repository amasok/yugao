package tui

import (
	"go/ast"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// T3 for the screens of stage 2 (design-screens.md 2 章): their keys' lines as they were
// before the line was cut to six, every key of them in the screen's key list (?).
var keysBeforeHints2 = []struct {
	name string
	v    view
	keys string
}{
	{"list", &listView{}, "esc 横断に戻る  enter 開く  N PR から始める  O ほかの人の PR  r 取り込む  / 絞り込み  ctrl+r 読み直す  q 終わる"},
	{"overview, published", newOverviewView(), "S 返信を送る  M merge  E 題と本文の書き換え  s 渡す  j/k 選ぶ  enter 開く  n 渡さない  ctrl+r 取り込む  c 貼る 1 行を写す  d 差分  t コメント  C 全体のコメント  F 早送り  o PR を開く  B 結び直す  X 閉じる"},
	{"overview, open", newOverviewView(), "P 承認し直す  r もう一度  x 捨てる  P PR を出す  T 取り戻す  s エージェントに渡す  B PR を結ぶ  F 新しい push を取ってくる  m 整形 / 生  j/k スクロール  @ agent に頼む"},
	{"openspec", &openspecTab{}, "j/k 動く  enter 開く  tab 木・中身  m 原文  d 差分へ  esc 戻る"},
	{"publish", &pubView{}, "y 承認して送る  e 題と本文を直す  D draft  t Asana  r レビュアー  a 足す  d 未レビューの差分  m 整形 / 生  j/k スクロール  esc やめる"},
	{"publish, reviewers", &pubView{}, "j/k 動く  space 入れる / 外す  a 足す  r/esc 段から出る"},
	{"send", &sendAllView{}, "y 承認して送る  p 送り方  v 種類  space 入れる/外す  + 全部  - 全部外す  t 解決も  a レビュアーを足す  d 未レビューの差分  tab 全文へ  enter 差分のその行へ  e 直す  m 原文/整形  ctrl+d/ctrl+u 全文  esc やめる"}, // (ctrl+d/u: the vim part's)
	{"edit", &editView{}, "y 承認して送る  e 直す  d 差分/全文  x 案を捨てる  j/k スクロール  esc 戻る"},
	{"link", &linkView{}, "y 承認して結ぶ  d 案を捨てる  j/k スクロール  esc 戻る"},
	{"merge", &mergeView{}, "y 承認して merge する  1/2/3 方法  esc やめる"},
	{"fast-forward", &ffView{}, "y 取り込む  j/k スクロール  esc やめる"},
	{"group", &groupView{}, "j/k 選ぶ  enter 件の確認の画面  x 外す  u 戻す  y まとめて承認  d 組を捨てる  esc 戻る"},
	{"history", &historyView{}, "j/k 動く  enter 移る  gg/G 先頭/最後  esc 閉じる"},
}

// The dashboard's and the repositories' lines before (tDashKeys, tDashKeys4,
// tDashKeys4Group, tReposKeys), each key in the page's key list.
var crossKeysBeforeHints = []struct {
	name string
	help []i18n.Text
	keys string
}{
	{"dashboard", dashHelpTexts, "j/k 動く  1-4・h/l セクション  ]u/]r 新しい返事・未返信の PR  f 絞る  / 文字で  F 外す  s 並び  p プレビュー  gt/gT タブ  enter 開く  @ 頼む  R リポジトリの管理  g GitHub  q 終わる"},
	{"section 4", dashHelpTexts, "j/k 選ぶ  }/{ 次・前の頼んだこと  a 受け入れる  e 直す  x 捨てる  enter PR のその場所へ  S 送る前の確認  c 取り消す"},
	{"section 4, groups", dashHelpTexts, "j/k 選ぶ  enter 組を開く  S 件の送る前の確認"},
	{"repositories", tReposHelp, "enter 開く  / 名前で絞る  a 登録  x 外す  p・P PR 予定の場所  W Web の鍵  g GitHub  esc ダッシュボード  q 終わる"},
}

// crossHelpHas is headsHave on a page's own part (help), then on the anywhere and vim
// parts (a page's vim part has its own moves: 1〜4, h/l). A digit is found in a range
// ("1〜4").
func crossHelpHas(help []i18n.Text, key string) bool {
	lines := append(texts(i18n.Ja, help...), tCrossHelpAnywhere.In(i18n.Ja))
	lines = append(lines, texts(i18n.Ja, tDashHelpVim, tDashHelpVim2, tReposHelpVim)...)
	if len(key) == 1 && key >= "1" && key <= "4" {
		return headsHave(lines, "1〜4")
	}
	return headsHave(lines, key)
}

// crossKeyAliases are the pages' names for a key the list calls otherwise (before
// keyAliases).
var crossKeyAliases = map[string]string{"home": "home", "left": "h", "right": "l", "tab": "l", "shift+tab": "h"}

// crossKeyAllow are the keys the pages take without them in the list, with why.
var crossKeyAllow = map[string]string{
	"t": "the second key of gt", "T": "the second key of gT",
	"u": "the second key of ]u/[u", "r": "the second key of ]r/[r",
	"]": "the first key of ]u, ]r, ]p", "[": "the first key of [u, [r, [p",
	"gg": "g g: GitHub read again, then g (home is in the vim part)",
}

func TestKeysBeforeHintsInHelp2(t *testing.T) {
	t.Parallel()
	m := &Model{lang: i18n.Ja}
	for _, tc := range keysBeforeHints2 {
		for _, k := range hintKeys(tc.keys) {
			if !helpHasKey(m, tc.v, k) && !(anywhereKeys[k] && helpListHasKey(m, tc.v, k)) {
				t.Errorf("%s: %q is not in the key list", tc.name, k)
			}
		}
	}
	for _, tc := range crossKeysBeforeHints {
		for _, k := range hintKeys(tc.keys) {
			// "1-4・h/l" and "p・P": each of the keys ("1-4" a range of digits).
			for _, p := range strings.FieldsFunc(k, func(r rune) bool { return r == '・' || r == '/' }) {
				if p == "1-4" {
					p = "1" // (a range)
				}
				if !crossHelpHas(tc.help, p) {
					t.Errorf("%s: %q (of %q) is not in the key list", tc.name, p, k)
				}
			}
		}
	}
}

// T4 for the screens of stage 2: the keys their key functions take are in their key list.
var keyRoots2 = []struct {
	fn  string
	v   view
	own []string
}{
	{"listView.key", &listView{}, nil},
	{"overviewView.key", newOverviewView(), nil},
	{"openspecTab.key", &openspecTab{}, nil},
	{"pubView.key", &pubView{}, nil},
	{"sendAllView.key", &sendAllView{}, nil},
	{"editView.key", &editView{}, nil},
	{"linkView.key", &linkView{}, nil},
	{"linkPickView.key", &linkPickView{}, nil},
	{"linkedView.key", &linkedView{}, nil},
	{"mergeView.key", &mergeView{}, nil},
	{"ffView.key", &ffView{}, nil},
	{"groupView.key", &groupView{}, nil},
	{"historyView.key", &historyView{}, nil},
}

// crossKeyRoots are the pages' key functions, with the page's own part of the key list.
var crossKeyRoots = []struct {
	fn   string
	help []i18n.Text
}{
	{"CrossModel.dashKey", dashHelpTexts},
	{"CrossModel.reposKey", tReposHelp},
}

func TestKeysTakenAreInHelp2(t *testing.T) {
	t.Parallel()
	funcs := parseTUIFuncs(t)
	m := &Model{lang: i18n.Ja}
	// (with [open] command used: the overview's O is listed only then, opencmd.go)
	m.opt.OpenCommand = NewOpenCommand("tool", true, func(string, int) OpenResult { return OpenResult{} })
	collect := func(fn string) map[string]bool {
		fd := funcs[fn]
		if len(fd) != 1 {
			t.Fatalf("%s: %d functions", fn, len(fd))
		}
		keys := map[string]bool{}
		collectKeys(funcs, fd[0], keyParam(fd[0]), 0, keys, map[*ast.FuncDecl]bool{})
		if len(keys) < 2 {
			t.Fatalf("%s: only %v found", fn, keys)
		}
		return keys
	}
	report := func(fn string, missing []string) {
		sort.Strings(missing)
		for _, k := range missing {
			t.Errorf("%s takes %q, not in its key list", fn, k)
		}
	}
	for _, root := range keyRoots2 {
		var missing []string
		for k := range collect(root.fn) {
			if a, ok := keyAliases[k]; ok {
				k = a
			}
			if _, ok := keyAllow[k]; ok || slices.Contains(keysMoved[root.fn], k) {
				continue
			}
			anywhere := anywhereKeys[k] && !slices.Contains(root.own, k)
			if !helpHasKey(m, root.v, k) && !(anywhere && helpListHasKey(m, root.v, k)) {
				missing = append(missing, k)
			}
		}
		report(root.fn, missing)
	}
	for _, root := range crossKeyRoots {
		var missing []string
		for k := range collect(root.fn) {
			if _, ok := crossKeyAllow[k]; ok {
				continue
			}
			if a, ok := crossKeyAliases[k]; ok {
				k = a
			} else if a, ok := keyAliases[k]; ok {
				k = a
			}
			if !crossHelpHas(root.help, k) {
				missing = append(missing, k)
			}
		}
		report(root.fn, missing)
	}
}
