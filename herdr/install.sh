#!/usr/bin/env bash
# herdr `[[build]]` step: build the herdr-planeditor binary from source into the plugin's bin/
# dir. Runs on `herdr plugin install`; `herdr plugin link` skips the build step, so for a local
# checkout run this script directly (or `go build -o bin/herdr-planeditor ./cmd/herdr-planeditor`).
#
# The build runs with the plugin checkout as the working directory, so we resolve the plugin root
# from this script's location rather than $HERDR_PLUGIN_ROOT (build commands may not receive the
# runtime env). At runtime the pane command reads $HERDR_PLUGIN_ROOT/bin/herdr-planeditor.
set -euo pipefail

NAME="herdr-planeditor"

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BIN_DIR="$ROOT/bin"

if ! command -v go >/dev/null 2>&1; then
  echo "$NAME: 'go' not found on PATH — install Go 1.25.5+ to build from source" >&2
  exit 1
fi

mkdir -p "$BIN_DIR"
echo "$NAME: building from source"
# Two binaries: the editor pane program and the plan-trigger orchestrator that
# the `plan` action runs before opening the editor.
(cd "$ROOT" && go build -o "$BIN_DIR/$NAME" ./cmd/herdr-planeditor)
(cd "$ROOT" && go build -o "$BIN_DIR/plan-trigger" ./cmd/plan-trigger)
echo "$NAME: installed $BIN_DIR/$NAME and $BIN_DIR/plan-trigger"
