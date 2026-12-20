#!/usr/bin/env bash
# Takes the screenshots in docs/images (tui-*.png) and the GIF of the README (demo.gif): the
# TUI on a made-up repository with three local reviews (scripts/demodata), in a temporary
# directory, so that no real repository, store, setting or token is read or shown. With en,
# the English ones in docs/images/en (screenshot-en.tape and demo-en.tape).
#
#	brew install vhs && brew install --cask font-udev-gothic
#	scripts/demodata/screenshot.sh      # docs/images (Japanese)
#	scripts/demodata/screenshot.sh en   # docs/images/en (English)
set -euo pipefail
cd "$(dirname "$0")/../.."
root=$PWD
case ${1:-ja} in
ja) DEMO_LANG=ja tapes=scripts/demodata images=docs/images suffix= ;;
en) DEMO_LANG=en tapes=scripts/demodata images=docs/images/en suffix=-en ;;
*) echo "usage: $0 [ja|en]" >&2; exit 2 ;;
esac
export DEMO_LANG
mkdir -p "$images"
# shellcheck source=scripts/demodata/env.sh
source scripts/demodata/env.sh
vhs "$tapes/screenshot$suffix.tape"
# The GIF starts from a new repository, not from what the screenshots changed.
rm -rf "$dir/work" "$dir/config" && mkdir -p "$dir/config"
(cd "$root" && "$dir/bin/demodata" -dir "$dir/work" -lang "$DEMO_LANG")
vhs "$tapes/demo$suffix.tape"
echo "$images/demo.gif: $(du -h "$images/demo.gif" | cut -f1) (keep it under 2MB)"
