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

// Version is the current Forker CLI version (commit hash injected via -ldflags).
var Version = "dev"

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
	case "upgrade", "update":
		return cmdUpgrade(rest, stdout, stderr)
	case "remove", "uninstall":
		return cmdRemove(rest, stdout, stderr)
	case "skills":
		return cmdSkills(rest, stdout, stderr)
	case "validate-manifest":
		return cmdValidateManifest(rest, stdout, stderr)
	case "delta":
		return cmdDelta(rest, stdout, stderr)
	case "check-diff":
		return cmdCheckDiff(rest, stdout, stderr)
	case "sync-plan":
		return cmdSyncPlan(rest, stdout, stderr)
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
  upgrade [target]    依据 .fork/version.json 与当时提交清除旧工作流并升级到当前版本
  remove [target]     安全移除 Forker 安装的标记区块、skills 与未写入数据的 .fork/
  skills              列出内置的 Fork 全生命周期 Skills
  validate-manifest   校验 .fork/manifest.yaml 结构与 L0–L5 规则
  delta               审计 Fork 相对上游基准的差异与未登记修改
  check-diff          检查冲突标记、上游改动体量、未登记修改与 MUST/MUST_NOT 字面量
  sync-plan           只读分析待同步区间、依赖影响及验证范围
  status              输出当前 Fork 健康摘要
  version             输出版本号
  help                显示帮助

示例:
  forker init                         # 在当前 Fork 仓库一键初始化并自动提交
  forker init --claude --cursor       # 额外生成 CLAUDE.md、.claude/skills/ 与 Cursor 规则
  forker upgrade --dry-run            # 预览将删除的旧工作流与新版本覆盖范围
  forker upgrade                      # 升级已初始化的项目并自动提交
  forker remove --dry-run             # 预览移除操作，不修改文件
  forker remove                       # 安全移除（若 .fork/ 含定制记录则默认保留）
  forker delta                        # 审计相对上游基准的差异
  forker check-diff --strict          # 提交前严格校验
  forker check-diff --strict --sync-plan <计划.json>  # 核对同步前后的能力与验收证据`)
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

func templateValues(det gitutil.UpstreamDetection, er string) *strings.Replacer {
	return strings.NewReplacer(
		"upstream_remote: upstream", fmt.Sprintf("upstream_remote: %q", det.Remote),
		"upstream_branch: main", fmt.Sprintf("upstream_branch: %q", det.Branch),
		`base_ref: ""`, fmt.Sprintf(`base_ref: %q`, det.BaseSHA),
		"extension_root: fork/", fmt.Sprintf("extension_root: %q", er),
		"    - fork/\n", fmt.Sprintf("    - %q\n", er),
		"fork/features/", er+"features/",
		"fork/tests/", er+"tests/",
		"upstream/main", det.Remote+"/"+det.Branch,
		"`fork/`", "`"+er+"`",
	)
}

const cursorBody = "---\n" +
	"description: Fork 非侵入式开发约束（引用根目录 AGENTS.md）\n" +
	"alwaysApply: true\n" +
	"---\n\n" +
	"本仓库为长期维护的 Fork，请严格遵循根目录 `AGENTS.md` 中的 L0–L5 侵入等级模型与 `FRK` 约束规则。\n"

func checkWritePath(repo, dst string) error {
	for part := dst; part != repo; part = filepath.Dir(part) {
		info, err := os.Lstat(part)
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("拒绝通过符号链接写入 %s", part)
		}
		if err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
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
	force := fsFlags.Bool("force", false, "覆盖同名模板和技能，保留已有清单、台账与门禁")
	noCommit := fsFlags.Bool("no-commit", false, "跳过初始化后的自动 Git 提交")
	updateSkills := fsFlags.Bool("update-skills", false, "仅刷新内置技能文件，保留其他项目文件")

	ordered := reorderArgs(args, map[string]bool{"upstream": true, "extension-root": true})
	if err := fsFlags.Parse(ordered); err != nil {
		return 2
	}

	if fsFlags.NArg() > 1 || (*updateSkills && *minimal) {
		fmt.Fprintln(stderr, "init 只接受一个目标目录，--update-skills 与 --minimal 不能同时使用")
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

	pf, err := checkAutoCommitPreflight(repo, *noCommit || *updateSkills, *dryRun)
	if err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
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

	if !manifest.ValidRoot(er) || strings.ContainsAny(det.Remote+det.Branch, "\r\n\t") || det.Remote == "" || det.Branch == "" {
		fmt.Fprintln(stderr, "上游参数或仓库内隔离目录无效")
		return 2
	}
	replacer := templateValues(det, er)

	var created []string
	var updated []string
	var skipped []string
	var touchedPaths []string
	managedSet := map[string]bool{}
	markerSet := map[string]bool{}
	fileHashes := map[string]string{}

	writeManagedFile := func(dst string, rel, body string) error {
		if err := checkWritePath(repo, dst); err != nil {
			return err
		}
		existed := existsAny(dst)
		existing := ""
		if existed {
			raw, err := os.ReadFile(dst)
			if err != nil {
				return err
			}
			existing = string(raw)
		}
		next, status, err := upsertMarkerBlock(existing, body, existed, *force)
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		markerSet[rel] = true
		switch status {
		case markerSkipped:
			skipped = append(skipped, rel+"（已含 Forker 标记区块）")
			return nil
		case markerCreated:
			created = append(created, rel)
		case markerAppended:
			updated = append(updated, rel+"（已追加 Forker 标记区块，保留原有内容）")
		case markerUpdated:
			updated = append(updated, rel+"（已更新 Forker 标记区块，保留原有内容）")
		}
		touchedPaths = append(touchedPaths, rel)
		if !*dryRun {
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(dst, []byte(next), 0o644); err != nil {
				return err
			}
		}
		return nil
	}

	writeBytes := func(dstRel string, data []byte) error {
		dst := filepath.Join(repo, filepath.FromSlash(dstRel))
		state := isStateFile(dstRel)
		if err := checkWritePath(repo, dst); err != nil {
			return err
		}
		existed := existsAny(dst)
		if state && dstRel != ".fork/ledger.yaml" {
			for _, ext := range []string{".yml", ".json"} {
				alt := strings.TrimSuffix(dst, ".yaml") + ext
				if existsAny(alt) {
					skipped = append(skipped, dstRel+"（已有 "+filepath.Base(alt)+"）")
					return nil
				}
			}
		}
		if !state {
			managedSet[dstRel] = true
		}
		if existed && (state || (!*force && !*updateSkills)) {
			skipped = append(skipped, dstRel)
			if !state {
				if existingHash, hErr := fileSHA256Tag(dst); hErr == nil {
					fileHashes[dstRel] = existingHash
				}
			}
			return nil
		}
		touchedPaths = append(touchedPaths, dstRel)
		if !state {
			fileHashes[dstRel] = sha256Tag(data)
		}
		if !*dryRun {
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(dst, data, 0o644); err != nil {
				return err
			}
		}
		if existed {
			updated = append(updated, dstRel)
		} else {
			created = append(created, dstRel)
		}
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

	writeEmbeddedManaged := func(srcPath, dstAbs, dstRel string, patch bool) error {
		raw, err := fs.ReadFile(forker.Assets, srcPath)
		if err != nil {
			return fmt.Errorf("缺少内置模板 %s: %w", srcPath, err)
		}
		body := string(raw)
		if patch {
			body = replacer.Replace(body)
		}
		return writeManagedFile(dstAbs, dstRel, body)
	}

	installSkills := func(dstRootRel string) error {
		names, err := listEmbeddedSkills()
		if err != nil {
			return err
		}
		for _, name := range names {
			srcRoot := "skills/" + name
			err := fs.WalkDir(forker.Assets, srcRoot, func(path string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if d.IsDir() {
					return nil
				}
				return writeEmbedded(path, dstRootRel+"/"+strings.TrimPrefix(path, "skills/"), false)
			})
			if err != nil {
				return err
			}
		}
		return nil
	}

	agentsAbs, agentsRel := resolveAgentsFilePath(repo)
	steps := []func() error{
		func() error { return writeEmbeddedManaged("templates/AGENTS.fork.md", agentsAbs, agentsRel, true) },
		func() error { return writeEmbedded("templates/.fork/manifest.yaml", ".fork/manifest.yaml", true) },
		func() error { return writeEmbedded("templates/.fork/ledger.yaml", ".fork/ledger.yaml", true) },
		func() error { return writeEmbedded("templates/.fork/gates.yaml", ".fork/gates.yaml", true) },
		func() error {
			return writeEmbedded(
				"templates/.fork/contracts/feature-contract.template.md",
				".fork/contracts/feature-contract.template.md",
				false,
			)
		},
	}
	steps = append(steps, func() error {
		files, err := fs.Glob(forker.Assets, "templates/reviews/*.template.md")
		if err != nil {
			return err
		}
		for _, name := range files {
			if err := writeEmbedded(name, ".fork/reviews/"+filepath.Base(name), false); err != nil {
				return err
			}
		}
		return nil
	})
	if *updateSkills {
		steps = nil
	}
	if !*minimal {
		steps = append(steps, func() error { return installSkills(".agents/skills") })
	}
	if *withClaude || *allAgents {
		claudeAbs := filepath.Join(repo, "CLAUDE.md")
		if !*updateSkills {
			steps = append(steps, func() error { return writeManagedFile(claudeAbs, "CLAUDE.md", "@"+agentsRel) })
		}
		if !*minimal {
			steps = append(steps, func() error { return installSkills(".claude/skills") })
		}
	}
	if !*updateSkills && (*withCursor || *allAgents) {
		steps = append(steps, func() error { return writeBytes(".cursor/rules/forker.mdc", []byte(cursorBody)) })
	}

	for _, step := range steps {
		if err := step(); err != nil {
			fmt.Fprintf(stderr, "错误: %v\n", err)
			return 1
		}
	}

	var commitSHA string
	if !*updateSkills {
		verAbs := filepath.Join(repo, filepath.FromSlash(VersionFileRel))
		verExisted := existsAny(verAbs)
		if len(created) > 0 || len(updated) > 0 || !verExisted || *force {
			if err := checkWritePath(repo, verAbs); err != nil {
				fmt.Fprintf(stderr, "错误: %v\n", err)
				return 1
			}
			managedList := make([]string, 0, len(managedSet))
			for k := range managedSet {
				managedList = append(managedList, k)
			}
			markerList := make([]string, 0, len(markerSet))
			for k := range markerSet {
				markerList = append(markerList, k)
			}
			rec := InstallRecord{
				SchemaVersion:  versionSchema,
				ForkerVersion:  Version,
				UpstreamRemote: det.Remote,
				UpstreamBranch: det.Branch,
				ExtensionRoot:  er,
				Claude:         *withClaude || *allAgents,
				Cursor:         *withCursor || *allAgents,
				Minimal:        *minimal,
				ManagedFiles:   managedList,
				MarkerFiles:    markerList,
				Files:          fileHashes,
			}
			verBytes, err := marshalInstallRecord(rec)
			if err != nil {
				fmt.Fprintf(stderr, "错误: %v\n", err)
				return 1
			}
			if !*dryRun {
				if err := os.MkdirAll(filepath.Dir(verAbs), 0o755); err != nil {
					fmt.Fprintf(stderr, "错误: %v\n", err)
					return 1
				}
				if err := os.WriteFile(verAbs, verBytes, 0o644); err != nil {
					fmt.Fprintf(stderr, "错误: %v\n", err)
					return 1
				}
			}
			if verExisted {
				updated = append(updated, VersionFileRel)
			} else {
				created = append(created, VersionFileRel)
			}
			touchedPaths = append(touchedPaths, VersionFileRel)
		}

		if pf.canCommit && len(touchedPaths) > 0 {
			msg := fmt.Sprintf("chore(forker): init %s\n\nForker-Action: init\nForker-Version: %s\n", Version, Version)
			sha, err := stageAndCommitPaths(repo, touchedPaths, msg)
			if err != nil {
				fmt.Fprintf(stderr, "错误: %v\n", err)
				return 1
			}
			commitSHA = sha
		}
	}

	header := "已完成初始化"
	if *dryRun {
		header = "[DRY-RUN] 计划初始化"
	}
	fmt.Fprintf(stdout, "%s: %s\n", header, repo)
	if !*updateSkills {
		fmt.Fprintf(stdout, "版本记录: %s (%s)\n", VersionFileRel, Version)
		if det.Detected {
			fmt.Fprintf(stdout, "探测到上游 %s/%s，共同祖先 %s（未验收）\n", det.Remote, det.Branch, det.BaseSHA)
		} else {
			fmt.Fprintf(stdout, "上游配置: %s/%s（未检测到 upstream remote 或没有唯一共同祖先，请检查 remote、分支与 fetch 历史）\n", det.Remote, det.Branch)
		}
		fmt.Fprintf(stdout, "隔离目录约定: %s\n", er)
		if commitSHA != "" {
			fmt.Fprintf(stdout, "已自动提交: %s\n", commitSHA)
		} else if pf.warnMsg != "" {
			fmt.Fprintf(stdout, "提示: %s\n", pf.warnMsg)
		}
	}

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
	if len(updated) > 0 {
		if *dryRun {
			fmt.Fprintln(stdout, "\n将更新:")
		} else {
			fmt.Fprintln(stdout, "\n已更新:")
		}
		for _, u := range updated {
			fmt.Fprintf(stdout, "  ~ %s\n", u)
		}
	}
	if len(skipped) > 0 {
		fmt.Fprintln(stdout, "\n已跳过（保留已有文件，请核对项目配置及 AGENTS.md 路由）:")
		for _, s := range skipped {
			fmt.Fprintf(stdout, "  = %s\n", s)
		}
	}
	return 0
}

func cmdUpgrade(args []string, stdout, stderr io.Writer) int {
	fsFlags := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	fsFlags.SetOutput(stderr)
	upstream := fsFlags.String("upstream", "", "覆盖上游基准（默认沿用 .fork/version.json）")
	extRoot := fsFlags.String("extension-root", "", "覆盖隔离目录约定（默认沿用 .fork/version.json）")
	withClaude := fsFlags.Bool("claude", false, "启用/保留 CLAUDE.md 与 .claude/skills/")
	withCursor := fsFlags.Bool("cursor", false, "启用/保留 .cursor/rules/forker.mdc")
	allAgents := fsFlags.Bool("all-agents", false, "同时启用 Claude Code 与 Cursor 适配文件")
	minimal := fsFlags.Bool("minimal", false, "升级为精简模式（移除已安装 skills/，仅保留规则与 .fork/）")
	dryRun := fsFlags.Bool("dry-run", false, "预览将删除与重写的文件，不实际落盘")
	force := fsFlags.Bool("force", false, "同版本强制重装，并覆盖已被本地修改的托管工作流文件")
	noCommit := fsFlags.Bool("no-commit", false, "跳过升级后的自动 Git 提交")

	valueFlags := map[string]bool{"upstream": true, "extension-root": true}
	if err := fsFlags.Parse(reorderArgs(args, valueFlags)); err != nil {
		return 2
	}
	if fsFlags.NArg() > 1 {
		fmt.Fprintln(stderr, "upgrade 只接受一个目标目录")
		return 2
	}
	explicitFlags := map[string]bool{}
	fsFlags.Visit(func(f *flag.Flag) { explicitFlags[f.Name] = true })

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

	oldRec, err := loadInstallRecord(repo)
	if err != nil {
		fmt.Fprintf(stderr, "错误: 未找到有效的 %s（%v）。若项目是在版本记录功能之前初始化的，请先运行 `forker init --force` 建立版本基线。\n", VersionFileRel, err)
		return 1
	}

	if oldRec.ForkerVersion == Version && !*force {
		fmt.Fprintf(stdout, "当前已是最新版本 %s（如需强制重装或刷新选项，请传 --force）。\n", Version)
		return 0
	}

	pf, err := checkAutoCommitPreflight(repo, *noCommit, *dryRun)
	if err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
		return 1
	}

	// Inherit previous install options unless explicitly overridden.
	useClaude := oldRec.Claude
	if explicitFlags["claude"] || explicitFlags["all-agents"] {
		useClaude = *withClaude || *allAgents
	}
	useCursor := oldRec.Cursor
	if explicitFlags["cursor"] || explicitFlags["all-agents"] {
		useCursor = *withCursor || *allAgents
	}
	useMinimal := oldRec.Minimal
	if explicitFlags["minimal"] {
		useMinimal = *minimal
	}
	er := oldRec.ExtensionRoot
	if er == "" {
		er = "fork/"
	}
	if explicitFlags["extension-root"] {
		er = strings.TrimSpace(*extRoot)
	}
	if !strings.HasSuffix(er, "/") {
		er += "/"
	}
	upstreamSpec := oldRec.UpstreamRemote + "/" + oldRec.UpstreamBranch
	if explicitFlags["upstream"] {
		upstreamSpec = *upstream
	}
	det := gitutil.DetectUpstream(repo, upstreamSpec)
	if !manifest.ValidRoot(er) || strings.ContainsAny(det.Remote+det.Branch, "\r\n\t") || det.Remote == "" || det.Branch == "" {
		fmt.Fprintln(stderr, "上游参数或仓库内隔离目录无效")
		return 2
	}

	// Look up the previous install commit and collect every old managed workflow file.
	oldCommitSHA, commitFiles, foundCommit := findInstallCommit(repo, oldRec.ForkerVersion)
	oldManagedSet := map[string]bool{}
	for _, f := range oldRec.ManagedFiles {
		n := gitutil.NormalizePath(f)
		if n != "" && !isStateFile(n) && !isMarkerFile(n) {
			oldManagedSet[n] = true
		}
	}
	for f := range oldRec.Files {
		n := gitutil.NormalizePath(f)
		if n != "" && !isStateFile(n) && !isMarkerFile(n) {
			oldManagedSet[n] = true
		}
	}
	for _, f := range commitFiles {
		if isManagedWorkflowPath(f) {
			oldManagedSet[f] = true
		}
	}
	oldManaged := make([]string, 0, len(oldManagedSet))
	for f := range oldManagedSet {
		oldManaged = append(oldManaged, f)
	}
	sort.Strings(oldManaged)

	// Preflight 1: ensure no old managed file was locally modified (unless --force) or symlinked.
	var modified []string
	for _, rel := range oldManaged {
		abs := filepath.Join(repo, filepath.FromSlash(rel))
		if !existsAny(abs) {
			continue
		}
		if err := checkWritePath(repo, abs); err != nil {
			fmt.Fprintf(stderr, "错误: %v\n", err)
			return 1
		}
		if wantHash, ok := oldRec.Files[rel]; ok && !*force {
			gotHash, err := fileSHA256Tag(abs)
			if err != nil {
				fmt.Fprintf(stderr, "错误: 读取 %s 失败: %v\n", rel, err)
				return 1
			}
			if gotHash != wantHash {
				modified = append(modified, rel)
			}
		}
	}
	if len(modified) > 0 {
		fmt.Fprintf(stderr, "错误: 以下托管工作流文件在本地被修改，已中止升级以避免覆盖:\n")
		for _, m := range modified {
			fmt.Fprintf(stderr, "  ! %s\n", m)
		}
		fmt.Fprintln(stderr, "请先备份/迁移自定义修改，或传 --force 强制覆盖。")
		return 1
	}

	// Preflight 2: ensure marker files have valid markers before modifying anything.
	agentsAbs, agentsRel := resolveAgentsFilePath(repo)
	replacer := templateValues(det, er)
	agentsTpl, err := fs.ReadFile(forker.Assets, "templates/AGENTS.fork.md")
	if err != nil {
		fmt.Fprintf(stderr, "错误: 缺少内置模板 templates/AGENTS.fork.md: %v\n", err)
		return 1
	}
	agentsBody := replacer.Replace(string(agentsTpl))
	type markerPlan struct {
		abs     string
		rel     string
		next    string
		status  markerOpStatus
		existed bool
	}
	var markerPlans []markerPlan
	planMarker := func(abs, rel, body string) error {
		if err := checkWritePath(repo, abs); err != nil {
			return err
		}
		existed := existsAny(abs)
		existing := ""
		if existed {
			raw, err := os.ReadFile(abs)
			if err != nil {
				return err
			}
			existing = string(raw)
		}
		next, st, err := upsertMarkerBlock(existing, body, existed, true)
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		markerPlans = append(markerPlans, markerPlan{abs: abs, rel: rel, next: next, status: st, existed: existed})
		return nil
	}
	if err := planMarker(agentsAbs, agentsRel, agentsBody); err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
		return 1
	}
	if useClaude {
		claudeAbs := filepath.Join(repo, "CLAUDE.md")
		if err := planMarker(claudeAbs, "CLAUDE.md", "@"+agentsRel); err != nil {
			fmt.Fprintf(stderr, "错误: %v\n", err)
			return 1
		}
	}

	// Prepare the full new managed file map before touching disk.
	newManaged := map[string][]byte{}
	addNewEmbedded := func(srcPath, dstRel string) error {
		raw, err := fs.ReadFile(forker.Assets, srcPath)
		if err != nil {
			return fmt.Errorf("缺少内置模板 %s: %w", srcPath, err)
		}
		dstAbs := filepath.Join(repo, filepath.FromSlash(dstRel))
		if err := checkWritePath(repo, dstAbs); err != nil {
			return err
		}
		newManaged[gitutil.NormalizePath(dstRel)] = raw
		return nil
	}
	if err := addNewEmbedded("templates/.fork/contracts/feature-contract.template.md", ".fork/contracts/feature-contract.template.md"); err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
		return 1
	}
	reviewFiles, err := fs.Glob(forker.Assets, "templates/reviews/*.template.md")
	if err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
		return 1
	}
	for _, rf := range reviewFiles {
		if err := addNewEmbedded(rf, ".fork/reviews/"+filepath.Base(rf)); err != nil {
			fmt.Fprintf(stderr, "错误: %v\n", err)
			return 1
		}
	}
	if !useMinimal {
		skillNames, err := listEmbeddedSkills()
		if err != nil {
			fmt.Fprintf(stderr, "错误: %v\n", err)
			return 1
		}
		skillRoots := []string{".agents/skills"}
		if useClaude {
			skillRoots = append(skillRoots, ".claude/skills")
		}
		for _, root := range skillRoots {
			for _, name := range skillNames {
				srcRoot := "skills/" + name
				err := fs.WalkDir(forker.Assets, srcRoot, func(p string, d fs.DirEntry, walkErr error) error {
					if walkErr != nil {
						return walkErr
					}
					if d.IsDir() {
						return nil
					}
					return addNewEmbedded(p, root+"/"+strings.TrimPrefix(p, "skills/"))
				})
				if err != nil {
					fmt.Fprintf(stderr, "错误: %v\n", err)
					return 1
				}
			}
		}
	}
	if useCursor {
		cursorAbs := filepath.Join(repo, ".cursor", "rules", "forker.mdc")
		if err := checkWritePath(repo, cursorAbs); err != nil {
			fmt.Fprintf(stderr, "错误: %v\n", err)
			return 1
		}
		newManaged[".cursor/rules/forker.mdc"] = []byte(cursorBody)
	}

	// Execute deletion of all old managed workflow files first, then install the new version.
	var removed []string
	var written []string
	var touched []string
	stopDirs := map[string]bool{".fork": true}

	for _, rel := range oldManaged {
		abs := filepath.Join(repo, filepath.FromSlash(rel))
		if !existsAny(abs) {
			continue
		}
		if !*dryRun {
			if err := os.Remove(abs); err != nil {
				fmt.Fprintf(stderr, "错误: 删除旧文件 %s 失败: %v\n", rel, err)
				return 1
			}
			pruneEmptyAncestors(repo, rel, stopDirs)
		}
		touched = append(touched, rel)
		if _, stillWanted := newManaged[rel]; !stillWanted {
			removed = append(removed, rel)
		}
	}

	newManagedPaths := make([]string, 0, len(newManaged))
	for rel := range newManaged {
		newManagedPaths = append(newManagedPaths, rel)
	}
	sort.Strings(newManagedPaths)
	newHashes := make(map[string]string, len(newManagedPaths))
	for _, rel := range newManagedPaths {
		data := newManaged[rel]
		newHashes[rel] = sha256Tag(data)
		if !*dryRun {
			abs := filepath.Join(repo, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
				fmt.Fprintf(stderr, "错误: %v\n", err)
				return 1
			}
			if err := os.WriteFile(abs, data, 0o644); err != nil {
				fmt.Fprintf(stderr, "错误: 写入 %s 失败: %v\n", rel, err)
				return 1
			}
		}
		written = append(written, rel)
		touched = append(touched, rel)
	}

	newMarkerList := make([]string, 0, len(markerPlans))
	for _, mp := range markerPlans {
		newMarkerList = append(newMarkerList, mp.rel)
		if !*dryRun {
			if err := os.MkdirAll(filepath.Dir(mp.abs), 0o755); err != nil {
				fmt.Fprintf(stderr, "错误: %v\n", err)
				return 1
			}
			if err := os.WriteFile(mp.abs, []byte(mp.next), 0o644); err != nil {
				fmt.Fprintf(stderr, "错误: 写入 %s 失败: %v\n", mp.rel, err)
				return 1
			}
		}
		written = append(written, mp.rel+"（已更新标记区块）")
		touched = append(touched, mp.rel)
	}

	newRec := InstallRecord{
		SchemaVersion:  versionSchema,
		ForkerVersion:  Version,
		UpstreamRemote: det.Remote,
		UpstreamBranch: det.Branch,
		ExtensionRoot:  er,
		Claude:         useClaude,
		Cursor:         useCursor,
		Minimal:        useMinimal,
		ManagedFiles:   newManagedPaths,
		MarkerFiles:    newMarkerList,
		Files:          newHashes,
	}
	verBytes, err := marshalInstallRecord(newRec)
	if err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
		return 1
	}
	if !*dryRun {
		verAbs := filepath.Join(repo, filepath.FromSlash(VersionFileRel))
		if err := os.WriteFile(verAbs, verBytes, 0o644); err != nil {
			fmt.Fprintf(stderr, "错误: 写入 %s 失败: %v\n", VersionFileRel, err)
			return 1
		}
	}
	touched = append(touched, VersionFileRel)

	var newCommitSHA string
	if pf.canCommit {
		msg := fmt.Sprintf(
			"chore(forker): upgrade %s -> %s\n\nForker-Action: upgrade\nForker-From: %s\nForker-Version: %s\n",
			oldRec.ForkerVersion, Version, oldRec.ForkerVersion, Version,
		)
		sha, err := stageAndCommitPaths(repo, touched, msg)
		if err != nil {
			fmt.Fprintf(stderr, "错误: %v\n", err)
			return 1
		}
		newCommitSHA = sha
	}

	header := "已完成升级"
	if *dryRun {
		header = "[DRY-RUN] 计划升级"
	}
	fmt.Fprintf(stdout, "%s: %s -> %s (%s)\n", header, oldRec.ForkerVersion, Version, repo)
	if foundCommit {
		fmt.Fprintf(stdout, "旧版本提交: %s\n", shortSHA(oldCommitSHA))
	} else {
		fmt.Fprintf(stdout, "旧版本提交: 未在 Git 历史中定位到对应提交，已按 %s 清单执行清理\n", VersionFileRel)
	}
	if newCommitSHA != "" {
		fmt.Fprintf(stdout, "已自动提交: %s\n", newCommitSHA)
	} else if pf.warnMsg != "" {
		fmt.Fprintf(stdout, "提示: %s\n", pf.warnMsg)
	}
	fmt.Fprintf(stdout, "清理旧文件: %d | 写入/更新: %d | 保留状态文件: .fork/manifest.yaml, .fork/ledger.yaml, .fork/gates.yaml\n", len(removed), len(written))
	if len(removed) > 0 {
		fmt.Fprintln(stdout, "\n已移除的旧版工作流文件:")
		for _, r := range removed {
			fmt.Fprintf(stdout, "  - %s\n", r)
		}
	}
	return 0
}

func cmdRemove(args []string, stdout, stderr io.Writer) int {
	fsFlags := flag.NewFlagSet("remove", flag.ContinueOnError)
	fsFlags.SetOutput(stderr)
	purge := fsFlags.Bool("purge", false, "连同包含定制记录的 .fork/ 目录一并删除")
	keepState := fsFlags.Bool("keep-state", false, "始终保留 .fork/ 目录")
	dryRun := fsFlags.Bool("dry-run", false, "预览将删除或修改的内容，不实际落盘")

	ordered := reorderArgs(args, map[string]bool{})
	if err := fsFlags.Parse(ordered); err != nil {
		return 2
	}
	if *purge && *keepState {
		fmt.Fprintln(stderr, "错误: --purge 与 --keep-state 不能同时使用")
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

	var deleted []string
	var updated []string
	var preserved []string
	var warnings []string

	removeManagedFile := func(absPath, rel string) {
		if !existsAny(absPath) {
			return
		}
		if err := checkWritePath(repo, absPath); err != nil {
			preserved = append(preserved, rel+"（符号链接或不可读）")
			return
		}
		raw, err := os.ReadFile(absPath)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("读取失败 %s: %v", rel, err))
			return
		}
		next, status, err := removeMarkerBlock(string(raw))
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: %v", rel, err))
			preserved = append(preserved, rel+"（标记异常，未修改）")
			return
		}
		switch status {
		case markerAbsent:
			return
		case markerDeleted:
			if !*dryRun {
				if err := os.Remove(absPath); err != nil {
					warnings = append(warnings, fmt.Sprintf("删除失败 %s: %v", rel, err))
					return
				}
			}
			deleted = append(deleted, rel)
		case markerRemoved:
			if !*dryRun {
				if err := os.WriteFile(absPath, []byte(next), 0o644); err != nil {
					warnings = append(warnings, fmt.Sprintf("写入失败 %s: %v", rel, err))
					return
				}
			}
			updated = append(updated, rel+"（已移除 Forker 标记区块，保留原有内容）")
		}
	}

	pruneIfEmpty := func(dirRel string) {
		dirAbs := filepath.Join(repo, filepath.FromSlash(dirRel))
		if !existsAny(dirAbs) {
			return
		}
		if *dryRun {
			return
		}
		entries, err := os.ReadDir(dirAbs)
		if err == nil && len(entries) == 0 {
			if os.Remove(dirAbs) == nil {
				deleted = append(deleted, dirRel+"/")
			}
		}
	}

	// 1. Remove managed marker blocks in AGENTS.md (or agents.md) and CLAUDE.md
	agentsAbs, agentsRel := resolveAgentsFilePath(repo)
	removeManagedFile(agentsAbs, agentsRel)
	removeManagedFile(filepath.Join(repo, "CLAUDE.md"), "CLAUDE.md")

	// 2. Remove Cursor rule created by Forker
	cursorRule := filepath.Join(repo, ".cursor", "rules", "forker.mdc")
	if existsAny(cursorRule) && !sameFile(repo, cursorRule, []byte(cursorBody)) {
		preserved = append(preserved, ".cursor/rules/forker.mdc（内容有差异）")
	} else if existsAny(cursorRule) {
		if !*dryRun {
			if err := os.Remove(cursorRule); err != nil {
				warnings = append(warnings, fmt.Sprintf("删除失败 .cursor/rules/forker.mdc: %v", err))
			} else {
				deleted = append(deleted, ".cursor/rules/forker.mdc")
			}
		} else {
			deleted = append(deleted, ".cursor/rules/forker.mdc")
		}
		pruneIfEmpty(".cursor/rules")
		pruneIfEmpty(".cursor")
	}

	// 3. Remove only Forker-bundled skills from .agents/skills and .claude/skills
	skillNames, err := listEmbeddedSkills()
	if err != nil {
		fmt.Fprintf(stderr, "错误: %v\n", err)
		return 1
	}
	for _, rootPair := range [][2]string{
		{".agents/skills", ".agents"},
		{".claude/skills", ".claude"},
	} {
		skillsRootRel, parentRel := rootPair[0], rootPair[1]
		removedAny := false
		for _, name := range skillNames {
			rel := skillsRootRel + "/" + name
			abs := filepath.Join(repo, filepath.FromSlash(rel))
			if !existsAny(abs) {
				continue
			}
			entry := filepath.Join(abs, "SKILL.md")
			bundled, err := fs.ReadFile(forker.Assets, "skills/"+name+"/SKILL.md")
			if err != nil || !sameFile(repo, entry, bundled) {
				preserved = append(preserved, rel+"（技能内容有差异）")
				continue
			}
			if !*dryRun {
				if err := os.Remove(entry); err != nil {
					warnings = append(warnings, fmt.Sprintf("删除失败 %s: %v", rel, err))
					continue
				}
			}
			removedAny = true
			deleted = append(deleted, rel+"/SKILL.md")
			pruneIfEmpty(rel)
		}
		if removedAny {
			pruneIfEmpty(skillsRootRel)
			pruneIfEmpty(parentRel)
		}
	}

	// Also remove any previously tracked managed files (e.g. renamed/removed skills from older versions).
	if oldRec, err := loadInstallRecord(repo); err == nil {
		stopDirs := map[string]bool{".fork": true}
		for _, rel := range oldRec.ManagedFiles {
			n := gitutil.NormalizePath(rel)
			if isStateFile(n) || isMarkerFile(n) || strings.HasPrefix(n, ".fork/") {
				continue
			}
			abs := filepath.Join(repo, filepath.FromSlash(n))
			if !existsAny(abs) {
				continue
			}
			wantHash, ok := oldRec.Files[n]
			if !ok {
				continue
			}
			gotHash, err := fileSHA256Tag(abs)
			if err != nil || gotHash != wantHash || checkWritePath(repo, abs) != nil {
				preserved = append(preserved, n+"（内容有差异）")
				continue
			}
			if !*dryRun {
				if err := os.Remove(abs); err != nil {
					warnings = append(warnings, fmt.Sprintf("删除失败 %s: %v", n, err))
					continue
				}
				pruneEmptyAncestors(repo, n, stopDirs)
			}
			deleted = append(deleted, n)
		}
	}

	// 4. Handle .fork/ governance state safely
	forkDir := filepath.Join(repo, ".fork")
	if existsAny(forkDir) {
		switch {
		case *keepState:
			preserved = append(preserved, ".fork/（已指定 --keep-state）")
		case *purge:
			if !*dryRun {
				if err := os.RemoveAll(forkDir); err != nil {
					warnings = append(warnings, fmt.Sprintf("删除失败 .fork/: %v", err))
				} else {
					deleted = append(deleted, ".fork/")
				}
			} else {
				deleted = append(deleted, ".fork/")
			}
		default:
			userData, reason := detectForkUserData(forkDir)
			if userData {
				preserved = append(preserved, fmt.Sprintf(".fork/（%s；传 --purge 可一并删除）", reason))
			} else {
				if !*dryRun {
					if err := os.RemoveAll(forkDir); err != nil {
						warnings = append(warnings, fmt.Sprintf("删除失败 .fork/: %v", err))
					} else {
						deleted = append(deleted, ".fork/")
					}
				} else {
					deleted = append(deleted, ".fork/")
				}
			}
		}
	}

	header := "已完成移除"
	if *dryRun {
		header = "[DRY-RUN] 计划移除"
	}
	fmt.Fprintf(stdout, "%s: %s\n", header, repo)
	if len(deleted) == 0 && len(updated) == 0 && len(preserved) == 0 && len(warnings) == 0 {
		fmt.Fprintln(stdout, "未发现 Forker 安装的内容。")
		return 0
	}
	if len(deleted) > 0 {
		if *dryRun {
			fmt.Fprintln(stdout, "\n将删除:")
		} else {
			fmt.Fprintln(stdout, "\n已删除:")
		}
		for _, d := range deleted {
			fmt.Fprintf(stdout, "  - %s\n", d)
		}
	}
	if len(updated) > 0 {
		if *dryRun {
			fmt.Fprintln(stdout, "\n将更新:")
		} else {
			fmt.Fprintln(stdout, "\n已更新:")
		}
		for _, u := range updated {
			fmt.Fprintf(stdout, "  ~ %s\n", u)
		}
	}
	if len(preserved) > 0 {
		fmt.Fprintln(stdout, "\n已保留:")
		for _, p := range preserved {
			fmt.Fprintf(stdout, "  = %s\n", p)
		}
	}
	for _, w := range warnings {
		fmt.Fprintf(stderr, "  [WARN] %s\n", w)
	}
	if len(warnings) > 0 {
		return 1
	}
	return 0
}

func sameFile(repo, path string, want []byte) bool {
	if checkWritePath(repo, path) != nil {
		return false
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	got, err := os.ReadFile(path)
	return err == nil && string(got) == string(want)
}

// Default removal is conservative: keep any state that cannot be recreated
// byte for byte, including local gate settings, comments and older templates.
func detectForkUserData(forkDir string) (bool, string) {
	repo := filepath.Dir(forkDir)
	extRoot := "fork/"
	var verRec *InstallRecord
	if rec, err := loadInstallRecord(repo); err == nil {
		verRec = rec
		if manifest.ValidRoot(rec.ExtensionRoot) {
			extRoot = rec.ExtensionRoot
		}
	}
	// Prefer manifest.yaml's own extension_root because `init --force` preserves existing state files.
	if mPath, err := manifest.FindManifest(repo, ""); err == nil {
		if data, err := manifest.LoadStructured(mPath); err == nil {
			if fc, ok := data["fork"].(map[string]any); ok {
				if r := manifest.AsString(fc["extension_root"]); manifest.ValidRoot(r) {
					extRoot = r
				}
			}
		}
	}
	values := templateValues(gitutil.DetectUpstream(repo, ""), extRoot)
	err := filepath.WalkDir(forkDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(repo, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() && (rel == ".fork" || rel == ".fork/contracts" || rel == ".fork/reviews") {
			return nil
		}
		if rel == VersionFileRel && verRec != nil {
			return nil
		}
		src := "templates/" + rel
		if strings.HasPrefix(rel, ".fork/reviews/") {
			src = "templates/" + strings.TrimPrefix(rel, ".fork/")
		}
		raw, err := fs.ReadFile(forker.Assets, src)
		if err != nil || !sameFile(repo, path, []byte(values.Replace(string(raw)))) {
			return fmt.Errorf("%s 与当前默认模板不同", rel)
		}
		return nil
	})
	if err != nil {
		return true, err.Error()
	}
	return false, ""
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
		fmt.Fprintf(stderr, "错误: 请指定 Git 工作树根目录: %s\n", repo)
		return 1
	}

	mPath, _ := manifest.FindManifest(repo, *manifestFlag)
	var data map[string]any
	if mPath != "" {
		data, err = manifest.LoadStructured(mPath)
		if err != nil {
			if *asJSON {
				writeJSON(stdout, guard.DeltaReport{ManifestPath: mPath, Error: err.Error()})
				return 1
			}
			fmt.Fprintf(stderr, "错误: %v\n", err)
			return 1
		}
	}
	policy, policyErr := manifest.LoadPolicy(repo)
	var report guard.DeltaReport
	if policyErr != nil {
		report.Error = policyErr.Error()
	} else {
		report = guard.ComputeDelta(repo, *baseFlag, data, mPath, policy)
	}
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
	planFile := fsFlags.String("sync-plan", "", "对照同步前 sync-plan --json 文件验收本轮结果")
	asJSON := fsFlags.Bool("json", false, "输出 JSON")
	valueFlags := map[string]bool{
		"repo": true, "base": true, "manifest": true,
		"max-upstream-lines": true, "max-bulk-files": true, "sync-plan": true,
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
		fmt.Fprintf(stderr, "错误: 请指定 Git 工作树根目录: %s\n", repo)
		return 1
	}

	mPath, _ := manifest.FindManifest(repo, *manifestFlag)
	var data map[string]any
	var mErr error
	if mPath != "" {
		data, mErr = manifest.LoadStructured(mPath)
	}
	policy, policyErr := manifest.LoadPolicy(repo)
	if mErr == nil {
		mErr = policyErr
	}
	if *maxLines >= 0 {
		policy.WarnUpstreamFileChangedLines = *maxLines
	}
	if *maxBulk >= 0 {
		policy.WarnBulkModifiedFiles = *maxBulk
	}
	report := guard.CheckDiff(repo, *baseFlag, data, mPath, mErr, policy, *strict, *planFile)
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
		fmt.Fprintf(stderr, "错误: 请指定 Git 工作树根目录: %s\n", repo)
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
			mNote = strings.Join(append(vr.Errors, vr.Warnings...), " / ")
			mValid = &v
		}
	}

	policy, policyErr := manifest.LoadPolicy(repo)
	var delta guard.DeltaReport
	if policyErr != nil {
		delta.Error = policyErr.Error()
	} else {
		delta = guard.ComputeDelta(repo, *baseFlag, data, mPath, policy)
	}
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
		if mNote != "" {
			fmt.Fprintln(stdout, mNote)
		}
	}
	if delta.Error != "" {
		fmt.Fprintf(stdout, "上游对比: 不可用 (%s)\n", delta.Error)
		return 0
	}
	if delta.Ahead != nil && delta.Behind != nil {
		fmt.Fprintf(stdout, "上游引用: %s | 共同祖先 %s | ahead %d / behind %d\n",
			delta.BaseRef, shortSHA(delta.MergeBase), *delta.Ahead, *delta.Behind,
		)
	} else {
		fmt.Fprintf(stdout, "上游引用: %s | 共同祖先 %s\n", delta.BaseRef, shortSHA(delta.MergeBase))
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
