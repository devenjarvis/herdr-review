package prompts

import (
	"strings"
	"testing"
)

// These guard the load-bearing format contract against accidental edits: the
// build prompts must keep steering the agent to the Plan-Task trailer and
// per-task commit discipline, and BuildAgentArgv must launch claude with the
// system prompt appended and the build-from-plan prompt as the initial prompt.

func TestBuildFromPlanPromptReferencesPlanFile(t *testing.T) {
	if !strings.Contains(BuildFromPlanPrompt, ".claude/plan.md") {
		t.Error("BuildFromPlanPrompt must reference .claude/plan.md")
	}
}

func TestBuildSystemPromptEnforcesTrailerDiscipline(t *testing.T) {
	for _, want := range []string{"Plan-Task:", "one git commit per completed task", "NEVER"} {
		if !strings.Contains(BuildSystemPrompt, want) {
			t.Errorf("BuildSystemPrompt missing %q", want)
		}
	}
}

func TestPlanningInstructionSchemaAndStop(t *testing.T) {
	got := PlanningInstruction("")
	// The 8-section schema and the write-and-stop directive are load-bearing.
	for _, want := range []string{"# Goal", "## Spec", "## Tasks", "## Not in scope", ".claude/plan.md", "STOP", "Plan-Task: N"} {
		if !strings.Contains(got, want) {
			t.Errorf("PlanningInstruction missing %q", want)
		}
	}
	if strings.Contains(got, "## Task\n") {
		t.Error("empty task should not append a Task section")
	}
}

func TestPlanningInstructionAppendsTask(t *testing.T) {
	got := PlanningInstruction("  add a --json flag  ")
	if !strings.Contains(got, "## Task\n\nadd a --json flag") {
		t.Errorf("task not appended (trimmed) under its own header:\n%s", got)
	}
}

func TestBuildAgentArgv(t *testing.T) {
	got := BuildAgentArgv()
	want := []string{"claude", "--append-system-prompt", BuildSystemPrompt, BuildFromPlanPrompt}
	if len(got) != len(want) {
		t.Fatalf("argv len = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("argv[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}
