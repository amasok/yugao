# ADR 0006: リファクタリングは集約と腐敗防止層の単位で分け、新しい層や仕組みは足さない

- 状態: 採用 (2026-12-11。6・7 は利用者が決めた)
- 日付: 2026-12-11
- その後の変更 (2026-12-25): 6 の `VerifyApproval` は、操作 1 つを確かめる `outbox.Verify(op, checker)` になった。承認の行すべての署名は app の承認の核 (`internal/app/approval_core.go` の `verify`) が見て、`Verify` を呼んでよいのもそこだけ (`archtest/verified_test.go`)。`Remote` は、読む `RemoteReader` と送る `RemoteSender` に分かれた。7 の純粋な関数は domain ではなく app にある (`internal/app/sync_plan.go` の `planSync`)

## 背景

第 1〜第 3 段階と、横断の画面・`status --reviews`・ghq の場所の登録・Web の承認が実装された。集約と腐敗防止層の文書は 12/9 から更新されておらず、そのあいだに app と store に決まりが漏れた所がある ([集約と不変条件](../aggregates.md) の「直す先」)。全体の見直し (2026-12-11) で、リファクタリングの候補 C1〜C15 と段 0〜6 の案が出た。

DDD は「過多にならない程度」に取り入れる。言葉・集約・腐敗防止層の境界は文書とコードで揃えるが、仕組みは足さない。この ADR は、段 3・4・5 と任意の段 (候補 C1・C2・C8・C9・C13) を、どの集約・腐敗防止層の単位で分けるかを決める。

## 決めたこと

1. **足さないもの**: 新しい層、ドメインイベント、CQRS の仕組み、汎用のリポジトリの型、集約ごとの domain のパッケージ分け (`domain/review` を change・thread に分けない)。集約は 1 つの SQLite のトランザクションで足り、読む側は既に `app.Query`・`readmodel` で分かれている。
2. **集約の決まりは domain の型のメソッドに置く**。app のユースケースは「読む → 集約のメソッドで確かめて変える → 書く」だけにする。store の SQL の条件 (`WHERE state …`) と一意のインデックスは、二重の守りとして残してよいが、決まりの原本にしない。[集約と不変条件](../aggregates.md) の「直す先」は、その集約を触る段の中で一緒に直す (「直す先」だけの PR は作らない)。
3. **ポートは腐敗防止層ごとに、使う側 (app) で狭く定義する** (ADR 0005 のまま)。テストの偽は、腐敗防止層のポートの単位で 1 組だけ作る (gitrepo → `Git` の系、ghsync → `Remote`・`PRReader` の系、approvalkey → `Signer`・`LinkVerifier` の系、workspace → `Registry`・`Peeker` の系、時計)。store は偽にせず本物 (`storefile`) を使う。
4. **段と、集約・腐敗防止層の対応**:

   | 段 | 候補 | 分ける単位 (1 PR) | 触る集約 | 触る腐敗防止層・ポート | 一緒に直す「直す先」 |
   |---|---|---|---|---|---|
   | 3 | C1 | ① 承認と送り出し (publish・respond・review_send・merge・reviewers のテストを wire から app へ) ② PR の写し (sync) ③ 変更とスレッド (review・addressed・reply) ④ 他者の PR (theirs) ⑤ 横断 (cross・status。変更の「cross.go が状態を文字列で比べる」もここで直す)。①② を先にする (段 4・5 の退行を捕まえるため) | 各 PR がその集約のテストだけを持つ | 偽を 1 組: ghsync の系・gitrepo の系・approvalkey の系・workspace の系・時計 | なし (振る舞いは変えない) |
   | 4 | C2 の 1 + C8 の 1 | 承認の核: `approvalPlan`・`queue` と「新しい承認を作ってよいか」を一か所に、確かめた操作だけが作れる型 (下の 6) | 承認と送り出しの操作、変更 (承認の前の状態と番) | `Remote` の書くメソッドが確かめた型を受ける | 変更の「承認してよいかの確かめが 4 か所」・「1 つの PR は生きた変更 1 つにだけ結ぶが app にしかない」、送り出しの「終わっていない操作の確かめが散っている」・「署名の確かめが順番だけ」 |
   | 4 | C8 の 2 | 送る側 (`sender`: 今の `Publish.Send`・`sendOne` と、終わったときの写し) と、操作の種類ごとの表 (`opHandler{send, look, finish}`) | 承認と送り出しの操作、スレッド (解決の写し)、変更 (PR を結ぶ) | `Remote` を種類ごとの小さなポート (`RespondRemote`・`ReviewRemote`・`MergeRemote` は既にある) に分け、表の各行は要るものだけを受ける | 変更の「published に移すのが SQL の中」、スレッドの「送れたあとの書き換えがメソッドを通らない」、PR の写しの「merge されたら閉じる決まりが 2 か所」、送り出しの「種類の分岐が 6 ファイル」・「レビュアーの案を使い切る決まりが store にある」。操作の種類と承認の種類の対応は store の outbox の CHECK 制約にもあるので、種類を足す・分けるときはマイグレーションも要る |
   | 4 | C2 の 2 | 入り口の面: エージェントの面 (読み取りと StartReview・AddComment・Reply・MarkAddressed など) と利用者の面を型にし、wire は cli・mcpserver にエージェントの面だけを渡す | (集約なし。書き手のコンテキスト) | — | archtest の名前の決まり (`readerOnly`) を「cli・mcpserver が利用者の面を受けない」に置き換える |
   | 5 | C9 | ① sync.go をファイルで分ける (`sync_link.go`: PR の結び付き、`sync_pause.go`: 取り込みの休み) ② 反映 `apply` を「今の行 + 読んだもの → 書く操作の一覧」の純粋な関数と、それを Tx に書く薄い部分に分ける (置き場所は下の 7) ③ ghsync の `OthersPRs` を問い合わせの組み立て・ページ送り・結果の写しに分ける | スレッド (GitHub の写し)・PR の写し・変更 (結び付き) | ghsync (`Importer`) の中だけ。`PRReader` は変えない (既に domain の型を返す) | スレッドの「取り込みの反映が状態を直接書く所が残っている」、PR の写しの「merge されたら閉じる決まりが 2 か所」(段 4 で済んでいなければ) |
   | 任意 | C13 | ① store の `Tx` の書くメソッドで string が 3 つ以上並ぶものを引数の構造体に (段 3 のあとすぐ) ② 集約の根の id の型 `review.ChangeID`・`ThreadID`・`CommentID`、`outbox` の操作と承認の id (最後に) ③ 確かめたパスの型 (`gitrepo.Located{Top, Common}` のように、確かめた関数だけが作る) | ② は全部の集約 | ③ は git 連携 | なし |

5. 段 5 の C11 (wire から登録の adapter を出す) は、腐敗防止層「ホストのファイル」を workspace に寄せる作業として、C9 と並べてよい。ただし adapter は app を import できず、`Registry` は app の型を返し `Syncers.Open` は `*app.Sync` を返すので、処理と確かめを workspace に移し、app の型への写しは wire に薄く残す ([コンテキストマップ](../context-map.md) の「横断 → ローカルの保存・ホストのファイル」)。

6. **確かめた操作の型 (C2 の 1) は `internal/domain/outbox` に置く**。`ghsync` (adapter) は `app` を import できないので、`Remote` が受ける型は app の外に置く。`internal/domain/outbox` に `Verified` (中の値は unexported) と、それを作る `VerifyApproval(ops, approvalID, v Verifier)` を置く。承認の単位で、中の行すべての署名と、承認と操作の取り消しを確かめてから、1 行ずつの `Verified` を返す (今の `sendOne` (app/publish.go) と同じ強さを落とさない)。`Verifier` は署名と取り消しを確かめる interface で、app が `Signer` を渡す。`Remote` の書くメソッドは `Verified` を受け、push も `Verified` から `PushPayload` を取り出す。archtest で「`VerifyApproval` を呼べるのは app だけ」を確かめる (呼び出し元を調べる仕組みは approval_test.go に既にある)。domain はファイルにも鍵にも触れないまま、送る口が型で絞られる。
7. **取り込みの反映の純粋な関数 (C9) は `internal/domain/review` に置く** (`review.PlanSync`)。主な入力 (`review.PRRead`・`Thread`・`PRSnapshot`) は既に domain の型で、GitHub が持ち主のものとローカルのものの分け方 ([ADR 0108](0108-pr-sync-ownership.md)) は集約の決まりそのもの。スレッドの「直す先」もここで集約に入る。結果の数え (`readmodel.SyncResult`) は app に残す。domain/review は outbox を import できない (outbox が review を import しているので輪になる) ので、「終わっていない操作があるか」は bool で渡す。新しいスレッドの id (今は `apply` の中で作る) は前もって作って渡し、app の型 `placed` (git で求めた位置) は domain の型に置き換える。コメントと返信の読み (`syncComments`・`unhold`・`writeAwaiting` が途中で Tx を読む) は、前もって読んで入力にまとめる。

## 結果

- 段 3〜5 の Issue と PR は、上の表の単位で切る。PR の説明に、この ADR と触る集約・腐敗防止層を書く。
- 構成だけを動かす PR は `git diff main -- openspec/specs` が空であること (README の「レビューの決まり」)。「直す先」を直すときも、振る舞い (エラーの組と順番) は変えない。
- 集約・腐敗防止層の文書 (aggregates.md・context-map.md) は、各段の PR で触った所を直す。

## 選ばなかった案

- **確かめた操作を型にせず、archtest で呼び出し元を見る** (6 の代わり): `Remote` の書くメソッドを呼んでよいのが app の `sender` だけであることを呼び出し元の決まりで見る。変更は小さいが、名前の決まりで守る今の形と同じ弱さが残る。
- **取り込みの反映を app の unexported の関数にする** (7 の代わり): 動かす量は少ないが、決まりは app に残り、domain のテストで確かめられない。
- **domain を集約ごとのパッケージに分ける** (`domain/change`・`domain/thread`): 変更とスレッドは `HandOff`・取り込みで一緒に動き、型が互いを参照するので import が循環しやすい。動かす差分に比べて得るものが少ない。
- **ドメインイベントで集約のあいだをつなぐ** (「送れた」→「PR を結ぶ」など): 同じ SQLite の 1 つのトランザクションで済み、非同期にする理由がない。
- **CQRS の仕組みを入れる**: 読む側は既に `app.Query` と `readmodel` で分かれていて、別の保存先は要らない。
- **store を偽にしてユースケースのテストを書く**: `Tx` は約 80 のメソッドがあり、偽が本物と食い違う。本物の SQLite は速く、`storefile` で写せる。
