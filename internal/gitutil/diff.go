package gitutil

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// DiffStats uses a single Git snapshot. An empty target compares the working
// tree (including staged changes) to base. Untracked files come from Status.
func DiffStats(repo, base, target string) ([]FileStat, error) {
	args := []string{"diff", "--no-ext-diff", "--no-textconv", "--raw", "--numstat", "-z", "-M", base}
	if target != "" {
		args = append(args, target)
	}
	out, msg, code := Run(repo, append(args, "--")...)
	if code != 0 {
		return nil, fmt.Errorf("git diff 失败: %s", strings.TrimSpace(msg))
	}
	// With -z, raw records contain both rename paths. The numstat section
	// follows, with an empty name field before a rename's two paths.
	fields := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	stats := []FileStat{}
	positions := map[string]int{}
	bad := fmt.Errorf("git diff 返回了无法解析的记录")
	for len(fields) > 0 && strings.HasPrefix(fields[0], ":") {
		header := strings.Fields(fields[0])
		if len(header) != 5 || len(fields) < 2 {
			return nil, bad
		}
		f := FileStat{Path: fields[1], Status: "modified"}
		fields = fields[2:]
		switch header[4][0] {
		case 'A':
			f.Status = "added"
		case 'D':
			f.Status = "deleted"
		case 'R', 'C':
			if len(fields) == 0 {
				return nil, bad
			}
			f.OldPath, f.Path = f.Path, fields[0]
			fields = fields[1:]
			f.Status = "renamed"
			if header[4][0] == 'C' {
				f.Status = "copied"
			}
		}
		positions[f.Path] = len(stats)
		stats = append(stats, f)
	}
	for len(fields) > 0 && fields[0] != "" {
		parts := strings.SplitN(fields[0], "\t", 3)
		fields = fields[1:]
		if len(parts) != 3 {
			return nil, bad
		}
		name := parts[2]
		if name == "" {
			if len(fields) < 2 {
				return nil, bad
			}
			name = fields[1]
			fields = fields[2:]
		}
		idx, ok := positions[name]
		if !ok {
			return nil, bad
		}
		f := &stats[idx]
		f.Binary = parts[0] == "-" || parts[1] == "-"
		if !f.Binary {
			var err error
			if f.Insertions, err = strconv.Atoi(parts[0]); err != nil {
				return nil, bad
			}
			if f.Deletions, err = strconv.Atoi(parts[1]); err != nil {
				return nil, bad
			}
		}
	}
	sort.Slice(stats, func(i, j int) bool { return stats[i].Path < stats[j].Path })
	return stats, nil
}

type Worktree struct {
	Dirty, Untracked, Unmerged, Mixed []string
}

func Status(repo string) (Worktree, error) {
	out, msg, code := Run(repo, "--no-optional-locks", "status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=all")
	var w Worktree
	if code != 0 {
		return w, fmt.Errorf("git status 失败: %s", strings.TrimSpace(msg))
	}
	for _, row := range strings.Split(out, "\x00") {
		if row == "" {
			continue
		}
		if len(row) < 4 {
			return w, fmt.Errorf("git status 返回了无法解析的记录")
		}
		path := row[3:]
		w.Dirty = append(w.Dirty, path)
		switch row[:2] {
		case "??":
			w.Untracked = append(w.Untracked, path)
		case "DD", "AU", "UD", "UA", "DU", "AA", "UU":
			w.Unmerged = append(w.Unmerged, path)
		default:
			if row[0] != ' ' && row[1] != ' ' {
				w.Mixed = append(w.Mixed, path)
			}
		}
	}
	sort.Strings(w.Dirty)
	return w, nil
}
