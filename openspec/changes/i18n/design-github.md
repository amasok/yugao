# 設計 (段 7): GitHub に送る文の言語 (Issue #46)

design.md 4.1 の中身。段 3・4・6・7 の担当が読む。決めたこと 1 (design.md 10 章): yugao が GitHub に送る文のうち、人が読む見出しだけを表示の言語に従わせる。

## 1. 訳すもの・変えないもの

| もの | 今 | 扱い |
|---|---|---|
| 返信の修正コミットの行 (`outbox.ReplyBody`) | `Fixed in [a1b2c3d](URL)` | 見出しだけ訳す: 日本語は `修正: [a1b2c3d](URL)` |
| PR の本文の Asana の行 (`outbox.WithTaskLink`) | `Asana: <URL>` | 見出しだけ訳す: 日本語は `Asana のタスク: <URL>` |
| 本文の末尾の印 (`Marker`・`<!-- yugao:op=<token> -->`) | 記号 | 変えない |
| 短い oid・コミットの URL (`CommitURL`)・タスクの URL (`TaskURL`) | 記号 | 変えない |
| 題・本文・コメント・返信・レビューの本文 | データ | 訳さない |

- 見出しの組は `outbox` の `text.go` に置き、印と URL と oid は `%s` で渡す (組の中に書かない)。
- 送る本文用の `Short` は言語によらない (段 3 で表示用の `ShortLabel(l, oid)` と分ける)。

## 2. いつの言語で送るか

**承認したときの言語で文を固める。** 承認の画面を作ったプロセス (TUI か `yugao web`) の言語 (`i18n.Default()`) を、承認の payload の `lang` に記録し、送るときはその `lang` で文を作る。送るプロセスの言語は使わない。

- **返信・コメント・レビューの本文** (`reply_thread`・`comment_pr`・`review_body`): 送る本文は承認の画面を作るときに `ReplyBody` で作り、`RespondPayload.Body` として指紋 (`RespondDigest`) に入る (今のまま)。`RespondPayload` に `Lang string \`json:"lang,omitempty"\`` を足す (英語は空、日本語は `"ja"`)。**本文を作り直す所はどれも承認の `lang` で作る** (`publish.go` が `TaskLink` を承認のものに置くのと同じ形): 送る直前の作り直し (`app/respond_send.go` の `respondNow`) と、照合で「ほかの操作が送っていた」と分かったときに下書きを送った状態にするかを決める `recordRespond` (`post = body == ap.Body`)。どちらも `app/respond.go` の `approvalLocal.replyBody` を通るので、`replyBody` が言語を引数に取る。`recordRespond` をプロセスの言語で作ると、日本語で承認して英語で照合したとき本文が合わず、下書きが残って同じ返信を 2 回送りうる。
- **PR を出す** (`create_pr`): `Asana:` の行は送るときに `ghsync/sender.go` が `WithTaskLink` で足す。`Fingerprint` と承認の payload に `Lang` を足し、`Digest` に入れる。`Lang` が空 (英語) のときは `TaskLink` と同じく値を足さず、今と同じ指紋になる。送るときは承認の `Lang` で `WithTaskLink` を呼ぶ。本文の長さの確かめ (`CheckSent`、`app/tasklink.go` の `MaxDescriptionBytes`) は、承認の画面を作るときにそのプロセスの言語 (= 記録する `lang`) の文で数える (日本語の見出しは英語より 13 バイト長く、GitHub の上限までの余裕に収まる)。
- **承認のあとに言語を変えたとき**: 送るものは承認の言語のまま。承認し直しにならない (TUI を日本語で承認し、英語の TUI で送り直しても、届く本文は日本語の見出し)。
- **承認し直すとき** (保留・失敗のあと): そのときのプロセスの言語で画面を作る。言語が前の承認と違えば本文が変わるので、「変わったところ」に `返信の本文` (と、PR を出すときは新しい語 `本文の言語`) が出て、新しい言語で承認する。
- **`lang` の値**: `""` (英語) と `"ja"` だけを受け付け、ほかの値は承認が壊れているとして `Moved` にし、送らない。
- **前の版の yugao の承認** (`lang` なし): 英語として扱う。指紋は今と同じ値なので、上げても承認し直しにならない。
- **署名**: `lang` は、返信では本文を通って、PR では指紋を通って、承認の署名 (`approvalkey`) に入る。sandbox が DB の `lang` を書き換えると、作り直した本文や指紋が承認と合わず `Moved` になり、送らない。
- **`approval show`・`get_approval`**: 画面の中身 (送る本文の案) は、そのプロセスの言語で作る。記録された承認 (`recorded`) には、その承認の言語 `lang` を足す (英語は省く)。

## 3. 読み違えない

- **yugao が GitHub から読み返すのは印だけ** (`MarkerAtEnd`・`markerRE`・`StripOwnMarkers`・作った PR と送った返信の照合)。印は言語で変えないので、日本語の見出しで送った PR・返信も、前の版が英語で送ったものも、同じに照合できる。
- `Fixed in`・`Asana:` の行を読み返す・比べるコードは今もなく、作らない。取り込んだ自分の返信や PR の本文は GitHub のデータとして出し、訳さない。
- `review/fixlink.go` が読むのはコミットの trailer で、GitHub の本文ではない (変えない)。

## 4. テスト

- domain (段 3): `ReplyBody`・`WithTaskLink`・`Marker`・`Digest`・`RespondDigest`・`MergeDigest` を `Default()` が Ja と En の両方で動かし (空の oid を含む)、言語の引数が同じなら出力が同じ。`lang` が空の `Fingerprint` の `Digest` が今の値と同じ (今の値をテストに書く)。
- 段 7:
  - 日本語で承認した返信と PR を、`Default()` を英語にしてから送る。承認し直しにならず、偽の GitHub (`fakegithub`) に届いた本文の見出しが日本語で、印が今と同じ形。
  - 英語の承認 (`lang` なし、前の版の形の payload) を送る。届く本文が今と同じ。
  - DB の payload の `lang` を書き換える (`"ja"`↔`""`、`"fr"`) と `Moved` になり、送らない。
  - 日本語で承認した返信が「送れたか分からない」になり、英語のプロセスが照合して「送っていた」と分かると、下書きが送った状態になる (二重に送らない)。
  - 日本語の見出しで送った PR と返信を偽の GitHub から取り込み、照合 (印で見つける・送れたかの確かめ) が英語のときと同じに効く。
  - 日本語の見出しで長さの上限をちょうど超える返信と本文を、承認のときに断る。
