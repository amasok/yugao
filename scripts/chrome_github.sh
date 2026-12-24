#!/usr/bin/env bash
# chrome_github.sh: Chrome の拡張を、本物の GitHub の公開の PR 1 つで 1 回確かめる
# (.github/workflows/chrome-github.yml が毎日動かす。GitHub は読むだけで、ログインしない)。
#
# 終わりの値: 0 = 読めた、75 = GitHub のページを開けず確かめられなかった、1 = ほか (読み取りが
# 合わない・試験が動かなかった)。npm ci --ignore-scripts と、Chrome for Testing の場所
# (YUGAO_CHROME_PATH。go test はホームを替えるので、入れただけでは見つからない) と、main の履歴の
# 全部 (fetch-depth: 0) が要る。
set -uo pipefail
cd "$(dirname "$0")/.." || exit 1

dir=$(mktemp -d) || exit 1
trap 'rm -r "$dir"' EXIT
YUGAO_CHROME_GITHUB="$dir/result" go test ./internal/wire -run '^TestChromeGitHub$' -count=1 -v || exit 1
# 試験の名前が変わるなどして 1 つも動かないと、go test は通るのに結果のファイルが無い。
case "$(cat "$dir/result" 2>/dev/null)" in
ok) exit 0 ;;
unknown) exit 75 ;;
*)
	echo "chrome_github: 試験が結果を書きませんでした" >&2
	exit 1
	;;
esac
