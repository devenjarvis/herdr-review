// Package prompts holds the load-bearing prompt constants that make the plan
// format contract work. They are embedded in the plugin (not per-repo config)
// so there is no drift: the planning instruction enforces refrain's exact
// 8-section schema, and the build prompts enforce the one-commit-per-task /
// Plan-Task: N trailer discipline that task tracking depends on.
//
// BuildSystemPrompt and BuildFromPlanPrompt are lifted verbatim from refrain's
// config.DefaultBuildSystemPrompt / config.DefaultBuildFromPlanPrompt.
package prompts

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

// BuildAgentArgv returns the command that launches the fresh build agent in a
// new herdr pane: claude with the build system prompt appended and the
// build-from-plan prompt as the initial positional prompt.
func BuildAgentArgv() []string {
	return []string{"claude", "--append-system-prompt", BuildSystemPrompt, BuildFromPlanPrompt}
}
