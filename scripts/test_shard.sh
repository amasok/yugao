#!/usr/bin/env bash
# CI の全体のテストを並べて回すための、組ごとのパッケージの一覧を出す (.github/workflows/ci.yml の test)。
#
#   scripts/test_shard.sh names          組の名前
#   scripts/test_shard.sh <組の名前>     その組のパッケージ (1 行に 1 つ)
#
# 組は、-race でかかる時間の合計がだいたい同じになるように分ける。ここに書いていないパッケージは
# すべて rest に入るので、新しいパッケージを足しても回し忘れない (scripts/test_shard_test.sh)。
set -euo pipefail

names="store tui wire rest"

heavy() {
  case "$1" in
    store) echo "internal/store internal/mdrender" ;;
    tui) echo "internal/tui internal/webui" ;;
    wire) echo "internal/wire internal/app" ;;
    *) return 1 ;;
  esac
}

cd "$(dirname "$0")/.."
shard="${1:-}"
case "$shard" in
  names)
    echo "$names"
    ;;
  store | tui | wire)
    # 無いパッケージの名前なら go list が失敗する (名前を変えたときに気付く)。
    # shellcheck disable=SC2046
    go list $(for p in $(heavy "$shard"); do echo "./$p"; done)
    ;;
  rest)
    all=$(go list ./...)
    listed=$(for s in store tui wire; do bash scripts/test_shard.sh "$s"; done)
    grep -vxF "$listed" <<<"$all"
    ;;
  *)
    echo "使い方: scripts/test_shard.sh names | $(tr ' ' '|' <<<"$names")" >&2
    exit 2
    ;;
esac
