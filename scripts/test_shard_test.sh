#!/usr/bin/env bash
# scripts/test_shard.sh の組を全部合わせると、すべてのパッケージがちょうど 1 回ずつ入ることと、
# ci.yml の組の並びが同じことを確かめる。
set -euo pipefail
cd "$(dirname "$0")/.."

fail() {
  echo "FAIL: $1" >&2
  exit 1
}

names=$(bash scripts/test_shard.sh names)
got=$(for s in $names; do bash scripts/test_shard.sh "$s" || fail "組 $s が出せません"; done | sort)
want=$(go list ./... | sort)
[ "$got" = "$want" ] || fail "組を合わせたものと go list ./... が違います:
$(diff <(echo "$want") <(echo "$got") || true)"

in_ci=$(sed -n 's/^ *shard: \[\(.*\)\]$/\1/p' .github/workflows/ci.yml | tr -d ',')
[ "$in_ci" = "$names" ] || fail "ci.yml の組「$in_ci」と test_shard.sh の組「$names」が違います"

if bash scripts/test_shard.sh nothing 2>/dev/null; then
  fail "知らない組の名前が通りました"
fi

echo "ok: test_shard_test"
