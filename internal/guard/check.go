package guard

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"forker/internal/gitutil"
	"forker/internal/manifest"
)

// CheckDiff audits the effective working tree. A clean checkout therefore
// checks exactly HEAD, while local edits cannot bypass the path policy.
func CheckDiff(repo, explicitBase string, data map[string]any, manifestPath string, configErr error, policy manifest.DeltaPolicy, strict bool, planFile string) CheckDiffReport {
	report := CheckDiffReport{Failures: []string{}, Warnings: []string{}}
	var ledger manifest.Ledger
	fail := func(msg string) { report.Failures = append(report.Failures, msg) }
	if configErr != nil {
		fail(configErr.Error())
	} else if data == nil {
		fail("未找到 manifest，请先运行 forker init。")
	} else {
		vr := manifest.Validate(data, repo, manifestPath)
		report.Failures = append(report.Failures, vr.Errors...)
		report.Warnings = append(report.Warnings, vr.Warnings...)
		cfg, _ := data["fork"].(map[string]any)
		var err error
		ledger, err = manifest.ReadLedger(repo, manifest.AsString(cfg["upstream_branch"]))
		if err != nil {
			fail(err.Error())
		} else {
			report.Warnings = append(report.Warnings, ledger.Warnings...)
			if ledger.LastFull != "" {
				if _, _, code := gitutil.Run(repo, "merge-base", "--is-ancestor", ledger.LastFull, "HEAD"); code != 0 {
					fail("ledger.yaml: 完整同步目标不在 HEAD 历史中，请核对基线或补齐历史。")
				}
			}
		}
	}

	work, err := gitutil.Status(repo)
	if err != nil {
		fail(err.Error())
		return report
	}
	if len(work.Unmerged) > 0 {
		fail("存在未解决的 Git 冲突文件: " + strings.Join(work.Unmerged, ", "))
	}
	if len(work.Mixed) > 0 {
		report.Warnings = append(report.Warnings, "暂存区与工作区均有改动，本次检查工作区版本，请另审 git diff --cached: "+strings.Join(work.Mixed, ", "))
	}
	ref, base, err := gitutil.ResolveBaseRef(repo, manifest.BaseCandidates(explicitBase, data))
	report.BaseRef, report.MergeBase = ref, base
	var stats []gitutil.FileStat
	if err != nil {
		fail(err.Error())
	} else {
		stats, err = gitutil.DiffStats(repo, base, "")
		if err != nil {
			fail(err.Error())
		}
	}
	// A staged deletion followed by an untracked replacement is one path.
	seen := map[string]bool{}
	for _, f := range stats {
		seen[f.Path] = true
	}
	for _, path := range work.Untracked {
		if !seen[path] {
			stats = append(stats, gitutil.FileStat{Path: path, Status: "added"})
		}
	}
	if planFile != "" {
		if err := verifySync(repo, planFile, data, ledger, work); err != nil {
			fail(err.Error())
		}
	}
	if err == nil && data != nil {
		if msg := unreviewedBase(repo, ref, base, data, ledger); msg != "" {
			report.Warnings = append(report.Warnings, msg)
		}
	}
	report.checkPaths(data, policy, stats)
	changed := map[string]bool{}
	for _, path := range work.Dirty {
		changed[path] = true
	}
	for _, f := range stats {
		changed[f.Path] = true
	}
	report.scan(repo, manifestPath, manifest.ActivePatches(data), changed)
	report.Passed = len(report.Failures) == 0 && (!strict || len(report.Warnings) == 0)
	return report
}

var managementPaths = []string{".fork/", ".agents/skills/", "AGENTS.md", "agents.md", ".claude/skills/", "CLAUDE.md", ".cursor/rules/forker.mdc"}

func (r *CheckDiffReport) checkPaths(data map[string]any, policy manifest.DeltaPolicy, stats []gitutil.FileStat) {
	var patterns, untracked, unregistered []string
	for _, p := range manifest.ActivePatches(data) {
		patterns = append(patterns, manifest.TouchPatterns(p)...)
	}
	activePaths := compilePaths(patterns)
	bulk := 0
	for _, f := range stats {
		if isolated(f, policy.ExtensionRoots) {
			if !isolated(f, managementPaths) {
				bulk++
				if !activePaths.matches(f.Path) {
					unregistered = append(unregistered, f.Path)
				}
			}
			continue
		}
		bulk++
		if f.Insertions+f.Deletions > policy.WarnUpstreamFileChangedLines {
			r.Warnings = append(r.Warnings, fmt.Sprintf("上游文件改动较大: %s (+%d/-%d，阈值 %d 行)，请复查 FRK-003。", f.Path, f.Insertions, f.Deletions, policy.WarnUpstreamFileChangedLines))
		}
		if !registered(f, policy.ExtensionRoots, activePaths) {
			name := f.Path
			if f.OldPath != "" {
				name = f.OldPath + " → " + name
			}
			untracked = append(untracked, name)
		}
	}
	if bulk > 0 && bulk >= policy.WarnBulkModifiedFiles {
		r.Warnings = append(r.Warnings, fmt.Sprintf("改动文件总数达到 %d（阈值 %d），请复查 FRK-004。", bulk, policy.WarnBulkModifiedFiles))
	}
	if len(unregistered) > 0 {
		r.Warnings = append(r.Warnings, fmt.Sprintf("隔离目录有 %d 个未登记文件，请核对 FRK-005: %s", len(unregistered), strings.Join(unregistered[:min(10, len(unregistered))], ", ")))
	}
	if len(untracked) > policy.MaxUntrackedUpstreamFiles {
		r.Failures = append(r.Failures, fmt.Sprintf("存在 %d 个未登记的上游改动文件（允许上限 %d）: %s", len(untracked), policy.MaxUntrackedUpstreamFiles, strings.Join(untracked[:min(10, len(untracked))], ", ")))
	}
}

type literalRule struct {
	id, rule, pattern, text string
	paths                   pathSet
	found                   bool
}

// A MUST literal is existential across the patch, not required in every file.
// Include unchanged files so a PR touching only tests does not produce a
// false failure, and deletion of the last matching file cannot silently pass.
func (r *CheckDiffReport) scan(repo, manifestPath string, patches []map[string]any, changed map[string]bool) {
	var rules []*literalRule
	for _, p := range patches {
		paths := compilePaths(manifest.TouchPatterns(p))
		constraints, _ := p["constraints"].([]any)
		for _, raw := range constraints {
			c, _ := raw.(map[string]any)
			pat := manifest.AsString(c["pattern"])
			if pat == "" {
				continue
			}
			rules = append(rules, &literalRule{id: manifest.AsString(p["id"]), rule: manifest.AsString(c["rule"]), text: manifest.AsString(c["text"]), pattern: pat, paths: paths})
		}
	}
	scan := map[string][]*literalRule{}
	for path := range changed {
		scan[path] = nil
	}
	if len(rules) > 0 {
		files, msg, code := gitutil.Run(repo, "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--deduplicate")
		if code != 0 {
			r.Failures = append(r.Failures, "git ls-files 失败: "+msg)
			return
		}
		for _, path := range strings.Split(files, "\x00") {
			if path == "" || filepath.Join(repo, path) == manifestPath {
				continue
			}
			for _, rule := range rules {
				if rule.paths.matches(path) {
					scan[path] = append(scan[path], rule)
				}
			}
		}
	}
	names := make([]string, 0, len(scan))
	for path := range scan {
		names = append(names, path)
	}
	sort.Strings(names)
	for _, path := range names {
		abs := filepath.Join(repo, path)
		info, err := os.Lstat(abs)
		if os.IsNotExist(err) || (err == nil && !info.Mode().IsRegular()) {
			continue
		}
		if err != nil {
			r.Failures = append(r.Failures, err.Error())
			continue
		}
		raw, err := os.ReadFile(abs)
		if err != nil {
			r.Failures = append(r.Failures, err.Error())
			continue
		}
		if bytes.IndexByte(raw, 0) >= 0 || !utf8.Valid(raw) {
			continue
		}
		r.CheckedFiles++
		if changed[path] {
			var hits []int
			for i, line := range bytes.Split(raw, []byte("\n")) {
				if conflictMarkerRe.Match(line) {
					hits = append(hits, i+1)
				}
				if len(hits) == 5 {
					break
				}
			}
			if len(hits) > 0 {
				r.Failures = append(r.Failures, fmt.Sprintf("检测到冲突标记: %s (行: %v)", path, hits))
			}
		}
		for _, rule := range scan[path] {
			if !bytes.Contains(raw, []byte(rule.pattern)) {
				continue
			}
			rule.found = true
			if rule.rule == "MUST_NOT" {
				r.Failures = append(r.Failures, fmt.Sprintf("违反 MUST_NOT 约束 [%s]: %s 包含禁用模式 %q（%s）", rule.id, path, rule.pattern, rule.text))
			}
		}
	}
	for _, rule := range rules {
		if rule.rule == "MUST" && !rule.found {
			r.Failures = append(r.Failures, fmt.Sprintf("违反 MUST 约束 [%s]: 登记范围内未找到 %q（%s）", rule.id, rule.pattern, rule.text))
		}
	}
}
