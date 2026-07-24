package plan

import (
	"os"
	"path/filepath"
	"testing"
)

const multiSectionPlan = `# My Feature

## Spec

Some spec text.

- [ ] this stray checkbox in Spec must NOT be counted

## Tasks

- [ ] First task
  - detail line one
  - detail line two
- [x] Second task done
- [X] Third task done capital
  - sub bullet for third

## Verification

- [ ] this checkbox in Verification must NOT be counted
`

func TestParsePlanTasks_ScopedToTasksSection(t *testing.T) {
	tasks := ParsePlanTasks(multiSectionPlan)
	if len(tasks) != 3 {
		t.Fatalf("expected 3 tasks scoped to ## Tasks, got %d: %+v", len(tasks), tasks)
	}

	want := []struct {
		index int
		text  string
		done  bool
	}{
		{1, "First task", false},
		{2, "Second task done", true},
		{3, "Third task done capital", true},
	}
	for i, w := range want {
		got := tasks[i]
		if got.Index != w.index {
			t.Errorf("task %d: Index = %d, want %d", i, got.Index, w.index)
		}
		if got.Text != w.text {
			t.Errorf("task %d: Text = %q, want %q", i, got.Text, w.text)
		}
		if got.Done != w.done {
			t.Errorf("task %d: Done = %v, want %v", i, got.Done, w.done)
		}
	}
}

func TestParsePlanTasks_Body(t *testing.T) {
	tasks := ParsePlanTasks(multiSectionPlan)
	if len(tasks) != 3 {
		t.Fatalf("expected 3 tasks, got %d", len(tasks))
	}
	wantBody := "  - detail line one\n  - detail line two"
	if tasks[0].Body != wantBody {
		t.Errorf("task 0 Body = %q, want %q", tasks[0].Body, wantBody)
	}
	if tasks[1].Body != "" {
		t.Errorf("task 1 Body = %q, want empty", tasks[1].Body)
	}
	wantBody3 := "  - sub bullet for third"
	if tasks[2].Body != wantBody3 {
		t.Errorf("task 2 Body = %q, want %q", tasks[2].Body, wantBody3)
	}
}

func TestParsePlanTasks_NoTasksHeadingFallback(t *testing.T) {
	plan := `# Doc without a Tasks heading

- [ ] alpha
- [x] beta
`
	tasks := ParsePlanTasks(plan)
	if len(tasks) != 2 {
		t.Fatalf("expected whole-document fallback to find 2 tasks, got %d", len(tasks))
	}
	if tasks[0].Index != 1 || tasks[0].Text != "alpha" || tasks[0].Done {
		t.Errorf("task 0 = %+v, want {1 alpha false}", tasks[0])
	}
	if tasks[1].Index != 2 || tasks[1].Text != "beta" || !tasks[1].Done {
		t.Errorf("task 1 = %+v, want {2 beta true}", tasks[1])
	}
}

func TestParsePlanTasks_Empty(t *testing.T) {
	if got := ParsePlanTasks(""); len(got) != 0 {
		t.Errorf("expected no tasks for empty plan, got %+v", got)
	}
}

func TestIsTasksHeading(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"## Tasks", true},
		{"## tasks", true},
		{"## TASKS", true},
		{"## Tasks ", true},
		{"## Task Status", false},
		{"## Tasks (revised)", false},
		{"## Spec", false},
		{"# Tasks", false},
		{"### Tasks", false},
		{"Tasks", false},
	}
	for _, c := range cases {
		if got := isTasksHeading(c.in); got != c.want {
			t.Errorf("isTasksHeading(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestWriteReadRoundTrip(t *testing.T) {
	wt := t.TempDir()
	p := New(wt)
	content := "# Plan\n\n## Tasks\n\n- [ ] do the thing\n"
	if err := p.Write(content); err != nil {
		t.Fatalf("Write: %v", err)
	}
	got, err := p.Read()
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if got != content {
		t.Errorf("round trip mismatch: got %q, want %q", got, content)
	}
}

func TestReadMissingFile(t *testing.T) {
	p := New(t.TempDir())
	got, err := p.Read()
	if err != nil {
		t.Fatalf("Read of missing file should not error, got %v", err)
	}
	if got != "" {
		t.Errorf("Read of missing file = %q, want empty", got)
	}
}

func TestWriteAtomicNoLeftoverTemp(t *testing.T) {
	wt := t.TempDir()
	p := New(wt)
	if err := p.Write("content one"); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := p.Write("content two"); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if !p.Has() {
		t.Fatalf("expected plan file to exist after Write")
	}
	matches, err := filepath.Glob(filepath.Join(wt, ".claude", "plan-*.md.tmp"))
	if err != nil {
		t.Fatalf("Glob: %v", err)
	}
	if len(matches) != 0 {
		t.Errorf("expected no leftover temp files, found %v", matches)
	}
}

func TestPath(t *testing.T) {
	p := New("/some/worktree")
	want := filepath.Join("/some/worktree", ".claude", "plan.md")
	if got := p.Path(); got != want {
		t.Errorf("Path() = %q, want %q", got, want)
	}
	if got := New("").Path(); got != "" {
		t.Errorf("Path() for empty worktree = %q, want empty", got)
	}
}

func readGitignore(t *testing.T, wt string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(wt, ".gitignore"))
	if err != nil {
		t.Fatalf("reading .gitignore: %v", err)
	}
	return string(data)
}

func countOccurrences(s, sub string) int {
	count := 0
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			count++
		}
	}
	return count
}

func TestGitignoreAppendedOnWrite(t *testing.T) {
	wt := t.TempDir()
	p := New(wt)
	if err := p.Write("plan"); err != nil {
		t.Fatalf("Write: %v", err)
	}
	body := readGitignore(t, wt)
	if countOccurrences(body, ".claude/") != 1 {
		t.Errorf(".gitignore = %q, want exactly one .claude/ entry", body)
	}
}

func TestGitignoreIdempotent(t *testing.T) {
	wt := t.TempDir()
	p := New(wt)
	if err := p.Write("one"); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := p.Write("two"); err != nil {
		t.Fatalf("Write: %v", err)
	}
	body := readGitignore(t, wt)
	if countOccurrences(body, ".claude/") != 1 {
		t.Errorf("expected .claude/ not duplicated, .gitignore = %q", body)
	}
}

func TestGitignoreExistingNoTrailingNewline(t *testing.T) {
	wt := t.TempDir()
	// Pre-existing .gitignore without a trailing newline.
	if err := os.WriteFile(filepath.Join(wt, ".gitignore"), []byte("node_modules"), 0o644); err != nil {
		t.Fatalf("seed .gitignore: %v", err)
	}
	p := New(wt)
	if err := p.Write("plan"); err != nil {
		t.Fatalf("Write: %v", err)
	}
	body := readGitignore(t, wt)
	want := "node_modules\n.claude/\n"
	if body != want {
		t.Errorf(".gitignore = %q, want %q", body, want)
	}
}

func TestGitignoreAlreadyCoveredNoSlash(t *testing.T) {
	wt := t.TempDir()
	original := "# comment\n.claude\nbuild/\n"
	if err := os.WriteFile(filepath.Join(wt, ".gitignore"), []byte(original), 0o644); err != nil {
		t.Fatalf("seed .gitignore: %v", err)
	}
	p := New(wt)
	if err := p.Write("plan"); err != nil {
		t.Fatalf("Write: %v", err)
	}
	body := readGitignore(t, wt)
	if body != original {
		t.Errorf(".gitignore modified: got %q, want unchanged %q", body, original)
	}
}

func TestCachedReturnsWrittenContent(t *testing.T) {
	wt := t.TempDir()
	p := New(wt)
	content := "cached plan content"
	if err := p.Write(content); err != nil {
		t.Fatalf("Write: %v", err)
	}
	got, ok := p.Cached()
	if !ok {
		t.Fatalf("Cached() present = false, want true")
	}
	if got != content {
		t.Errorf("Cached() = %q, want %q", got, content)
	}
}

func TestCachedAbsentBeforeWrite(t *testing.T) {
	p := New(t.TempDir())
	got, ok := p.Cached()
	if ok || got != "" {
		t.Errorf("Cached() before any file = (%q, %v), want (\"\", false)", got, ok)
	}
	// Second call after the "absent" cache is populated must stay absent.
	if got, ok := p.Cached(); ok || got != "" {
		t.Errorf("second Cached() = (%q, %v), want (\"\", false)", got, ok)
	}
}

func TestCachedReflectsExternalEdit(t *testing.T) {
	wt := t.TempDir()
	p := New(wt)
	if err := p.Write("short"); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if got, _ := p.Cached(); got != "short" {
		t.Fatalf("Cached() after write = %q, want %q", got, "short")
	}

	// Edit the file directly, bypassing Write, with a changed size.
	edited := "a much longer external edit that changes the file size"
	if err := os.WriteFile(p.Path(), []byte(edited), 0o644); err != nil {
		t.Fatalf("external write: %v", err)
	}
	got, ok := p.Cached()
	if !ok {
		t.Fatalf("Cached() after external edit present = false, want true")
	}
	if got != edited {
		t.Errorf("Cached() after external edit = %q, want %q", got, edited)
	}
}
