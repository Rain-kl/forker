// Package guard implements glob matching, Fork delta auditing, and diff checks.
package guard

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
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
	b.WriteByte('^')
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
			b.WriteString(regexp.QuoteMeta(string(ch)))
			i++
		}
	}
	b.WriteByte('$')
	return regexp.MustCompile(b.String())
}

func matchesAny(relPath string, patterns []string) bool {
	for _, p := range patterns {
		if MatchGlob(relPath, p) {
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
	ref, mergeBase := gitutil.ResolveBaseRef(repo, manifest.BaseCandidates(explicitBase, data))
	if ref == "" || mergeBase == "" {
		return DeltaReport{
			ManifestPath: manifestPath,
			Error:        "无法解析上游基准引用。请通过 --base 指定，或先配置 upstream remote / manifest.fork.base_ref。",
		}
	}

	stats := gitutil.DiffStats(repo, mergeBase)
	dirty := gitutil.DirtyFiles(repo)
	ahead, behind := gitutil.AheadBehind(repo, ref)

	var activePatterns []string
	for _, p := range manifest.ActivePatches(data) {
		activePatterns = append(activePatterns, manifest.TouchPatterns(p)...)
	}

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
		report.Counts[item.Status]++
		report.Insertions += item.Insertions
		report.Deletions += item.Deletions
		switch {
		case IsExtensionPath(item.Path, policy.ExtensionRoots):
			report.ExtensionFiles = append(report.ExtensionFiles, item)
		case len(activePatterns) > 0 && matchesAny(item.Path, activePatterns):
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
			pats := manifest.TouchPatterns(p)
			if len(pats) == 0 {
				continue
			}
			hit := false
			for _, cp := range changedPaths {
				if matchesAny(cp, pats) {
					hit = true
					break
				}
			}
			if !hit {
				for _, df := range dirty {
					if matchesAny(df, pats) {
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

// CheckDiff performs conflict-marker, intrusion-volume, untracked-delta, and MUST_NOT pattern checks.
func CheckDiff(repo, explicitBase string, data map[string]any, manifestPath string, manifestErr error, policy manifest.DeltaPolicy, strict bool) CheckDiffReport {
	report := CheckDiffReport{
		Failures: []string{},
		Warnings: []string{},
	}

	if manifestErr != nil && manifestPath != "" {
		report.Failures = append(report.Failures, "Manifest 解析失败: "+manifestErr.Error())
	}

	if unmerged := gitutil.UnmergedFiles(repo); len(unmerged) > 0 {
		report.Failures = append(report.Failures, "存在未解决的 Git 冲突文件: "+strings.Join(unmerged, ", "))
	}

	dirty := gitutil.DirtyFiles(repo)
	ref, mergeBase := gitutil.ResolveBaseRef(repo, manifest.BaseCandidates(explicitBase, data))
	report.BaseRef = ref
	report.MergeBase = mergeBase

	var deltaStats []gitutil.FileStat
	if ref != "" && mergeBase != "" {
		deltaStats = gitutil.DiffStats(repo, mergeBase)
	} else {
		report.Warnings = append(report.Warnings, "未解析到上游基准 ref，仅执行冲突标记与工作区检查。")
	}

	scanSet := map[string]bool{}
	for _, df := range dirty {
		scanSet[df] = true
	}
	for _, s := range deltaStats {
		if s.Status != "deleted" {
			scanSet[s.Path] = true
		}
	}
	filesToScan := make([]string, 0, len(scanSet))
	for f := range scanSet {
		filesToScan = append(filesToScan, f)
	}
	sort.Strings(filesToScan)
	report.CheckedFiles = len(filesToScan)

	for _, rel := range filesToScan {
		hits := scanConflictMarkers(filepath.Join(repo, rel))
		if len(hits) > 0 {
			if len(hits) > 5 {
				hits = hits[:5]
			}
			report.Failures = append(report.Failures, fmt.Sprintf("检测到冲突标记: %s (行: %v)", rel, hits))
		}
	}

	if len(deltaStats) > 0 {
		if len(deltaStats) >= policy.WarnBulkModifiedFiles {
			report.Warnings = append(report.Warnings, fmt.Sprintf(
				"改动文件总数达到 %d（阈值 %d），请核查是否混入无关重构或批量格式化（FRK-004）。",
				len(deltaStats), policy.WarnBulkModifiedFiles,
			))
		}
		var activePatterns []string
		for _, p := range manifest.ActivePatches(data) {
			activePatterns = append(activePatterns, manifest.TouchPatterns(p)...)
		}

		var untracked []string
		var nonExt []string
		for _, item := range deltaStats {
			if IsExtensionPath(item.Path, policy.ExtensionRoots) {
				continue
			}
			nonExt = append(nonExt, item.Path)
			totalLines := item.Insertions + item.Deletions
			if totalLines > policy.WarnUpstreamFileChangedLines {
				report.Warnings = append(report.Warnings, fmt.Sprintf(
					"上游文件改动较大: %s (+%d/-%d，阈值 %d 行) — 请复查是否越级 L3->L4（FRK-003）。",
					item.Path, item.Insertions, item.Deletions, policy.WarnUpstreamFileChangedLines,
				))
			}
			if data != nil && !(len(activePatterns) > 0 && matchesAny(item.Path, activePatterns)) {
				untracked = append(untracked, item.Path)
			}
		}

		if data == nil {
			if len(nonExt) > 0 {
				report.Warnings = append(report.Warnings, fmt.Sprintf(
					"未找到 .fork/manifest.yaml，检测到 %d 个非隔离目录改动未受契约跟踪（FRK-005）。",
					len(nonExt),
				))
			}
		} else if len(untracked) > policy.MaxUntrackedUpstreamFiles {
			shown := untracked
			if len(shown) > 10 {
				shown = shown[:10]
			}
			report.Failures = append(report.Failures, fmt.Sprintf(
				"存在 %d 个未登记的上游改动文件（允许上限 %d）: %s",
				len(untracked), policy.MaxUntrackedUpstreamFiles, strings.Join(shown, ", "),
			))
		}
	}

	// Mechanical MUST_NOT pattern scan
	if data != nil {
		manifestRel := ""
		if manifestPath != "" {
			if rel, err := filepath.Rel(repo, manifestPath); err == nil {
				manifestRel = gitutil.NormalizePath(rel)
			}
		}
		for _, p := range manifest.ActivePatches(data) {
			pats := manifest.TouchPatterns(p)
			if len(pats) == 0 {
				continue
			}
			var matchedFiles []string
			for _, rel := range filesToScan {
				if rel == manifestRel {
					continue
				}
				if matchesAny(rel, pats) {
					matchedFiles = append(matchedFiles, rel)
				}
			}
			constraints, _ := p["constraints"].([]any)
			for _, cItem := range constraints {
				c, ok := cItem.(map[string]any)
				if !ok || manifest.AsString(c["rule"]) != "MUST_NOT" {
					continue
				}
				pat := strings.TrimSpace(manifest.AsString(c["pattern"]))
				if pat == "" {
					continue
				}
				for _, rel := range matchedFiles {
					raw, err := os.ReadFile(filepath.Join(repo, rel))
					if err != nil || !utf8.Valid(raw) {
						continue
					}
					if strings.Contains(string(raw), pat) {
						report.Failures = append(report.Failures, fmt.Sprintf(
							"违反 MUST_NOT 约束 [%s]: %s 包含禁用模式 %q（%s）",
							manifest.AsString(p["id"]), rel, pat, manifest.AsString(c["text"]),
						))
					}
				}
			}
		}
	}

	report.Passed = len(report.Failures) == 0 && (!strict || len(report.Warnings) == 0)
	return report
}

func scanConflictMarkers(path string) []int {
	raw, err := os.ReadFile(path)
	if err != nil || !utf8.Valid(raw) {
		return nil
	}
	var hits []int
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	for i, line := range lines {
		if conflictMarkerRe.MatchString(line) {
			hits = append(hits, i+1)
		}
	}
	return hits
}
