// Package plan provides parsing and file I/O for a session's plan markdown
// file (<worktree>/.claude/plan.md), decoupled from any agent session.
package plan

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// PlanTask is a single task item parsed from a plan file.
type PlanTask struct {
	Index int    // 1-based, counting all "- [ ]" and "- [x]" lines top-to-bottom
	Text  string // task description without the leading "- [ ] " or "- [x] "
	Done  bool   // true if marked [x] or [X]
	Body  string // raw sub-bullet lines that follow the checkbox, preserving indentation
}

// ParsePlanTasks extracts the checkbox tasks from a plan's "## Tasks" section
// (falling back to the whole document when no such heading is present). Each
// "- [ ]" or "- [x]" line becomes a PlanTask with a 1-based Index counting all
// checkboxes top-to-bottom; the lines that follow a checkbox until the next
// checkbox are captured verbatim (indentation preserved, right-trimmed) as Body.
func ParsePlanTasks(plan string) []PlanTask {
	tasks := make([]PlanTask, 0, 16)
	idx := 0
	for _, raw := range ScanTaskLines(plan) {
		line := strings.TrimLeft(raw, " \t")
		isCheckbox := strings.HasPrefix(line, "- [") && len(line) >= 6 && line[4] == ']'
		if isCheckbox {
			if len(tasks) > 0 {
				tasks[len(tasks)-1].Body = strings.TrimRight(tasks[len(tasks)-1].Body, " \t\n")
			}
			idx++
			marker := line[3]
			done := marker == 'x' || marker == 'X'
			text := strings.TrimSpace(line[5:])
			tasks = append(tasks, PlanTask{Index: idx, Text: text, Done: done})
		} else if len(tasks) > 0 {
			tasks[len(tasks)-1].Body += raw + "\n"
		}
	}
	if len(tasks) > 0 {
		tasks[len(tasks)-1].Body = strings.TrimRight(tasks[len(tasks)-1].Body, " \t\n")
	}
	return tasks
}

// ScanTaskLines returns the plan lines that belong to the "## Tasks" section:
// everything after the "## Tasks" heading up to (but not including) the next
// "## " heading. When no "## Tasks" heading is present it returns every line,
// so callers still find checkboxes in a plan that omits the section header.
func ScanTaskLines(plan string) []string {
	lines := strings.Split(plan, "\n")
	start, end := -1, len(lines)
	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if start == -1 {
			if isTasksHeading(trimmed) {
				start = i + 1
			}
			continue
		}
		if strings.HasPrefix(trimmed, "## ") {
			end = i
			break
		}
	}
	if start == -1 {
		return lines
	}
	return lines[start:end]
}

// isTasksHeading reports whether a trimmed line is the "## Tasks" heading. The
// heading word is matched case-insensitively but must be exactly "Tasks" — a
// "## Task Status" or "## Tasks (revised)" heading does not qualify.
func isTasksHeading(trimmed string) bool {
	if !strings.HasPrefix(trimmed, "## ") {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(trimmed[3:]), "Tasks")
}

// Plan is a plan file living at <Worktree>/.claude/plan.md.
type Plan struct {
	Worktree string

	mu           sync.Mutex
	cacheLoaded  bool
	cachePresent bool
	cacheContent string
	cacheMTime   time.Time
	cacheSize    int64
}

// New returns a Plan bound to the given worktree root.
func New(worktree string) *Plan {
	return &Plan{Worktree: worktree}
}

// Path returns the absolute path to the plan markdown file
// (<Worktree>/.claude/plan.md). Always returns a path even if the file does
// not exist — callers use Has or Read to test for presence. Returns "" when
// the worktree is unset.
func (p *Plan) Path() string {
	if p.Worktree == "" {
		return ""
	}
	return filepath.Join(p.Worktree, ".claude", "plan.md")
}

// Read returns the contents of the plan file. Returns ("", nil) if the file
// does not exist (no plan written yet) — callers should treat absence and
// emptiness identically.
func (p *Plan) Read() (string, error) {
	data, err := os.ReadFile(p.Path())
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("plan: reading %s: %w", p.Path(), err)
	}
	return string(data), nil
}

// Write writes content to the plan file using a temp+rename for atomicity.
// Ensures <Worktree>/.claude/ exists, and on first write also appends
// ".claude/" to the worktree's root .gitignore if not already covered, so the
// plan stays out of the eventual PR diff. Concurrent reads during a write see
// either the old content or the new content, never a partial write —
// os.Rename is atomic on Unix.
func (p *Plan) Write(content string) error {
	planDir := filepath.Join(p.Worktree, ".claude")
	if err := os.MkdirAll(planDir, 0o755); err != nil {
		return fmt.Errorf("plan: creating %s: %w", planDir, err)
	}

	// Best effort: gitignore management must not block writing the plan. The
	// worst case is the plan shows up in `git status`, which is recoverable.
	_ = p.ensureClaudeIgnored()

	planPath := p.Path()
	tmp, err := os.CreateTemp(planDir, "plan-*.md.tmp")
	if err != nil {
		return fmt.Errorf("plan: creating temp file: %w", err)
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("plan: writing temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("plan: closing temp file: %w", err)
	}
	if err := os.Rename(tmpName, planPath); err != nil {
		return fmt.Errorf("plan: renaming temp file to %s: %w", planPath, err)
	}
	committed = true

	// Record mtime and size alongside content so Cached's cache check skips
	// the ReadFile on the immediate next tick.
	var mtime time.Time
	var size int64
	if fi, err2 := os.Stat(planPath); err2 == nil {
		mtime = fi.ModTime()
		size = fi.Size()
	}
	p.mu.Lock()
	p.cacheLoaded = true
	p.cachePresent = true
	p.cacheContent = content
	p.cacheMTime = mtime
	p.cacheSize = size
	p.mu.Unlock()

	return nil
}

// Has reports whether the plan file exists on disk.
func (p *Plan) Has() bool {
	_, err := os.Stat(p.Path())
	return err == nil
}

// Cached returns the most recently written plan content along with a flag
// indicating whether a plan exists. The cache is keyed by the mtime and size
// of plan.md: each call stats the file; if both are unchanged the cached
// content is returned without a ReadFile. This lets external edits (bypassing
// Write) show through on the next call.
//
// Returns ("", false) when no plan file exists. Read errors are not surfaced —
// callers in render hot paths can't usefully react to them.
func (p *Plan) Cached() (string, bool) {
	planPath := p.Path()
	if planPath == "" {
		return "", false
	}

	fi, err := os.Stat(planPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			// Skip the write lock if the cache already reflects "absent".
			p.mu.Lock()
			alreadyAbsent := p.cacheLoaded && !p.cachePresent
			if !alreadyAbsent {
				p.cacheLoaded = true
				p.cachePresent = false
				p.cacheContent = ""
				p.cacheMTime = time.Time{}
				p.cacheSize = 0
			}
			p.mu.Unlock()
			return "", false
		}
		// Other stat error: return cached value if we have one so a transient
		// I/O hiccup doesn't blank the result.
		p.mu.Lock()
		content, present := p.cacheContent, p.cachePresent
		p.mu.Unlock()
		return content, present
	}

	mtime := fi.ModTime()
	size := fi.Size()

	p.mu.Lock()
	if p.cacheLoaded && mtime.Equal(p.cacheMTime) && size == p.cacheSize {
		content, present := p.cacheContent, p.cachePresent
		p.mu.Unlock()
		return content, present
	}
	p.mu.Unlock()

	// mtime or size changed (or first call): read the file outside any lock.
	data, err := os.ReadFile(planPath)
	if err != nil {
		// Don't poison the cache on a transient read error.
		p.mu.Lock()
		content, present := p.cacheContent, p.cachePresent
		p.mu.Unlock()
		return content, present
	}
	content := string(data)

	p.mu.Lock()
	// Only update if this mtime is at least as recent as what we have, so a
	// concurrent Write with a later mtime is never regressed.
	if !mtime.Before(p.cacheMTime) {
		p.cacheLoaded = true
		p.cachePresent = true
		p.cacheContent = content
		p.cacheMTime = mtime
		p.cacheSize = size
	} else {
		content = p.cacheContent
	}
	present := p.cachePresent
	p.mu.Unlock()
	return content, present
}

// ensureClaudeIgnored appends ".claude/" to the worktree's root .gitignore if
// not already covered. Writes the file even if it didn't exist previously.
// Errors are returned but treated as non-fatal by Write — the worst case is
// the plan shows up in `git status`, which the user can fix manually.
func (p *Plan) ensureClaudeIgnored() error {
	gitignorePath := filepath.Join(p.Worktree, ".gitignore")
	existing, err := os.ReadFile(gitignorePath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("plan: reading %s: %w", gitignorePath, err)
	}
	if claudeIgnoreCovered(string(existing)) {
		return nil
	}
	addition := ".claude/\n"
	if len(existing) > 0 && existing[len(existing)-1] != '\n' {
		addition = "\n" + addition
	}
	combined := append(existing, []byte(addition)...)
	if err := os.WriteFile(gitignorePath, combined, 0o644); err != nil {
		return fmt.Errorf("plan: writing %s: %w", gitignorePath, err)
	}
	return nil
}

// claudeIgnoreCovered reports whether body of a .gitignore already excludes
// the .claude/ directory. Only matches the exact patterns ".claude/" and
// ".claude" — fancier glob analysis would risk a false positive that misses
// a duplicate-add edge case. Comments (lines starting with `#`) are skipped.
func claudeIgnoreCovered(body string) bool {
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if trimmed == ".claude" || trimmed == ".claude/" {
			return true
		}
	}
	return false
}
