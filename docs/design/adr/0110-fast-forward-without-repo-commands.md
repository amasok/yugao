# ADR 0110: GitHub にだけあるコミットは yugao が早送りで取り込み、リポジトリの中の設定のコマンドを動かさない

- 状態: 提案 (第 2 段階の設計のレビュー中)。5 の作業ツリーの動かし方と、ref を書く git の設定を [ADR 0118](0118-checked-settings-git-dir.md) で改めた
- 日付: 2026-12-04
- 関係: [ADR 0100](0100-local-first-approval-gate.md) (7・8 の sandbox)・[0102](0102-one-fix-one-commit.md)・[0103](0103-github-api.md)、第 2 段階の design (`openspec/changes/archive/2026-12-04-review-response/design.md`) の 5.7・8 章

## 背景

- 受けたレビューに対応していると、レビュアーが GitHub の「提案を反映」でコミットを足すなどして、GitHub のブランチにだけコミットができる。このままでは push が fast-forward にならず、返信も merge も進められない。
- 第 1 段階の yugao は fetch も pull もしなかった。ユーザーが決めたのは、yugao が fetch して早送りすること (第 2 段階の design 12 章の 5)。
- sbx では、sandbox の中のエージェントがリポジトリ全体 (`.git` を含む) を書ける。`.git/config` (`core.sshCommand`・`credential.helper`・`remote.*.uploadpack`・`core.fsmonitor`・`filter.*` など)・`.git/hooks`・`.gitattributes`・`.git/worktrees/*/gitdir` を書き換えられる。ホストの yugao がそのリポジトリでふつうに `git fetch` や `git merge` を動かすと、それらが決めるコマンドがホストで動く。
- 第 1 段階の push は、動くものを確認の画面に出し、値が 1 つの設定を `-c` で固定し、承認のあとの書き換えを指紋で `held` にしている (ADR 0100 の 8)。

## 決めたこと

1. **早送りはユーザーが確かめてからだけ**。TUI の `F` で確認の画面 (取り込むコミット・ブランチと作業ツリー・取り先・動くもの) を出し、`y` で進める。エージェントの入り口には出さない。GitHub には書かないので、送り出しの操作にはしないが、送り出しのロックを持つ。
   - **例外 (2026-12-26、#419)**: 自分の PR で、GitHub で増えたのが base を取り込んだ merge だけのときは、ユーザーが変更を開くか `ctrl+r` を押したときに、`y` なしで進める (`Sync.FollowHeads`)。見分けは一時のリポジトリで、コミットの形と `git merge-tree` のやり直しだけで行う。`F` の画面なら人に見せるもの (リポジトリの中の設定・足されるパスのファイルなど) が 1 つでもあれば、動かさず `F` に案内する。設定 `[github] follow_branch = false` で止める。設計は `openspec/changes/archive/2026-12-26-send-all/design-follow.md` の 3 章。
2. **通信はリポジトリの外の一時のリポジトリでだけ行う**。yugao が作った bare リポジトリ (手元の object を alternates で借りる) で fetch する。手元のリポジトリでは `git fetch` を動かさない (ローカルのパスにもリポジトリの中の `url.*.insteadOf` が効き、`core.sshCommand`・`credential.helper`・`ext::` に向けられるため)。一時のリポジトリで作った pack を手元の `index-pack` に流し、ref は確かめた oid を名指しして書く。取り先の URL は、署名を確かめた PR の結び付き (ADR 0108 の 7) から yugao が作り、書き換えたあとの URL も確かめる。
3. **設定の扱いは第 1 段階の push にそろえる**。値が 1 つの通信の設定は `-c` で固定し、リポジトリの中のものは確認の画面に「⚠ リポジトリの中」で出してから使う (ユーザーごとの鍵の指定などに要るため)。`-c` に付けるのは画面を開いたときの値だけで、動かす前に読み直して違えば開き直す。値が複数の設定 (`credential.helper`・`url.*.insteadOf`) は、リポジトリの外のものだけを使う。
4. **フックはどの手順でも動かさない**。`core.hooksPath` を yugao の空のフォルダにする (`post-merge`・`post-checkout`・`reference-transaction`・`pre-auto-gc` など)。コマンドを名指すほかの設定 (`core.fsmonitor`・`core.alternateRefsCommand`・自動の maintenance・署名の確かめ) も `-c` で止める。
5. **作業ツリーは、きれいで、コマンドを動かす設定がリポジトリの中にないときだけ動かす**。早送りは、確かめた oid への `git merge --ff-only` (チェックアウトされていなければ旧の値を確かめた `update-ref`) で行い、作業ツリーが汚い・途中の操作がある・分かれた・足されるパスに手元のファイルが既にある (ignore されたファイルを git は上書きする) ときはしない。リポジトリの中に `filter.*`・`lfs.*` (外の git-lfs もこれを読んでコマンドを動かす)・`hook.*` があれば、作業ツリーを動かさない (filter を止めて進めると、LFS などの中身が違うまま作業ツリーに出るため)。作業ツリーの場所は、`.git/worktrees/<id>` との指し返しと持ち主を確かめ、git には `--git-dir` と `--work-tree` を必ず渡して、設定の `core.worktree` に頼らない。
   - 1 の例外で動かすときは、git が知らない新しいファイル・ファイルのある skip-worktree・`assume-unchanged`・チェックアウトした submodule があるときも動かさない (人が確かめないので、変更が無いと言い切れるときだけにする)。remote-tracking の ref は、base・head の順に、早送りになるときだけ、フックを動かさずに進める。
6. **できないときは案内に戻る**。状態ごとに打つコマンド (`git pull --rebase` など) と作業ツリーの場所を出す。

## 理由

- 一時のリポジトリで通信すると、`remote.*.uploadpack`・`core.gitProxy`・リポジトリの中の `credential.helper` のように、`-c` で 1 つずつ止めにくい設定をまとめて外せる。止め忘れの一覧に頼らずに済む。
- 値が 1 つの設定だけを見せて使うのは、第 1 段階の push と同じ考え方で、ユーザーが見て承認したものだけが動く。
- フックを動かさないと、husky などの `post-merge` に頼るリポジトリでは、その処理が走らない。ホストでリポジトリの中のコマンドを動かさないことを優先し、確認の画面に「フックは動かしません」と出す。

## 結果

- 分かれたブランチの取り込み (rebase) は yugao ではしない。ユーザーが手で行う。
- リポジトリの中に filter や `lfs.*` を決めているリポジトリでは、作業ツリーにチェックアウトされたブランチを早送りできず、案内になる (`~/.gitconfig` に入れた LFS は、リポジトリの中に `lfs.*` がなければ使える)。
- object の置き場所は信じる (第 1 段階と同じ前提)。sandbox が GitHub の head と同じ oid の object を先に置けば、それが使われる。
- 第 3 段階で他者の PR を取ってくる fetch (ADR 0103 の 3) も、この 2〜4 の形で行う。
- 新しいコミットの中のパスとシンボリックリンクの扱いは、git の守りに任せる (`git pull` と同じ)。
