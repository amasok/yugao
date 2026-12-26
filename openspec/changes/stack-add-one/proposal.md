# 積んだ PR の上に 1 枚だけ足すときも、GitHub の stack に入れられるようにする (`stack-add-one`)

振る舞いを足す変更。Issue #413 の 1 つ目に応える。store のマイグレーションは 1 つ (エージェントの案を置く表)。

## なぜ

積んだ PR を 2 枚以上まとめて出すときは、「GitHub の stack にする」を選べる。ところが、もう出してある PR の上に 1 枚だけ足すときは、ふつうの「PR を出す」になり、下の PR が GitHub の stack に入っていても、新しい PR は入らない。1 枚だけ足したときに、yugao から stack に入れる方法が無い。

## 何を変えるか

1. 「送るもの」(`S`) に `stack` の行を 1 つ足す。すぐ下が自分の開いた PR のときに出て、`space` で入れ外しする。承認は今までどおり `y` 1 回 (design.md 2 章)。
2. 下の PR がもう stack に入っていれば、初めから「足す」を選んでおく。まだなら「stack にする」を選べるようにして、初めは外しておく (2.3)。エージェントの案があれば、それを初めの値にする (2 枚以上の画面でも、「stack にしない」の案なら初めは外す)。
3. 送るのは、2 枚以上のときと同じ操作 (`publish_stack`) の 1 段の形。送る前に、足す先が承認したときと同じかを GitHub で確かめる (3・4 章)。
4. PR は出せたが stack に足せなかったときは、`stack` の行だけが残り、`y` でもう一度、`x` でやめる。PR は二重に作らない。この残りを、あとの返信の承認が黙って捨てないようにする (5 章)。
5. ブラウザの承認でも同じものを選べる (6 章)。
6. エージェントは、`update_description` (CLI は `review describe`) の `stack` で「下の PR の stack に足す・新しい stack を作る・stack にしない」を案にできる。どの PR の上に積むかは、今ある `set_base` で決める。送るかどうかは、人が `y` で決める (design-agent.md)。

## やらないこと

- もう出してある PR を、あとから stack に入れること。
- stack の途中に差し込むこと、ほかの人の PR の上に足すこと。
- エージェント (CLI・MCP) が、人の承認なしに stack に足すこと。
- 2 枚以上をまとめて出す画面を「送るもの」に移すこと。

## 影響

- `internal/app` (画面の用意・一覧・承認・やり直し)、`internal/readmodel` (行の種類・ブラウザの形)、`internal/tui` (行と右の欄・残りの 1 枚の画面をやめる)、`internal/webui` (組とチェック)
- `internal/store` (案の表と、その読み書き)、`internal/domain/review`・`internal/domain/actor` (案の型と権限)、`internal/mcpserver`・`internal/cli` (引数 `stack`)
- `internal/domain/outbox`・`internal/ghsync` は変えない
- 文書 `docs/tui.md`・`docs/github.md`・`docs/web.md`・`docs/cli.md`・`docs/mcp.md`・`docs/troubleshooting.md`・`docs/guide/stacked-prs.md`・`docs/guide/open-pr.md` と英語版
