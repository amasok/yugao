#!/usr/bin/env bash
# Opens the TUI on a made-up repository with three local reviews (scripts/demodata), in a
# temporary directory that is removed when the TUI quits, so that no real repository,
# store, setting or token is read or shown. Use it to look around, or to take a
# screenshot by hand. DEMO_LANG=en shows it in English.
#
#	scripts/demodata/try.sh
set -euo pipefail
cd "$(dirname "$0")/../.."
# shellcheck source=scripts/demodata/env.sh
source scripts/demodata/env.sh
cd "$YUGAO_DEMO_REPO"
yugao
