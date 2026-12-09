# 設計 (段 1・2 の仕組み): 写すものと言語の決め方 (Issue #46)

design.md の 2・3 章の中身。段 1・2 の担当が読む。「10 章」は design.md の 10 章を指す。

## 1. asagao から写すもの

| もの | 写し方 |
|---|---|
| `internal/i18n` (`Lang`・`Text`・`New`・`NewN`・`In`・`F`・`N`・`SetDefault`・`Default`・`HasJapanese`・`Problems`・`Detect`・`Error`・`Errorf`・`ErrorfN`・`Message`) | そのまま写す。`Ja` が 0、`Default()` の始めは `Ja`。環境変数の名前だけ `YUGAO_LANG` に変える。`Weekday` は yugao に曜日の表示がないので写さない |
| 文言の持ち方 | パッケージの変数で組を書き、`text_<まとまり>.go` に置く。名前は `t` + 画面や機能 + 意味。文を足し合わせて作らない。表示の文で分岐しない (asagao の設計 3.1) |
| エラー | domain・app・readmodel・adapter は言語を持たず、`i18n.Errorf` で組と引数を持つ。入り口が `i18n.Message(l, err)` で文にする。`%w` は書式の中の位置で相手を決める (asagao の設計 4 章) |
| 検査 (`internal/archtest`) | 登録表の検査 (両方の言語・英語に日本語なし・引数の数と種類)、`New` はパッケージの変数の宣言の中だけ、`.F`・`.N`・`Errorf`・`ErrorfN` の引数の数、移し終えたパッケージで組の外に日本語のリテラルを書けない表、`SetDefault` を呼べる場所 |
| 移している間の `auto` | 段 1〜16 は `auto` を日本語として扱い、英語は明示したときだけ。最後の段でロケールに従わせる (asagao の設計 2 章) |
| 英語のテスト | 段ごとに、移したパッケージを英語で動かし、日本語の文字がないことを確かめる。今のテストは日本語のまま通す |

**asagao であとで直したことを、最初から入れる** (asagao の #201・#211・#212):

1. 英語の単数・複数は `NewN`、エラーは `ErrorfN` を最初から使う ("1 threads" を出さない)。
2. archtest は `GoFiles` だけでなく、ビルドタグ付きのファイル (`filelock` の Windows の版など) も読む。
3. 組から作るエラーにも、GitHub から来た文字列は termsafe を通してから渡す (`Message` で作った文は termsafe を通さないため)。
4. 言語を決める処理は、設定ファイルが読めなくても止まらない (環境変数とロケールだけで決め、設定の誤りは今のとおりコマンドが出す)。
5. 英語のままと決めたもの (コマンドとフラグの名前、cobra の引数の誤りの文、`version` の出力) を、移す段で日本語の組にしない。yugao は asagao と違い、CLI のヘルプと MCP の説明も組にする (design.md 10 章 2・7)。
6. 1 段を 1 PR にし、ほかの作業と抱き合わせない (asagao は 14 段が 4 つの PR に混ざり、どの段で何が変わったか追いにくかった)。

## 2. 言語の決め方

```
1. 環境変数 YUGAO_LANG          言語の部分 (3 と同じ読み方) が ja なら日本語、en なら英語 (ほかは無視して次へ)
2. config.toml [ui] language     "ja" / "en" / "auto" ("" は auto)
3. LC_ALL → LC_MESSAGES → LANG   空でない最初の 1 つ。言語の部分 (_・-・.・@ の前) が ja なら日本語
4. どれもない                    英語 (段 1〜16 は日本語。10 章 5)
```

- **決める場所は `cmd/yugao/main.go` の `newRoot` の最初の 1 か所** (新しく足す `decideLang`)。cobra は `--help` と引数の誤りのとき `PersistentPreRunE` を動かさず、ヘルプの文 (design.md 4.7) はコマンドを組み立てるときに要るので、コマンドを作る前に決める。テストは `newRoot` に環境を読む関数 (`getenv`) を渡せる形にする。MCP の説明 (design.md 4.2) も、この言語で `yugao mcp` の起動のときに作る。`config.Load()` を読み、読めなければ設定なしとして決める (1 章の 4)。決めた言語は `i18n.SetDefault` と、TUI (`tui.Options.Lang`)・MCP (`mcpserver.Server.Lang`)・Web (`webui` のサーバーの `Lang`)・CLI (`cli` のコマンドが持つ言語) に渡す。`SetDefault` を呼べるのは `cmd/yugao/main.go` だけ (archtest)。
- 設定の値が `ja`・`en`・`auto`・`""` のほかなら、`config` の検査が今の項目と同じ形でエラーにする (`ui.language: unknown value "fr" (want auto, ja or en)`)。止まるのは今と同じく設定の誤りで止まる入り口 (TUI・`yugao web`) だけで、設定の誤りを無視するエージェントの入り口 (`review`・`thread`・`diff`・`status`・`approval`・`mcp`) は、設定なしとして環境変数とロケールで決める。
- `YUGAO_LANG` は、一度だけ変えたいとき、`LANG` を持たない GUI のアプリから `yugao mcp` を起こすとき、テストで言語を固定するときに使う。
- git の子プロセスの `LC_ALL=C` は今のまま。表示の言語は yugao のプロセスの環境から決め、git の出力の読み方には関わらない。

