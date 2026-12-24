package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	// MarkerStart marks the beginning of Forker's managed section in AGENTS.md / CLAUDE.md.
	MarkerStart = "<!-- forker:start -->"
	// MarkerEnd marks the end of Forker's managed section in AGENTS.md / CLAUDE.md.
	MarkerEnd = "<!-- forker:end -->"
)

type markerOpStatus string

const (
	markerCreated  markerOpStatus = "created"
	markerAppended markerOpStatus = "appended"
	markerUpdated  markerOpStatus = "updated"
	markerSkipped  markerOpStatus = "skipped"
	markerRemoved  markerOpStatus = "removed"
	markerDeleted  markerOpStatus = "deleted"
	markerAbsent   markerOpStatus = "absent"
)

// findMarkerBounds locates exact standalone MarkerStart / MarkerEnd lines.
// Returns (-1, -1, nil) if neither marker is present.
func findMarkerBounds(lines []string) (startIdx, endIdx int, err error) {
	startIdx, endIdx = -1, -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		switch trimmed {
		case MarkerStart:
			if startIdx >= 0 {
				return -1, -1, fmt.Errorf("检测到重复的 %s 标记", MarkerStart)
			}
			startIdx = i
		case MarkerEnd:
			if endIdx >= 0 {
				return -1, -1, fmt.Errorf("检测到重复的 %s 标记", MarkerEnd)
			}
			endIdx = i
		}
	}
	if startIdx == -1 && endIdx == -1 {
		return -1, -1, nil
	}
	if startIdx == -1 || endIdx == -1 {
		return -1, -1, fmt.Errorf("标记不配对（%s / %s），为避免破坏现有内容已跳过", MarkerStart, MarkerEnd)
	}
	if endIdx < startIdx {
		return -1, -1, fmt.Errorf("标记顺序异常（%s 出现在 %s 之前），已跳过", MarkerEnd, MarkerStart)
	}
	return startIdx, endIdx, nil
}

func wrapMarkerBlock(body string) string {
	trimmed := strings.Trim(strings.ReplaceAll(body, "\r\n", "\n"), "\r\n")
	return MarkerStart + "\n" + trimmed + "\n" + MarkerEnd
}

// upsertMarkerBlock inserts or updates the Forker-managed section without
// touching any surrounding content authored by upstream or the user.
func upsertMarkerBlock(existing, body string, existed, force bool) (string, markerOpStatus, error) {
	block := wrapMarkerBlock(body)
	if !existed {
		return block + "\n", markerCreated, nil
	}

	norm := strings.ReplaceAll(existing, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	startIdx, endIdx, err := findMarkerBounds(lines)
	if err != nil {
		return "", "", err
	}
	if startIdx == -1 {
		if strings.TrimSpace(norm) == "" {
			return block + "\n", markerAppended, nil
		}
		return strings.TrimRight(norm, "\n") + "\n\n" + block + "\n", markerAppended, nil
	}
	if !force {
		return existing, markerSkipped, nil
	}

	blockLines := strings.Split(block, "\n")
	out := make([]string, 0, len(lines)-(endIdx-startIdx+1)+len(blockLines))
	out = append(out, lines[:startIdx]...)
	out = append(out, blockLines...)
	out = append(out, lines[endIdx+1:]...)
	res := strings.Join(out, "\n")
	if !strings.HasSuffix(res, "\n") {
		res += "\n"
	}
	return res, markerUpdated, nil
}

// removeMarkerBlock strips only the Forker-managed section.
// If nothing meaningful remains in the file, returns ("", markerDeleted, nil).
func removeMarkerBlock(existing string) (string, markerOpStatus, error) {
	norm := strings.ReplaceAll(existing, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	startIdx, endIdx, err := findMarkerBounds(lines)
	if err != nil {
		return "", "", err
	}
	if startIdx == -1 {
		return existing, markerAbsent, nil
	}

	before := strings.TrimRight(strings.Join(lines[:startIdx], "\n"), " \t\n")
	after := strings.TrimLeft(strings.Join(lines[endIdx+1:], "\n"), " \t\n")
	after = strings.TrimRight(after, "\n")

	switch {
	case before == "" && after == "":
		return "", markerDeleted, nil
	case before == "":
		return after + "\n", markerRemoved, nil
	case after == "":
		return before + "\n", markerRemoved, nil
	default:
		return before + "\n\n" + after + "\n", markerRemoved, nil
	}
}

// resolveAgentsFilePath reuses an existing AGENTS.md or agents.md (case-sensitive
// FS safe), defaulting to AGENTS.md when neither exists.
func resolveAgentsFilePath(repo string) (absPath, relName string) {
	for _, cand := range []string{"AGENTS.md", "agents.md"} {
		p := filepath.Join(repo, cand)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, cand
		}
	}
	// On case-insensitive filesystems, read the real directory entry name if present.
	if entries, err := os.ReadDir(repo); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.EqualFold(e.Name(), "AGENTS.md") {
				return filepath.Join(repo, e.Name()), e.Name()
			}
		}
	}
	return filepath.Join(repo, "AGENTS.md"), "AGENTS.md"
}
