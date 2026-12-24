// Package guard implements glob matching, Fork delta auditing, and diff checks.
package guard

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"forker/internal/gitutil"
	"forker/internal/manifest"
)

var conflictMarkerRe = regexp.MustCompile(`^(<{7}|={7}|>{7})(?:\s|$)`)

// StalePatch describes an active patch with no matching changed files.
type StalePatch struct {
	ID     string `json:"id"`
	Level  string `json:"level"`
	Reason string `json:"reason"`
}

// DeltaReport holds the structured output of `forker delta`.
type DeltaReport struct {
	BaseRef                string             `json:"base_ref"`
	MergeBase              string             `json:"merge_base"`
	Ahead                  *int               `json:"ahead"`
	Behind                 *int               `json:"behind"`
	TotalChangedFiles      int                `json:"total_changed_files"`
	Counts                 map[string]int     `json:"counts"`
	Insertions             int                `json:"insertions"`
	Deletions              int                `json:"deletions"`
	ExtensionFiles         []gitutil.FileStat `json:"extension_files"`
	TrackedUpstreamFiles   []gitutil.FileStat `json:"tracked_upstream_files"`
	UntrackedUpstreamFiles []gitutil.FileStat `json:"untracked_upstream_files"`
	DirtyFiles             []string           `json:"dirty_files"`
	StalePatches           []StalePatch       `json:"stale_patches"`
	LevelCounts            map[string]int     `json:"level_counts"`
	StatusCounts           map[string]int     `json:"status_counts"`
	ManifestPath           string             `json:"manifest_path,omitempty"`
	Error                  string             `json:"error,omitempty"`
}

// CheckDiffReport holds the structured output of `forker check-diff`.
type CheckDiffReport struct {
	Passed       bool     `json:"passed"`
	BaseRef      string   `json:"base_ref"`
	MergeBase    string   `json:"merge_base"`
	CheckedFiles int      `json:"checked_files"`
	Failures     []string `json:"failures"`
	Warnings     []string `json:"warnings"`
}

// MatchGlob matches a relative POSIX path against a glob pattern supporting **, *, and ?.
func MatchGlob(relPath, pattern string) bool {
	re := globToRegex(pattern)
	return re.MatchString(gitutil.NormalizePath(relPath))
}

func globToRegex(pattern string) *regexp.Regexp {
	pat := gitutil.NormalizePath(pattern)
	var b strings.Builder
	b.WriteString("(?s)^")
	for i := 0; i < len(pat); {
		ch := pat[i]
		switch ch {
		case '*':
			if i+1 < len(pat) && pat[i+1] == '*' {
				if i+2 < len(pat) && pat[i+2] == '/' {
					b.WriteString(`(?:.*/)?`)
					i += 3
				} else {
					b.WriteString(`.*`)
					i += 2
				}
			} else {
				b.WriteString(`[^/]*`)
				i++
			}
		case '?':
			b.WriteString(`[^/]`)
			i++
		default:
			_, n := utf8.DecodeRuneInString(pat[i:])
			b.WriteString(regexp.QuoteMeta(pat[i : i+n]))
			i += n
		}
	}
	b.WriteByte('$')
	return regexp.MustCompile(b.String())
}

// Compile once per declaration, not once per file in a large fork.
type pathSet []*regexp.Regexp

func compilePaths(patterns []string) pathSet {
	paths := make(pathSet, 0, len(patterns))
	for _, pattern := range patterns {
		paths = append(paths, globToRegex(pattern))
	}
	return paths
}

func (paths pathSet) matches(relPath string) bool {
	for _, re := range paths {
		if re.MatchString(relPath) {
			return true
		}
	}
	return false
}

// IsExtensionPath reports whether relPath lives under one of the declared extension roots.
func IsExtensionPath(relPath string, roots []string) bool {
	norm := gitutil.NormalizePath(relPath)
	for _, r := range roots {
		nr := gitutil.NormalizePath(r)
		if strings.HasSuffix(nr, "/") {
			if strings.HasPrefix(norm, nr) {
				return true
			}
		} else if norm == nr || strings.HasPrefix(norm, nr+"/") {
			return true
		}
	}
	return false
}

// ComputeDelta computes Fork delta statistics against the resolved upstream base.
func ComputeDelta(repo, explicitBase string, data map[string]any, manifestPath string, policy manifest.DeltaPolicy) DeltaReport {
	ref, mergeBase, err := gitutil.ResolveBaseRef(repo, manifest.BaseCandidates(explicitBase, data))
	if err != nil {
		return DeltaReport{ManifestPath: manifestPath, Error: err.Error()}
	}
	stats, err := gitutil.DiffStats(repo, mergeBase, "HEAD")
	if err != nil {
		return DeltaReport{ManifestPath: manifestPath, Error: err.Error()}
	}
	work, err := gitutil.Status(repo)
	if err != nil {
		return DeltaReport{ManifestPath: manifestPath, Error: err.Error()}
	}
	dirty := work.Dirty
	ahead, behind := gitutil.AheadBehind(repo, ref)

	var activePatterns []string
	for _, p := range manifest.ActivePatches(data) {
		activePatterns = append(activePatterns, manifest.TouchPatterns(p)...)
	}

	activePaths := compilePaths(activePatterns)
	report := DeltaReport{
		BaseRef:                ref,
		MergeBase:              mergeBase,
		Ahead:                  ahead,
		Behind:                 behind,
		TotalChangedFiles:      len(stats),
		Counts:                 map[string]int{"added": 0, "modified": 0, "deleted": 0, "renamed": 0, "copied": 0},
		ExtensionFiles:         []gitutil.FileStat{},
		TrackedUpstreamFiles:   []gitutil.FileStat{},
		UntrackedUpstreamFiles: []gitutil.FileStat{},
		DirtyFiles:             dirty,
		StalePatches:           []StalePatch{},
		LevelCounts:            map[string]int{},
		StatusCounts:           map[string]int{},
		ManifestPath:           manifestPath,
	}
	for _, lvl := range manifest.ValidLevels {
		report.LevelCounts[lvl] = 0
	}
	for _, st := range manifest.ValidStatuses {
		report.StatusCounts[st] = 0
	}

	changedPaths := make([]string, 0, len(stats))
	for _, item := range stats {
		changedPaths = append(changedPaths, item.Path)
		if item.OldPath != "" {
			changedPaths = append(changedPaths, item.OldPath)
		}
		report.Counts[item.Status]++
		report.Insertions += item.Insertions
		report.Deletions += item.Deletions
		switch {
		case isolated(item, policy.ExtensionRoots):
			report.ExtensionFiles = append(report.ExtensionFiles, item)
		case registered(item, policy.ExtensionRoots, activePaths):
			report.TrackedUpstreamFiles = append(report.TrackedUpstreamFiles, item)
		default:
			report.UntrackedUpstreamFiles = append(report.UntrackedUpstreamFiles, item)
		}
	}

	for _, p := range manifest.AllPatches(data) {
		lvl := manifest.AsString(p["level"])
		if _, ok := report.LevelCounts[lvl]; ok {
			report.LevelCounts[lvl]++
		}
		st := manifest.AsString(p["status"])
		if _, ok := report.StatusCounts[st]; ok {
			report.StatusCounts[st]++
		}
		if manifest.ActiveStatuses[st] && lvl != "L0" {
			pats := compilePaths(manifest.TouchPatterns(p))
			if len(pats) == 0 {
				continue
			}
			hit := false
			for _, cp := range changedPaths {
				if pats.matches(cp) {
					hit = true
					break
				}
			}
			if !hit {
				for _, df := range dirty {
					if pats.matches(df) {
						hit = true
						break
					}
				}
			}
			if !hit {
				report.StalePatches = append(report.StalePatches, StalePatch{
					ID:     manifest.AsString(p["id"]),
					Level:  lvl,
					Reason: "touches.files 在当前相对上游的差异中未命中任何变更文件",
				})
			}
		}
	}

	return report
}

// A rename across the isolation boundary must account for the source as well.
func isolated(f gitutil.FileStat, roots []string) bool {
	return IsExtensionPath(f.Path, roots) && (f.OldPath == "" || IsExtensionPath(f.OldPath, roots))
}

func registered(f gitutil.FileStat, roots []string, patterns pathSet) bool {
	covered := func(p string) bool { return IsExtensionPath(p, roots) || patterns.matches(p) }
	return covered(f.Path) && (f.OldPath == "" || covered(f.OldPath))
}
