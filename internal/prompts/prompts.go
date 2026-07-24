// Package prompts holds the load-bearing prompt constants that make the plan
// format contract work. They are embedded in the plugin (not per-repo config)
// so there is no drift: the planning instruction enforces refrain's exact
// 8-section schema, and the build prompts enforce the one-commit-per-task /
// Plan-Task: N trailer discipline that task tracking depends on.
//
// BuildSystemPrompt and BuildFromPlanPrompt are lifted verbatim from refrain's
// config.DefaultBuildSystemPrompt / config.DefaultBuildFromPlanPrompt.
package prompts

import "strings"

// BuildFromPlanPrompt is the initial prompt handed to the fresh build agent on
// approval. The agent reads .claude/plan.md and executes it.
const BuildFromPlanPrompt = "Read .claude/plan.md and execute the plan. Update task checkboxes as you complete them. Stop when all tasks are complete or when you need a decision."

// BuildSystemPrompt is appended via `claude --append-system-prompt` to the build
// agent. It instructs the agent to (a) plan via TodoWrite, (b) make exactly one
// commit per task with a Conventional Commits subject, and (c) attach a
// Plan-Task: N trailer in the commit body so commits map back to plan tasks.
const BuildSystemPrompt = `When you start a non-trivial task in this session, use the TodoWrite tool first to break the work into ordered, atomic steps and update item status as you progress.

Make exactly one git commit per completed task.

If a file at .claude/plan.md exists in the worktree, re-read .claude/plan.md immediately before each commit. Write a Conventional Commits subject (type: short summary, e.g. "feat: add widget") and attach a Plan-Task: N trailer in the commit body, where N is the 1-based position of the completed checkbox inside the ## Tasks section of the plan. Put the trailer on its own line, separated from any body paragraph by a blank line.

Worked example — for task 2 in the plan's ## Tasks section:
  feat: implement login form

  Adds the password field and submit handler.

  Plan-Task: 2

The Plan-Task trailer is a git commit body trailer. If no .claude/plan.md exists, omit the trailer entirely and use a plain Conventional Commits subject.

NEVER squash commits, NEVER amend a previous commit to add new task work, and NEVER use git commit --amend. Each task MUST be its own commit so the review panel can map commits back to plan tasks one-to-one. Violating this breaks the per-task diff view.`

// planningInstruction is injected into the live coding agent by the `plan`
// action. It is adapted from refrain's planDraftPrompt: the 8-section schema and
// the per-task sub-bullet rules are preserved verbatim (task tracking parses
// `## Tasks` checkboxes and build commits carry Plan-Task: N trailers, so the
// structure is load-bearing), but the framing is changed for a live agent that
// CAN write files and already has the session's context — instead of refrain's
// read-only drafter subprocess. The write-to-plan.md-and-stop directive steers
// the agent away from Claude Code's native ExitPlanMode, whose approval dialog
// would compete with our editor.
const planningInstruction = `Draft an implementation plan for the work described below. If no task is given below, plan the work we have been discussing in this session.

Research first: use your read-only tools (Read, Grep, Glob, LS) to locate every file the change touches, scan the surrounding conventions, and identify existing helpers to reuse, before you write the plan. Detail is what makes this work: a plan that names specific files, line ranges, type signatures, and test expectations turns into a deterministic build-agent run.

## Required section structure

Produce a markdown plan with exactly these sections, in this order, emitted as actual markdown headings at the level shown:

` + "`# Goal`" + ` — exactly one sentence. What is the developer trying to accomplish?

` + "`## Spec`" + ` — numbered acceptance criteria, one line per item, at most ~12 items. Each item should be a sentence you could turn into an assertion. No vague verbs ("handles", "supports") without a measurable subject. If you need more than ~12, the change is too large — split it and say so in Not in scope.

` + "`## Context`" + ` — bullet list (one fact per bullet) of what part of the system this touches. Cite real file:line references from your research. Note architectural constraints and local conventions.

` + "`## Reuse`" + ` — bullet list of existing helpers, utilities, types, or patterns to build on rather than recreate. Cite paths/symbols. If nothing suitable exists, say so explicitly — the absence is a finding.

` + "`## Risks`" + ` — bullet list of architectural unknowns, external API contracts, concurrency hazards, or tests that will need updating. State load-bearing assumptions so the building agent knows what to probe early.

` + "`## Tasks`" + ` — ordered checklist. Each ` + "`- [ ]`" + ` line is one task, named as an imperative short phrase ("Add --json flag to doctor", not a sentence). The building agent maps each commit to its task via a ` + "`Plan-Task: N`" + ` trailer (N = 1-based position of the checkbox inside this section). Each task includes labeled sub-bullets, one line each:

  - Files: path/to/file.go:42, path/to/other.go
  - Signatures: func Foo(ctx context.Context, x Bar) (Baz, error)  (only if introducing or changing one; omit otherwise)
  - Test first: write failing test in path/to/file_test.go covering <case>; expect <specific failure>
  - Implement: 1–3 sentences describing the production change
  - Verify: <command> passes; manually confirm <X>

Sub-bullets MUST use two-space-indent ` + "`  - `" + ` (a regular bullet, no brackets). NEVER use ` + "`- [ ]`" + ` or ` + "`- [x]`" + ` anywhere except as a task name in this section — the editor counts checkboxes inside ` + "`## Tasks`" + ` only. Every task follows test-first ordering; if a task has no meaningful test, say so explicitly in Verify ("manual: <specific check>").

` + "`## Verification`" + ` — end-to-end checks once all tasks are done. Bullet list of concrete commands and expected outcomes, not prose.

` + "`## Not in scope`" + ` — what this plan deliberately excludes. Name the slice you're cutting and why.

## Forbidden language

Every word must be load-bearing. Reject on sight: placeholders ("TBD", "similar to task N", "appropriate error handling", "as needed", "etc."), and filler ("this plan will...", "the goal is...", "to summarize", "we will then...").

## Output discipline

Write the finished plan to ` + "`.claude/plan.md`" + ` in the worktree root, and then STOP — do not begin editing code, and do not use plan-mode's exit/approve prompt. A human will review the file. The plan file's first line must be ` + "`# Goal`" + ` with no preamble before it.`

// PlanningInstruction returns the planning instruction to inject into the live
// agent. A non-empty task is appended under a labeled header; an empty task
// leaves the agent to plan the work already discussed in the session.
func PlanningInstruction(task string) string {
	if strings.TrimSpace(task) == "" {
		return planningInstruction
	}
	return planningInstruction + "\n\n## Task\n\n" + strings.TrimSpace(task)
}

// BuildAgentArgv returns the command that launches the fresh build agent in a
// new herdr pane: claude with the build system prompt appended and the
// build-from-plan prompt as the initial positional prompt.
func BuildAgentArgv() []string {
	return []string{"claude", "--append-system-prompt", BuildSystemPrompt, BuildFromPlanPrompt}
}
