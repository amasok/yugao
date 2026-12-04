# ADR 0110: GitHub にだけあるコミットは yugao が早送りで取り込み、リポジトリの中の設定のコマンドを動かさない

- 状態: 提案 (第 2 段階の設計のレビュー中)
- 日付: 2026-12-04
- 関係: [ADR 0100](0100-local-first-approval-gate.md) (7・8 の sandbox)・[0102](0102-one-fix-one-commit.md)・[0103](0103-github-api.md)、第 2 段階の design (`openspec/changes/review-response/design.md`) の 5.7・8 章

## 背景

- 受けたレビューに対応していると、レビュアーが GitHub の「提案を反映」でコミットを足すなどして、GitHub のブランチにだけコミットができる。このままでは push が fast-forward にならず、返信も merge も進められない。
- 第 1 段階の yugao は fetch も pull もしなかった。ユーザーが決めたのは、yugao が fetch して早送りすること (第 2 段階の design 12 章の 5)。
- sbx では、sandbox の中のエージェントがリポジトリ全体 (`.git` を含む) を書ける。`.git/config` (`core.sshCommand`・`credential.helper`・`remote.*.uploadpack`・`core.fsmonitor`・`filter.*` など)・`.git/hooks`・`.gitattributes`・`.git/worktrees/*/gitdir` を書き換えられる。ホストの yugao がそのリポジトリでふつうに `git fetch` や `git merge` を動かすと、それらが決めるコマンドがホストで動く。
- 第 1 段階の push は、動くものを確認の画面に出し、値が 1 つの設定を `-c` で固定し、承認のあとの書き換えを指紋で `held` にしている (ADR 0100 の 8)。

## 決めたこと

1. **早送りはユーザーが確かめてからだけ**。TUI の `F` で確認の画面 (取り込むコミット・ブランチと作業ツリー・取り先・動くもの) を出し、`y` で進める。エージェントの入り口には出さない。GitHub には書かないので、送り出しの操作にはしないが、送り出しのロックを持つ。
2. **通信はリポジトリの外の一時のリポジトリで行う**。yugao が作った bare リポジトリ (手元の object を alternates で借りる) で fetch し、手元のリポジトリへはそこから移す。通信の部分はリポジトリの中の `.git/config` を読まない。取り先の URL は、署名を確かめた PR の結び付き (ADR 0108 の 7) から yugao が作り、書き換えたあとの URL も確かめる。
3. **設定の扱いは第 1 段階の push にそろえる**。値が 1 つの通信の設定は `-c` で固定し、リポジトリの中のものは確認の画面に「⚠ リポジトリの中」で出してから使う (ユーザーごとの鍵の指定などに要るため)。値が複数の設定 (`credential.helper`・`url.*.insteadOf`) は、リポジトリの外のものだけを使う。
4. **フックはどの手順でも動かさない**。`core.hooksPath` を yugao の空のフォルダにする (`post-merge`・`post-checkout`・`reference-transaction`・`pre-auto-gc` など)。コマンドを名指すほかの設定 (`core.fsmonitor`・`core.alternateRefsCommand`・自動の maintenance・署名の確かめ) も `-c` で止める。
5. **作業ツリーは、きれいで、filter がリポジトリの外で決まっているときだけ動かす**。早送りは `git merge --ff-only` (チェックアウトされていなければ旧の値を確かめた `update-ref`) で行い、作業ツリーが汚い・途中の操作がある・分かれたときはしない。リポジトリの中で決まっている filter があれば、作業ツリーを動かさない (filter を止めて進めると、LFS などの中身が違うまま作業ツリーに出るため)。作業ツリーの場所は、`.git/worktrees/<id>` との指し返しと持ち主を確かめる。
6. **できないときは案内に戻る**。状態ごとに打つコマンド (`git pull --rebase` など) と作業ツリーの場所を出す。

## 理由

- 一時のリポジトリで通信すると、`remote.*.uploadpack`・`core.gitProxy`・リポジトリの中の `credential.helper` のように、`-c` で 1 つずつ止めにくい設定をまとめて外せる。止め忘れの一覧に頼らずに済む。
- 値が 1 つの設定だけを見せて使うのは、第 1 段階の push と同じ考え方で、ユーザーが見て承認したものだけが動く。
- フックを動かさないと、husky などの `post-merge` に頼るリポジトリでは、その処理が走らない。ホストでリポジトリの中のコマンドを動かさないことを優先し、確認の画面に「フックは動かしません」と出す。

## 結果

- 分かれたブランチの取り込み (rebase) は yugao ではしない。ユーザーが手で行う。
- リポジトリの中に filter を決めているリポジトリ (`.git/config` に LFS を入れたものなど) では、作業ツリーにチェックアウトされたブランチを早送りできず、案内になる (リポジトリの外の `~/.gitconfig` に入れた LFS は使える)。
- 第 3 段階で他者の PR を取ってくる fetch (ADR 0103 の 3) も、この 2〜4 の形で行う。
- 新しいコミットの中のパスとシンボリックリンクの扱いは、git の守りに任せる (`git pull` と同じ)。
