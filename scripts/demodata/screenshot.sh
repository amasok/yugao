#!/usr/bin/env bash
# Takes the screenshots in docs/images (tui-*.png) and the GIF of the README (demo.gif): the
# TUI on a made-up repository with three local reviews (scripts/demodata), in a temporary
# directory, so that no real repository, store, setting or token is read or shown.
#
#	brew install vhs && brew install --cask font-udev-gothic
#	scripts/demodata/screenshot.sh
set -euo pipefail
cd "$(dirname "$0")/../.."
root=$PWD
# shellcheck source=scripts/demodata/env.sh
source scripts/demodata/env.sh
vhs scripts/demodata/screenshot.tape
# The GIF starts from a new repository, not from what the screenshots changed.
rm -rf "$dir/work" "$dir/config" && mkdir -p "$dir/config"
(cd "$root" && "$dir/bin/demodata" -dir "$dir/work")
vhs scripts/demodata/demo.tape
echo "docs/images/demo.gif: $(du -h docs/images/demo.gif | cut -f1) (keep it under 2MB)"
