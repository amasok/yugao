package tui

import (
	"testing"

	"github.com/amasok/yugao/internal/i18n"
)

// T3 (openspec key-hints design.md 4 章): the keys' lines as they were before the line
// was cut to six (the screens of stage 1), and every key on them is in the screen's key
// list (?): a key left out of the line is never lost. Those openspec review-parity gave
// another key are here under the new one (keysMoved has the old).
var keysBeforeHints = []struct {
	name string
	v    view
	keys string
}{
	{"diff", &diffView{}, "j/k 行  V 範囲  c コメント  C 全体のコメント  enter スレッド  }/{ スレッド  n/N ファイル  R 範囲  F 修正コミット  h/f ファイルの木  f ファイル一覧  z スレッドを畳む・開く  Z 全部  p プレビュー  A agent との会話  q 戻る"},
	{"diff with the pane", &diffView{}, "i 今の行について書く  a/e/x 提案"},
	{"fix commits' diff", &diffView{}, "j/k 行  n/N ファイル  R 全体に"},
	{"diff from sending", &diffView{}, "H/esc 送る前の確認に戻る  }/{ 送るコメント  j/k 行  n/N ファイル  enter スレッド"},
	{"file tree", &diffView{}, "j/k 動く  enter そのファイルへ  l/esc 差分へ戻る  q 戻る"},
	{"files", &filesView{}, "j/k 動く  enter そのファイルへ  q 戻る"},
	{"preview", &previewView{}, "j/k ブロック  c コメント  C 全体のコメント  enter スレッド  }/{ スレッド  p 差分に戻る  m 整形 / 生  q 戻る"},
	{"comments", &commentsTab{}, "j/k スレッド  n/p コメント  enter 開く  d 差分へ  r 返事  X 解決  C 全体のコメント  f/F 絞る・外す  s 並び  ]u/]r 次の新しい返事・返事待ち  }/{ 次・前"},
	{"response", &responseView{}, "a 送るに入れる / 外す  t 解決も  r 返事  e 直す (なければ書く)  x 案を捨てる  i エージェントに質問  D 消す  s 渡す  n 渡さない  tab 段  v 修正の見方  X 解決  d 差分へ  enter 差分へ  F 修正の差分を全部  ]u/[u 次・前  m 整形 / 生  o GitHub で開く  A agent との会話  q 戻る"},
	{"thread", &threadView{}, "r 返信  e 下書きを直す  D 下書きを消す  X 解決  X 開き直す  F 修正コミットの差分  m 整形 / 生  j/k スクロール  n/p 次・前のコメント  A agent との会話  q 戻る"},
	{"agent tab", &agentTab{}, "i 書く  a 受け入れる  e 直す  x 捨てる  d 差分のその行へ  j/k 次・前の提案  ctrl+d/ctrl+u 会話をスクロール  q 戻る"},
}

func TestKeysBeforeHintsInHelp(t *testing.T) {
	t.Parallel()
	m := &Model{lang: i18n.Ja}
	for _, tc := range keysBeforeHints {
		for _, k := range hintKeys(tc.keys) {
			if !helpHasKey(m, tc.v, k) {
				t.Errorf("%s: %q is not in the key list", tc.name, k)
			}
		}
	}
}

// helpHasKey finds a key only at an item's head of the screen's own part.
func TestHelpHasKey(t *testing.T) {
	t.Parallel()
	m := &Model{lang: i18n.Ja}
	for _, tc := range []struct {
		v    view
		key  string
		want bool
	}{
		{&diffView{}, "V", true},
		{&diffView{}, "H/esc", true},
		{&diffView{}, "D", false},       // (only in the response's and the thread's)
		{&previewView{}, "enter", true}, // (after the screen's name)
		{&commentsTab{}, "f/F", true},
		{&commentsTab{}, "a", false},
		{&diffView{}, "n/N", true}, // (vim's)
	} {
		if got := helpHasKey(m, tc.v, tc.key); got != tc.want {
			t.Errorf("%T %q: %v", tc.v, tc.key, got)
		}
	}
}
