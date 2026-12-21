# 設計: asagao とそろえる点 (Issue #240)

design.md の 8 章をここに置く (design.md の大きさの上限のため)。

## 8. asagao とそろえる点

asagao の承認済みの設計 (asagao のブランチ `mcp-tool-groups` の `openspec/changes/mcp-tool-groups/`、2026-12-21 に APPROVED) と突き合わせた。残るのは英語の文で、asagao の英語の文が決まったら合わせる。

| 項目 | yugao | asagao | そろい |
|---|---|---|---|
| フラグ・設定のキー | `--tools`・`[mcp] tools` | 同じ | 同じ |
| 値 | 組・道具の名前・`all`・`default`、組と道具の和 | 組・道具の名前・`all`、和 | `default` だけ yugao にある (2.3) |
| フラグの型 | `StringArray`、`,` は mcpserver が分ける | 同じ | 同じ |
| フラグと設定の両方 | フラグだけ | 同じ | 同じ |
| 解く口 | `ParseToolSet(values, prefix)`、`Server.Tools *ToolSet` (nil はすべて) | `ParseToolSet(values)` | 名前と nil の意味は同じ。yugao は接頭辞つきの名前を見分けるため `prefix` を取る |
| 組名と道具名の重なり | テストで確かめる | 同じ | 同じ |
| 知らない名前・接頭辞つき・消した名前・空 | 起動しない、文は 2.4 (知らない名前の文に yugao だけ「default で既定」) | 同じ (asagao の 2.2) | 日本語は同じ。**英語は asagao にまだ無いので直訳で決めた。asagao の英語の文が決まったら合わせる** |
| 33 個以上 | 起動しない | 無い | yugao だけ |
| 出していない道具を呼ぶ | 外して (`RemoveTools`)、受け取りの口で道具のエラー。組と「利用者に頼む」の文 | 同じ (`tool_not_listed`) | 文は同じ。yugao には `RefusalCode` の欄と書き込みの記録 (`auditCall`) が無いので、文だけ |
| 断りの文の「足して」 | asagao と同じ文に、例 `--tools default,watch` を添える (`--tools` は既定を置き換えるので、`--tools watch` とすると既定が消えるため。yugao だけが `default` を持つ) | 同じ文 (core は自動で入らない) | 違う (yugao だけ例を添える。asagao は承認済みの設計のまま。12/21 リーダー決定) |
| 道具のエラーの文の道具名 | `--tool-prefix` の見える名前 | 同じ (`ToolPrefix.Text`) | 同じ |
| 消した道具 | `retiredTools` で案内 (`open_approval_page`) | 同じ (`get_project_brief`) | 同じ |
| 既定 | core・review・approval・request・conversation | core だけ | 道具の性格で違う |
| `list_repos` の例外 | どの組でも出す | (相当なし) | yugao だけ |
| core を外したとき | 何も言わない (起動の 1 行に組が出る) | 標準エラーに「core の組を出していません」 | 違う (yugao のまま) |
| 起動の 1 行 | 既定と違うときだけ `tools: …` | `--allow-write` で足したときなど | 違う (yugao のまま) |
| config を読めないとき | 既定で起動し 1 行 (D12) | 書いてない | yugao のまま |
| instructions を組で変える | 変える (D6) | 変える (`baseInstructions` と組ごとの段落を `groupOrder` の順に) | 同じ |
| outputSchema | design-text.md 3 章 (返事待ち) | #239 で出していない | やめるなら同じになる |

asagao に固有で yugao に無いもの: `--read-only`・`--allow-write`・`--pull-only`・承認必須で外す道具との重なり (asagao の 3.2・4 章)、`write_batch` の中の書き込み、フック。
