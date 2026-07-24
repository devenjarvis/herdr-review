# herdr-planeditor

A [herdr](https://herdr.dev/docs/plugins/) plugin that brings an **interactive plan-review** step
to any coding-agent workflow:

1. A coding agent drafts a structured plan into `.claude/plan.md`.
2. A full-screen [Bubble Tea](https://github.com/charmbracelet/bubbletea) editor opens in a herdr
   pane so a human can read, fold, edit, and approve it.
3. On approval, the plugin launches a **fresh build agent** wired to execute the plan with per-task
   commit discipline (`Plan-Task: N` trailers).

The plan format is refrain's 8-section schema (`Goal / Spec / Context / Reuse / Risks / Tasks /
Verification / Not in scope`). Task tracking parses `## Tasks` checkboxes; build commits carry a
`Plan-Task: N` trailer mapping each commit back to its task.

## Requirements

- herdr **≥ 0.7.5** (`pane send-text`, `pane send-keys`, `agent list`, `agent wait`, `agent focus`).
- Go **1.25.5+** to build from source.
- `jq` and `git` on `PATH` (the shell glue prepends common bin dirs).

## Install

**From a GitHub release** (managed checkout — runs the `[[build]]` step):

```sh
herdr plugin install devenjarvis/herdr-planeditor
```

**Local checkout** (`plugin link` skips the build step, so build the binary yourself first):

```sh
git clone https://github.com/devenjarvis/herdr-planeditor
cd herdr-planeditor
bash herdr/install.sh          # builds bin/herdr-planeditor
herdr plugin link .
```

## Actions

| Action | id | What it does |
|---|---|---|
| `planeditor: draft a plan` | `plan` | Inject the planning instruction into the sibling agent, wait for it to write `.claude/plan.md`, then open the editor on it. |
| `planeditor: open editor` | `open` | Open the editor on an existing `.claude/plan.md`. |
| `planeditor: close editor` | `close` | Close every editor pane in the workspace. |

Bind an action to a key in your herdr config (`<plugin_id>.<action_id>`):

```toml
[[keys.command]]
key = "cmd+p"
type = "plugin_action"
command = "devenjarvis.planeditor.plan"
```

## Editor keys

Scroll mode: `j`/`k` move, `[`/`]` jump sections, `ctrl+d`/`ctrl+u` half-page, `g`/`G` top/bottom,
`tab` fold a section, `Z` collapse all, `i` enter edit mode, `ctrl+s` save, `a` approve (launch
build agent), `q` reject and close.

## Development

```sh
go build ./...
go test -race ./...
go vet ./...
gofmt -l .
```

## Provenance

The plan editor, plan-domain code, and the format contract are lifted from
[refrain](https://github.com/devenjarvis/refrain). The herdr integration mirrors the shipping
[herdr-reviewr](https://github.com/persiyanov/herdr-reviewr) plugin. Scope here is **plan review
only** — refrain's separate drafter subprocess, its `ask_user` bridge, and the end-of-work review
panel are out of scope.
