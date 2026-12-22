#!/usr/bin/env bash
# CI の全体のテストを並べて回すための、組ごとの go test の引数を出す (.github/workflows/ci.yml の test)。
#
#   scripts/test_shard.sh names          組の名前
#   scripts/test_shard.sh <組の名前>     その組のパッケージ (1 行に 1 つ)
#   scripts/test_shard.sh <組>-<n>/<数>  1 つのパッケージのテストを分けたもの (例: tui-1/3)。
#                                        最後の行に、その分のテストを選ぶ -run= を出す
#
# 組は、-race でかかる時間がだいたい同じになるように分ける。1 つで長いパッケージは、テストの名前の順に
# 1 つずつ配って分ける (分けられるのは、パッケージが 1 つだけの組)。ここに書いていないパッケージは
# すべて rest に入るので、新しいパッケージを足しても回し忘れない (scripts/test_shard_test.sh)。
set -euo pipefail

names="tui-1/3 tui-2/3 tui-3/3 wire-1/2 wire-2/2 store app mcp rest"
groups="tui wire store app mcp"

packages() {
  case "$1" in
    tui) echo "internal/tui" ;;
    wire) echo "internal/wire" ;;
    store) echo "internal/store internal/mdrender" ;;
    app) echo "internal/app internal/webui" ;;
    mcp) echo "internal/mcpserver cmd/yugao" ;;
    *) return 1 ;;
  esac
}

usage() {
  echo "使い方: scripts/test_shard.sh names | $(tr ' ' '|' <<<"$names")" >&2
  exit 2
}

cd "$(dirname "$0")/.."
shard="${1:-}"
case "$shard" in
  names)
    echo "$names"
    exit
    ;;
  rest)
    all=$(go list ./...)
    listed=$(for g in $groups; do bash scripts/test_shard.sh "$g"; done)
    grep -vxF "$listed" <<<"$all"
    exit
    ;;
esac

group=${shard%%-*}
pkgs=$(packages "$group") || usage
# 無いパッケージの名前なら go list が失敗する (名前を変えたときに気付く)。
# shellcheck disable=SC2046
if [ "$shard" = "$group" ]; then
  go list $(for p in $pkgs; do echo "./$p"; done)
  exit
fi

part=${shard#*-}
[[ "$part" =~ ^[1-9]/[1-9]$ && "$pkgs" != *' '* ]] || usage
n=${part%/*} of=${part#*/}
((n <= of)) || usage
go list "./$pkgs"
tests=$(sed -nE 's/^func ((Test|Example|Fuzz)[^ (]*)\(.*/\1/p' "$pkgs"/*_test.go |
  grep -vx TestMain | LC_ALL=C sort -u | awk -v n="$n" -v of="$of" 'NR % of == n % of' | paste -sd '|' -)
[ -n "$tests" ] || usage
echo "-run=^($tests)\$"
