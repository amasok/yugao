# shellcheck shell=bash
# Sourced (from the root of the repository) by screenshot.sh and try.sh: makes a temporary
# directory with yugao built from this tree and a made-up repository with three local
# reviews in it (scripts/demodata), and points HOME and XDG_* at the directory, so that no
# real repository, store, setting or token is read or shown. The repository has no remote,
# so nothing talks to GitHub. The directory is removed when the script exits.
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
go build -o "$dir/bin/yugao" ./cmd/yugao
go build -o "$dir/bin/demodata" ./scripts/demodata
mkdir -p "$dir/config" "$dir/data" "$dir/cache" "$dir/state" "$dir/home"
# go build above still used the real HOME (its cache); from here on, only the directory.
export HOME="$dir/home" XDG_CONFIG_HOME="$dir/config" XDG_DATA_HOME="$dir/data" XDG_CACHE_HOME="$dir/cache" XDG_STATE_HOME="$dir/state"
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 EDITOR=vi
export PATH="$dir/bin:$PATH"
"$dir/bin/demodata" -dir "$dir/work"
export YUGAO_DEMO_REPO="$dir/work/tasknote"
