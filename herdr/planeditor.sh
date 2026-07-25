#!/usr/bin/env bash
# planeditor actions and event glue.
#
#   planeditor.sh plan     inject the planning instruction into the sibling agent, wait for it to
#                          write .claude/plan.md, then open the editor on that file (Task 6 wires
#                          the injection; for now this opens the editor on the existing file).
#   planeditor.sh open     open the editor on the workspace's .claude/plan.md, no-op if one is open
#   planeditor.sh close    close every editor pane in the workspace, no-op if none
#
# The workspace's editor is any pane labeled "plan editor" in the live pane list. There is no state
# file. Actions refuse loudly (exit 1, one stderr line) and report successes on stdout.
set -uo pipefail

# herdr runs plugin commands with a minimal PATH; ensure jq/git/go resolve on common installs.
export PATH="/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:${PATH:-}"

mode="${1:-open}"
# Any args after the mode are the planning task text (the `plan` action forwards
# them to plan-trigger; empty means "plan the work we've been discussing").
task="${*:2}"
H="${HERDR_BIN_PATH:-herdr}"
PLUGIN_ID="${HERDR_PLUGIN_ID:-devenjarvis.planeditor}"
PANE_LABEL="plan editor"

refuse() {
  printf 'planeditor: %s\n' "$1" >&2
  exit 1
}

ws="${HERDR_WORKSPACE_ID:-}"
cwd=""
[ -n "${HERDR_PLUGIN_CONTEXT_JSON:-}" ] &&
  cwd=$(printf '%s' "$HERDR_PLUGIN_CONTEXT_JSON" | jq -r '.focused_pane_cwd // .workspace_cwd // empty' 2>/dev/null)

[ -n "$ws" ] || refuse "no workspace context (invoke from inside herdr)"

# One pane-list snapshot serves the whole run. A failed listing must not read as "no editor" —
# that would stack a duplicate on open and false-succeed a close.
panes_json=$("$H" pane list --workspace "$ws" 2>/dev/null) && [ -n "$panes_json" ] ||
  refuse "herdr pane list failed for $ws"

existing=$(printf '%s' "$panes_json" | jq -r --arg label "$PANE_LABEL" \
  '.result.panes[] | select(.label == $label) | .pane_id' 2>/dev/null)

close_all() {
  closed="" failed=""
  while IFS= read -r p; do
    [ -n "$p" ] || continue
    if "$H" pane close "$p" >/dev/null 2>&1; then closed="$closed $p"; else failed="$failed $p"; fi
  done <<EOF
$existing
EOF
  [ -z "$failed" ] || refuse "failed to close$failed in $ws"
  printf 'closed%s in %s\n' "$closed" "$ws"
}

# open_editor opens a full-screen (zoomed) editor pane on $cwd's .claude/plan.md.
# herdr sets the pane's cwd to --cwd, which the editor reads as the worktree. The
# editor exits (and the pane closes, restoring the prior layout) when the human
# presses q/a. A zoomed pane must attach to a target pane: prefer the invoking
# pane, else the workspace's first pane. Plain `pane close` is used for teardown.
open_editor() {
  if [ -z "$cwd" ] || ! git -C "$cwd" rev-parse --show-toplevel >/dev/null 2>&1; then
    refuse "not a git repo: '${cwd:-<no cwd>}'"
  fi
  target="${HERDR_PANE_ID:-}"
  if [ -z "$target" ]; then
    target=$(printf '%s' "$panes_json" | jq -r '.result.panes[0].pane_id // empty' 2>/dev/null)
  fi
  [ -n "$target" ] || refuse "no pane to attach the editor to in $ws"
  new=$("$H" plugin pane open --plugin "$PLUGIN_ID" --entrypoint editor \
    --placement zoomed --target-pane "$target" --cwd "$cwd" --focus 2>/dev/null |
    jq -r '.result.plugin_pane.pane.pane_id // empty' 2>/dev/null)
  [ -n "$new" ] || refuse "herdr plugin pane open failed"
  printf 'opened %s (zoomed) on %s\n' "$new" "$cwd"
}

case "$mode" in
close)
  [ -n "$existing" ] || { printf 'close: nothing open in %s\n' "$ws"; exit 0; }
  close_all
  ;;
open)
  if [ -n "$existing" ]; then
    printf 'open: already open (%s) in %s\n' "$(printf '%s' "$existing" | tr '\n' ' ' | sed 's/ $//')" "$ws"
    exit 0
  fi
  open_editor
  ;;
plan)
  # Inject the planning instruction into the sibling agent and wait for it to
  # write .claude/plan.md (plan-trigger owns the resolve/send/wait), then open
  # the editor on the drafted file.
  if [ -n "$existing" ]; then
    printf 'plan: editor already open (%s) in %s\n' "$(printf '%s' "$existing" | tr '\n' ' ' | sed 's/ $//')" "$ws"
    exit 0
  fi
  if [ -z "$cwd" ] || ! git -C "$cwd" rev-parse --show-toplevel >/dev/null 2>&1; then
    refuse "not a git repo: '${cwd:-<no cwd>}'"
  fi
  TRIGGER="${HERDR_PLUGIN_ROOT:-.}/bin/plan-trigger"
  [ -x "$TRIGGER" ] || refuse "plan-trigger not found at $TRIGGER (run herdr/install.sh)"
  # plan-trigger reads HERDR_* from the environment to resolve the sibling agent;
  # it prints its own diagnostics to stderr and exits non-zero on failure.
  "$TRIGGER" "$cwd" "$task" || refuse "planning step failed"
  open_editor
  ;;
*)
  refuse "unknown mode '$mode' (plan | open | close)"
  ;;
esac
