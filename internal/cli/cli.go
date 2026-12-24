// Package cli implements the Forker single-binary command line interface.
package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"forker"
	"forker/internal/gitutil"
	"forker/internal/guard"
	"forker/internal/manifest"
)

// Version is the current Forker CLI version (overridable via -ldflags).
var Version = "0.1.0"

// Run executes the CLI command and returns a process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printHelp(stdout)
		return 0
	}

	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "init":
		return cmdInit(rest, stdout, stderr)
	case "skills":
		return cmdSkills(rest, stdout, stderr)
	case "validate-manifest":
		return cmdValidateManifest(rest, stdout, stderr)
	case "delta":
		return cmdDelta(rest, stdout, stderr)
	case "check-diff":
		return cmdCheckDiff(rest, stdout, stderr)
	case "status":
		return cmdStatus(rest, stdout, stderr)
	case "version", "--version", "-v":
		fmt.Fprintf(stdout, "forker %s\n", Version)
		return 0
	case "help", "--help", "-h":
		printHelp(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "未知命令: %s\n\n", cmd)
		printHelp(stderr)
		return 2
	}
}

func printHelp(w io.Writer) {
	fmt.Fprintln(w, `forker — 面向长期 Fork 维护的 AI 编程约束与指导框架 CLI

用法:
  forker <command> [options]

命令:
  init [target]       一键初始化 AGENTS.md、.fork/ 与 .agents/skills/（默认当前目录）
  skills              列出内置的 Fork 全生命周期 Skills
  validate-manifest   校验 .fork/manifest.yaml 结构与 L0–L5 规则
  delta               审计 Fork 相对上游基准的差异与未登记修改
  check-diff          检查冲突标记、上游改动体量、未登记修改与 MUST_NOT 模式
  status              输出当前 Fork 健康摘要
  version             输出版本号
  help                显示帮助

示例:
  forker init                         # 在当前 Fork 仓库一键初始化
  forker init --claude --cursor       # 额外生成 CLAUDE.md、.claude/skills/ 与 Cursor 规则
  forker delta                        # 审计相对上游基准的差异
  forker check-diff --strict          # 提交前严格校验`)
}

// reorderArgs moves flags before positional arguments so users can write
// either `forker init --claude ./repo` or `forker init ./repo --claude`.
func reorderArgs(args []string, valueFlags map[string]bool) []string {
	var flags []string
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if !strings.Contains(name, "=") && valueFlags[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
		} else {
			pos = append(pos, a)
		}
	}
	return append(flags, pos...)
}

func cmdInit(args []string, stdout, stderr io.Writer) int {
	fsFlags := flag.NewFlagSet("init", flag.ContinueOnError)
	fsFlags.SetOutput(stderr)
	upstream := fsFlags.String("upstream", "", "显式指定上游基准（如 upstream/main），默认自动探测")
	extRoot := fsFlags.String("extension-root", "fork/", "定制代码隔离目录约定（默认 fork/）")
	withClaude := fsFlags.Bool("claude", false, "同时生成 CLAUDE.md (@AGENTS.md) 与 .claude/skills/")
	withCursor := fsFlags.Bool("cursor", false, "同时生成 .cursor/rules/forker.mdc")
	allAgents := fsFlags.Bool("all-agents", false, "同时启用 Claude Code 与 Cursor 适配文件")
	minimal := fsFlags.Bool("minimal", false, "仅生成 AGENTS.md 与 .fork/，不写入 skills/")
	dryRun := fsFlags.Bool("dry-run", false, "预览将创建的文件，不实际写入")
	force := fsFlags.Bool("force", false, "覆盖已存在文件")

	ordered := reorderArgs(args, map[string]bool{"upstream": true, "extension-root": true})
	if err := fsFlags.Parse(ordered); err != nil {
		return 2
	}

	target := "."
	if fsFlags.NArg() > 0 {
		target = fsFlags.Arg(0)
	}
	repo, err := filepath.Abs(target)
	if err != nil {
		fmt.Fprintf(stderr, "错误: 无法解析目标路径 %s: %v\n", target, err)
		return 1
	}
	if info, err := os.Stat(repo); err != nil || !info.IsDir() {
		fmt.Fprintf(stderr, "错误: 目标目录不存在: %s\n", repo)
		return 1
	}

	det := gitutil.DetectUpstream(repo, *upstream)
	er := strings.TrimSpace(*extRoot)
	if er == "" {
		er = "fork/"
	}
	if !strings.HasSuffix(er, "/") {
		er += "/"
	}

	replacer := strings.NewReplacer(
		"upstream_remote: upstream", "upstream_remote: "+det.Remote,
		"upstream_branch: main", "upstream_branch: "+det.Branch,
		`base_ref: ""`, fmt.Sprintf(`base_ref: %q`, det.BaseSHA),
		`last_synced_sha: ""`, fmt.Sprintf(`last_synced_sha: %q`, det.BaseSHA),
		"extension_root: fork/", "extension_root: "+er,
		"upstream/main", det.Remote+"/"+det.Branch,
		"`fork/`", "`"+er+"`",
	)

	var created []string
	var skipped []string

	writeBytes := func(dstRel string, data []byte) error {
		dst := filepath.Join(repo, filepath.FromSlash(dstRel))
		if existsAny(dst) && !*force {
			skipped = append(skipped, dstRel)
			return nil
		}
		if !*dryRun {
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(dst, data, 0o644); err != nil {
				return err
			}
		}
		created = append(created, dstRel)
		return nil
	}

	writeEmbedded := func(srcPath, dstRel string, patch bool) error {
		raw, err := fs.ReadFile(forker.Assets, srcPath)
		if err != nil {
			return fmt.Errorf("缺少内置模板 %s: %w", srcPath, err)
		}
		if patch {
			raw = []byte(replacer.Replace(string(raw)))
		}
		return writeBytes(dstRel, raw)
	}

	installSkills := func(dstRootRel string) error {
		names, err := listEmbeddedSkills()
		if err != nil {
			return err
		}
		for _, name := range names {
			skillRoot := filepath.Join(repo, filepath.FromSlash(dstRootRel), name)
			dstRel := gitutil.NormalizePath(filepath.Join(dstRootRel, name))
			if existsAny(skillRoot) && !*force {
				skipped = append(skipped, dstRel)
				continue
			}
			if !*dryRun {
				if *force && existsAny(skillRoot) {
					if err := os.RemoveAll(skillRoot); err != nil {
						return err
					}
				}
				srcRoot := "skills/" + name
				err := fs.WalkDir(forker.Assets, srcRoot, func(p string, d fs.DirEntry, walkErr error) error {
					if walkErr != nil {
						return walkErr
					}
					relInside := strings.TrimPrefix(p, srcRoot)
					relInside = strings.TrimPrefix(relInside, "/")
					outPath := skillRoot
					if relInside != "" {
						outPath = filepath.Join(skillRoot, filepath.FromSlash(relInside))
					}
					if d.IsDir() {
						return os.MkdirAll(outPath, 0o755)
					}
					content, err := fs.ReadFile(forker.Assets, p)
					if err != nil {
						return err
					}
					if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
						return err
					}
					return os.WriteFile(outPath, content, 0o644)
				})
				if err != nil {
					return err
				}
			}
			created = append(created, dstRel+"/")
		}
		return nil
	}

	steps := []func() error{
		func() error { return writeEmbedded("templates/AGENTS.fork.md", "AGENTS.md", true) },
		func() error { return writeEmbedded("templates/.fork/manifest.yaml", ".fork/manifest.yaml", true) },
		func() error { return writeEmbedded("templates/.fork/ledger.yaml", ".fork/ledger.yaml", true) },
		func() error { return writeEmbedded("templates/.fork/gates.yaml", ".fork/gates.yaml", false) },
		func() error {
			return writeEmbedded(
				"templates/.fork/contracts/feature-contract.template.md",
				".fork/contracts/feature-contract.template.md",
				false,
			)
		},
	}
	if !*minimal {
		steps = append(steps, func() error { return installSkills(".agents/skills") })
	}
	if *withClaude || *allAgents {
		steps = append(steps, func() error { return writeBytes("CLAUDE.md", []byte("@AGENTS.md\n")) })
		if !*minimal {
			steps = append(steps, func() error { return installSkills(".claude/skills") })
		}
	}
	if *withCursor || *allAgents {
		rule := "---\n" +
			"description: Fork 非侵入式开发约束（引用根目录 AGENTS.md）\n" +
			"alwaysApply: true\n" +
			"---\n\n" +
			"本仓库为长期维护的 Fork，请严格遵循根目录 `AGENTS.md` 中的 L0–L5 侵入等级模型与 `FRK` 约束规则。\n"
		steps = append(steps, func() error { return writeBytes(".cursor/rules/forker.mdc", []byte(rule)) })
	}

	for _, step := range steps {
		if err := step(); err != nil {
			fmt.Fprintf(stderr, "错误: %v\n", err)
			return 1
		}
	}

	header := "已完成初始化"
	if *dryRun {
		header = "[DRY-RUN] 计划初始化"
	}
	fmt.Fprintf(stdout, "%s: %s\n", header, repo)
	if det.Detected {
		if det.BaseSHA != "" {
			fmt.Fprintf(stdout, "已自动识别上游基准: %s/%s @ %s\n", det.Remote, det.Branch, det.BaseSHA)
		} else {
			fmt.Fprintf(stdout, "已自动识别上游基准: %s/%s\n", det.Remote, det.Branch)
		}
	} else {
		fmt.Fprintf(stdout, "默认上游配置: %s/%s（未检测到 upstream remote，后续可运行 `git remote add upstream <上游地址>`）\n", det.Remote, det.Branch)
	}
	fmt.Fprintf(stdout, "隔离目录约定: %s\n", er)
	fmt.Fprintln(stdout, "初始化完成，现在可直接打开你的 AI 编程工具开始开发。")

	if len(created) > 0 {
		if *dryRun {
			fmt.Fprintln(stdout, "\n将创建:")
		} else {
			fmt.Fprintln(stdout, "\n已创建:")
		}
		for _, c := range created {
			fmt.Fprintf(stdout, "  + %s\n", c)
		}
	}
	if len(skipped) > 0 {
		fmt.Fprintln(stdout, "\n已跳过（已存在，传 --force 可覆盖）:")
		for _, s := range skipped {
			fmt.Fprintf(stdout, "  = %s\n", s)
		}
	}
	return 0
}

type skillMeta struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Path        string `json:"path"`
}

func cmdSkills(args []string, stdout, stderr io.Writer) int {
	fsFlags := flag.NewFlagSet("skills", flag.ContinueOnError)
	fsFlags.SetOutput(stderr)
	asJSON := fsFlags.Bool("json", false, "输出 JSON")
	if err := fsFlags.Parse(args); err != nil {
		return 2
	}

	names, err := listEmbeddedSkills()
	if err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
		return 1
	}
	items := make([]skillMeta, 0, len(names))
	for _, name := range names {
		p := "skills/" + name + "/SKILL.md"
		raw, err := fs.ReadFile(forker.Assets, p)
		if err != nil {
			continue
		}
		sName, sDesc := parseSkillFrontmatter(name, string(raw))
		items = append(items, skillMeta{Name: sName, Description: sDesc, Path: p})
	}
	if *asJSON {
		return writeJSON(stdout, items)
	}
	fmt.Fprintf(stdout, "Forker 内置 Skills (%d):\n", len(items))
	for _, it := range items {
		fmt.Fprintf(stdout, "  - %s: %s\n", it.Name, it.Description)
	}
	return 0
}

func cmdValidateManifest(args []string, stdout, stderr io.Writer) int {
	fsFlags := flag.NewFlagSet("validate-manifest", flag.ContinueOnError)
	fsFlags.SetOutput(stderr)
	repoFlag := fsFlags.String("repo", ".", "目标仓库路径")
	manifestFlag := fsFlags.String("manifest", "", "显式指定 manifest 文件路径")
	asJSON := fsFlags.Bool("json", false, "输出 JSON")
	if err := fsFlags.Parse(reorderArgs(args, map[string]bool{"repo": true, "manifest": true})); err != nil {
		return 2
	}

	repo, err := filepath.Abs(*repoFlag)
	if err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
		return 1
	}
	mPath, err := manifest.FindManifest(repo, *manifestFlag)
	if err != nil {
		res := manifest.ValidationResult{Valid: false, Errors: []string{err.Error()}, Warnings: []string{}}
		if *asJSON {
			writeJSON(stdout, res)
		} else {
			fmt.Fprintf(stderr, "FAIL: %v\n", err)
		}
		return 1
	}
	data, err := manifest.LoadStructured(mPath)
	if err != nil {
		res := manifest.ValidationResult{Valid: false, Path: mPath, Errors: []string{err.Error()}, Warnings: []string{}}
		if *asJSON {
			writeJSON(stdout, res)
		} else {
			fmt.Fprintf(stderr, "FAIL: %v\n", err)
		}
		return 1
	}
	res := manifest.Validate(data, repo, mPath)
	if *asJSON {
		writeJSON(stdout, res)
	} else {
		tag := "PASS"
		if !res.Valid {
			tag = "FAIL"
		}
		fmt.Fprintf(stdout, "%s: %s (patches=%d)\n", tag, res.Path, res.PatchCount)
		for _, e := range res.Errors {
			fmt.Fprintf(stdout, "  [ERROR] %s\n", e)
		}
		for _, w := range res.Warnings {
			fmt.Fprintf(stdout, "  [WARN]  %s\n", w)
		}
	}
	if res.Valid {
		return 0
	}
	return 1
}

func cmdDelta(args []string, stdout, stderr io.Writer) int {
	fsFlags := flag.NewFlagSet("delta", flag.ContinueOnError)
	fsFlags.SetOutput(stderr)
	repoFlag := fsFlags.String("repo", ".", "目标仓库路径")
	baseFlag := fsFlags.String("base", "", "上游基准 ref（默认自动探测）")
	manifestFlag := fsFlags.String("manifest", "", "显式指定 manifest 文件路径")
	asJSON := fsFlags.Bool("json", false, "输出 JSON")
	if err := fsFlags.Parse(reorderArgs(args, map[string]bool{"repo": true, "base": true, "manifest": true})); err != nil {
		return 2
	}

	repo, err := filepath.Abs(*repoFlag)
	if err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
		return 1
	}
	if !gitutil.IsRepo(repo) {
		fmt.Fprintf(stderr, "错误: 不是有效的 Git 仓库: %s\n", repo)
		return 1
	}

	mPath, _ := manifest.FindManifest(repo, *manifestFlag)
	var data map[string]any
	if mPath != "" {
		data, err = manifest.LoadStructured(mPath)
		if err != nil {
			fmt.Fprintf(stderr, "错误: %v\n", err)
			return 1
		}
	}
	policy := manifest.LoadPolicy(repo)
	report := guard.ComputeDelta(repo, *baseFlag, data, mPath, policy)
	if report.Error != "" {
		if *asJSON {
			writeJSON(stdout, report)
		} else {
			fmt.Fprintf(stderr, "错误: %s\n", report.Error)
		}
		return 1
	}
	if *asJSON {
		return writeJSON(stdout, report)
	}

	fmt.Fprintf(stdout, "Fork 差异审计 — 基准: %s (merge-base: %s)\n", report.BaseRef, shortSHA(report.MergeBase))
	if report.Ahead != nil && report.Behind != nil {
		fmt.Fprintf(stdout, "提交进度: ahead %d / behind %d\n", *report.Ahead, *report.Behind)
	}
	fmt.Fprintf(stdout, "总差异: %d 文件 (+%d / -%d) | 隔离目录: %d | 已登记上游: %d | 未登记上游: %d\n",
		report.TotalChangedFiles, report.Insertions, report.Deletions,
		len(report.ExtensionFiles), len(report.TrackedUpstreamFiles), len(report.UntrackedUpstreamFiles),
	)
	if data == nil {
		fmt.Fprintln(stdout, "  [WARN] 未检测到 manifest，所有非隔离目录改动均归入“未登记上游”。")
	} else {
		var parts []string
		for _, lvl := range manifest.ValidLevels {
			parts = append(parts, fmt.Sprintf("%s:%d", lvl, report.LevelCounts[lvl]))
		}
		fmt.Fprintf(stdout, "补丁等级分布: %s\n", strings.Join(parts, " | "))
	}
	if len(report.UntrackedUpstreamFiles) > 0 {
		fmt.Fprintln(stdout, "未登记的上游改动:")
		for _, it := range report.UntrackedUpstreamFiles {
			fmt.Fprintf(stdout, "  - [%s] %s (+%d/-%d)\n", it.Status, it.Path, it.Insertions, it.Deletions)
		}
	}
	if len(report.StalePatches) > 0 {
		fmt.Fprintln(stdout, "孤儿/疑似过期补丁:")
		for _, sp := range report.StalePatches {
			fmt.Fprintf(stdout, "  - %s (%s): %s\n", sp.ID, sp.Level, sp.Reason)
		}
	}
	if len(report.DirtyFiles) > 0 {
		fmt.Fprintf(stdout, "工作区未提交文件 (%d):\n", len(report.DirtyFiles))
		limit := len(report.DirtyFiles)
		if limit > 20 {
			limit = 20
		}
		for _, df := range report.DirtyFiles[:limit] {
			fmt.Fprintf(stdout, "  * %s\n", df)
		}
		if len(report.DirtyFiles) > 20 {
			fmt.Fprintf(stdout, "  ... 其余 %d 个文件已省略\n", len(report.DirtyFiles)-20)
		}
	}
	return 0
}

func cmdCheckDiff(args []string, stdout, stderr io.Writer) int {
	fsFlags := flag.NewFlagSet("check-diff", flag.ContinueOnError)
	fsFlags.SetOutput(stderr)
	repoFlag := fsFlags.String("repo", ".", "目标仓库路径")
	baseFlag := fsFlags.String("base", "", "上游基准 ref（默认自动探测）")
	manifestFlag := fsFlags.String("manifest", "", "显式指定 manifest 文件路径")
	maxLines := fsFlags.Int("max-upstream-lines", -1, "覆盖单上游文件改动告警阈值")
	maxBulk := fsFlags.Int("max-bulk-files", -1, "覆盖批量修改文件告警阈值")
	strict := fsFlags.Bool("strict", false, "将告警也视为失败（非零退出）")
	asJSON := fsFlags.Bool("json", false, "输出 JSON")
	valueFlags := map[string]bool{
		"repo": true, "base": true, "manifest": true,
		"max-upstream-lines": true, "max-bulk-files": true,
	}
	if err := fsFlags.Parse(reorderArgs(args, valueFlags)); err != nil {
		return 2
	}

	repo, err := filepath.Abs(*repoFlag)
	if err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
		return 1
	}
	if !gitutil.IsRepo(repo) {
		fmt.Fprintf(stderr, "错误: 不是有效的 Git 仓库: %s\n", repo)
		return 1
	}

	mPath, _ := manifest.FindManifest(repo, *manifestFlag)
	var data map[string]any
	var mErr error
	if mPath != "" {
		data, mErr = manifest.LoadStructured(mPath)
	}
	policy := manifest.LoadPolicy(repo)
	if *maxLines >= 0 {
		policy.WarnUpstreamFileChangedLines = *maxLines
	}
	if *maxBulk >= 0 {
		policy.WarnBulkModifiedFiles = *maxBulk
	}
	report := guard.CheckDiff(repo, *baseFlag, data, mPath, mErr, policy, *strict)
	if *asJSON {
		writeJSON(stdout, report)
	} else {
		tag := "PASS"
		if !report.Passed {
			tag = "FAIL"
		}
		base := report.BaseRef
		if base == "" {
			base = "N/A"
		}
		fmt.Fprintf(stdout, "%s: check-diff (checked=%d, base=%s)\n", tag, report.CheckedFiles, base)
		for _, f := range report.Failures {
			fmt.Fprintf(stdout, "  [FAIL] %s\n", f)
		}
		for _, w := range report.Warnings {
			fmt.Fprintf(stdout, "  [WARN] %s\n", w)
		}
	}
	if report.Passed {
		return 0
	}
	return 1
}

type statusSummary struct {
	Repo          string            `json:"repo"`
	ManifestPath  string            `json:"manifest_path,omitempty"`
	ManifestValid *bool             `json:"manifest_valid"`
	ManifestNote  string            `json:"manifest_note,omitempty"`
	Delta         guard.DeltaReport `json:"delta"`
}

func cmdStatus(args []string, stdout, stderr io.Writer) int {
	fsFlags := flag.NewFlagSet("status", flag.ContinueOnError)
	fsFlags.SetOutput(stderr)
	repoFlag := fsFlags.String("repo", ".", "目标仓库路径")
	baseFlag := fsFlags.String("base", "", "上游基准 ref（默认自动探测）")
	manifestFlag := fsFlags.String("manifest", "", "显式指定 manifest 文件路径")
	asJSON := fsFlags.Bool("json", false, "输出 JSON")
	if err := fsFlags.Parse(reorderArgs(args, map[string]bool{"repo": true, "base": true, "manifest": true})); err != nil {
		return 2
	}

	repo, err := filepath.Abs(*repoFlag)
	if err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
		return 1
	}
	if !gitutil.IsRepo(repo) {
		fmt.Fprintf(stderr, "错误: 不是有效的 Git 仓库: %s\n", repo)
		return 1
	}

	mPath, mFindErr := manifest.FindManifest(repo, *manifestFlag)
	var data map[string]any
	var mValid *bool
	mNote := ""
	if mFindErr != nil {
		mNote = mFindErr.Error()
	}
	if mPath != "" {
		loaded, loadErr := manifest.LoadStructured(mPath)
		if loadErr != nil {
			f := false
			mValid = &f
			mNote = loadErr.Error()
		} else {
			data = loaded
			vr := manifest.Validate(data, repo, mPath)
			v := vr.Valid
			mValid = &v
		}
	}

	policy := manifest.LoadPolicy(repo)
	delta := guard.ComputeDelta(repo, *baseFlag, data, mPath, policy)
	summary := statusSummary{
		Repo:          repo,
		ManifestPath:  mPath,
		ManifestValid: mValid,
		ManifestNote:  mNote,
		Delta:         delta,
	}
	if *asJSON {
		return writeJSON(stdout, summary)
	}

	fmt.Fprintf(stdout, "Forker 状态摘要 — %s\n", filepath.Base(repo))
	if mPath == "" {
		fmt.Fprintf(stdout, "Manifest: 缺失 (%s)\n", mNote)
	} else {
		rel := mPath
		if r, err := filepath.Rel(repo, mPath); err == nil {
			rel = gitutil.NormalizePath(r)
		}
		state := "合法"
		if mValid != nil && !*mValid {
			state = "存在错误"
		}
		fmt.Fprintf(stdout, "Manifest: %s (%s)\n", rel, state)
	}
	if delta.Error != "" {
		fmt.Fprintf(stdout, "上游对比: 不可用 (%s)\n", delta.Error)
		return 0
	}
	if delta.Ahead != nil && delta.Behind != nil {
		fmt.Fprintf(stdout, "上游基准: %s @ %s | ahead %d / behind %d\n",
			delta.BaseRef, shortSHA(delta.MergeBase), *delta.Ahead, *delta.Behind,
		)
	} else {
		fmt.Fprintf(stdout, "上游基准: %s @ %s\n", delta.BaseRef, shortSHA(delta.MergeBase))
	}
	fmt.Fprintf(stdout, "差异文件: %d (隔离 %d / 已登记上游 %d / 未登记上游 %d)\n",
		delta.TotalChangedFiles, len(delta.ExtensionFiles),
		len(delta.TrackedUpstreamFiles), len(delta.UntrackedUpstreamFiles),
	)
	if data != nil {
		fmt.Fprintf(stdout, "补丁状态: active=%d candidate_retire=%d upstreamed=%d retired=%d\n",
			delta.StatusCounts["active"], delta.StatusCounts["candidate_retire"],
			delta.StatusCounts["upstreamed"], delta.StatusCounts["retired"],
		)
	}
	return 0
}

func listEmbeddedSkills() ([]string, error) {
	entries, err := fs.ReadDir(forker.Assets, "skills")
	if err != nil {
		return nil, fmt.Errorf("读取内置 skills 失败: %w", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := fs.Stat(forker.Assets, "skills/"+e.Name()+"/SKILL.md"); err == nil {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

func parseSkillFrontmatter(fallbackName, text string) (name, desc string) {
	name = fallbackName
	if !strings.HasPrefix(text, "---") {
		return name, ""
	}
	parts := strings.SplitN(text, "---", 3)
	if len(parts) < 3 {
		return name, ""
	}
	for _, line := range strings.Split(parts[1], "\n") {
		if strings.HasPrefix(line, "name:") {
			name = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "name:")), `"'`)
		} else if strings.HasPrefix(line, "description:") {
			desc = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "description:")), `"'`)
		}
	}
	return name, desc
}

func existsAny(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func writeJSON(w io.Writer, v any) int {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return 1
	}
	return 0
}

func shortSHA(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}
