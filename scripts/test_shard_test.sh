#!/usr/bin/env bash
# scripts/test_shard.sh の組を全部合わせると、すべてのパッケージとテストがちょうど 1 回ずつ入ることと、
# ci.yml の組の並びが同じことを確かめる。
set -euo pipefail
cd "$(dirname "$0")/.."

fail() {
  echo "FAIL: $1" >&2
  exit 1
}

names=$(bash scripts/test_shard.sh names)
whole=""  # 分けない組のパッケージ
split=""  # 分けた組のパッケージ
for s in $names; do
  out=$(bash scripts/test_shard.sh "$s") || fail "組 $s が出せません"
  case "$s" in
    */*) ;;
    *)
      whole+="$out"$'\n'
      continue
      ;;
  esac
  group=${s%%-*} of=${s#*/}
  [[ "$s" == "$group-1/$of" ]] || continue
  # 分けた組は、1 から最後まで全部が並んでいて、テストが抜けも重なりもしない。
  pkg=$(head -n 1 <<<"$out")
  split+="$pkg"$'\n'
  got=""
  for n in $(seq "$of"); do
    [[ " $names " == *" $group-$n/$of "* ]] || fail "組 $group-$n/$of が names にありません"
    got+=$(bash scripts/test_shard.sh "$group-$n/$of" | sed -n 's/^-run=^(\(.*\))\$$/\1/p' | tr '|' '\n')$'\n'
  done
  dir=$(go list -f '{{.Dir}}' "$pkg")
  want=$(cat "$dir"/*_test.go | grep -oE '^func (Test|Example|Fuzz)[^ (]*' | cut -d' ' -f2 | grep -vx TestMain | sort -u)
  got=$(sed '/^$/d' <<<"$got" | sort)
  [ "$got" = "$want" ] || fail "$pkg を分けたテストに抜けか重なりがあります:
$(diff <(echo "$want") <(echo "$got") || true)"
done
got=$(sed '/^$/d' <<<"$whole$split" | sort)
want=$(go list ./... | sort)
[ "$got" = "$want" ] || fail "組を合わせたものと go list ./... が違います:
$(diff <(echo "$want") <(echo "$got") || true)"

in_ci=$(sed -n 's/^ *shard: \[\(.*\)\]$/\1/p' .github/workflows/ci.yml | tr -d ',')
[ "$in_ci" = "$names" ] || fail "ci.yml の組「$in_ci」と test_shard.sh の組「$names」が違います"

# SQLite を -race から外す指定は、キャッシュを作る側 (ci-cache.yml) と同じでないと、キャッシュが効かない。
quick() { grep -o -- '-race -gcflags=[^ ]* -gcflags=[a-z./]*=-race=false' "$1" | sort -u; }
[ -n "$(quick .github/workflows/ci.yml)" ] || fail "ci.yml に SQLite を -race から外す指定がありません"
[ "$(quick .github/workflows/ci.yml)" = "$(quick .github/workflows/ci-cache.yml)" ] ||
  fail "SQLite を -race から外す指定が、ci.yml と ci-cache.yml で違います"

for bad in nothing tui-4/3 tui-0/3 store-1/2; do
  if bash scripts/test_shard.sh "$bad" >/dev/null 2>&1; then
    fail "知らない組の名前 $bad が通りました"
  fi
done

echo "ok: test_shard_test"
