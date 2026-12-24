package cli

import (
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"forker/internal/gitutil"
	"forker/internal/guard"
	"forker/internal/manifest"
)

func cmdSyncPlan(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("sync-plan", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("repo", ".", "Git 工作树根目录")
	from := flags.String("from", "", "覆盖本次分析起点，不修改台账")
	target := flags.String("target", "", "跟踪分支、Tag 或提交，默认使用 manifest 中的上游分支")
	pick := flags.String("pick", "", "仅分析一个候选 cherry-pick 提交")
	jsonOut := flags.Bool("json", false, "输出 JSON")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || (*pick != "" && (*target != "" || *from != "")) {
		fmt.Fprintln(stderr, "用法: forker sync-plan [--target ref] [--from ref] 或 forker sync-plan --pick sha")
		return 2
	}
	fail := func(err error) int {
		if *jsonOut {
			writeJSON(stdout, guard.SyncPlan{Error: err.Error()})
		} else {
			fmt.Fprintln(stderr, err)
		}
		return 1
	}
	repo, err := filepath.Abs(*root)
	if err != nil {
		return fail(err)
	}
	if !gitutil.IsRepo(repo) {
		return fail(fmt.Errorf("请指定 Git 工作树根目录: %s", repo))
	}
	path, err := manifest.FindManifest(repo, "")
	if err != nil {
		return fail(err)
	}
	data, err := manifest.LoadStructured(path)
	if err != nil {
		return fail(err)
	}
	vr := manifest.Validate(data, repo, path)
	if !vr.Valid {
		return fail(fmt.Errorf("manifest 无效: %s", strings.Join(vr.Errors, " / ")))
	}
	plan, err := guard.PlanSync(repo, *from, *target, *pick, data)
	if err != nil {
		return fail(err)
	}
	plan.Warnings = append(plan.Warnings, vr.Warnings...)
	if *jsonOut {
		return writeJSON(stdout, plan)
	}
	fmt.Fprintf(stdout, "Fork HEAD %s\n上游区间 %s..%s（起点来源 %s）\n", plan.HeadSHA, plan.FromSHA, plan.TargetSHA, plan.Source)
	fmt.Fprintf(stdout, "目标已在 HEAD 历史中: %t | 上游差异 %d 个文件 | 优先复测 %d 个补丁\n", plan.TargetInHead, len(plan.Changes), len(plan.Impacts))
	for _, v := range plan.Impacts {
		fmt.Fprintf(stdout, "  - %s (%s, load_bearing=%t) %s\n", v.ID, v.Level, v.LoadBearing, strings.Join(v.Matches, ", "))
		for _, step := range v.Verification {
			fmt.Fprintf(stdout, "    待核验 %s\n", step)
		}
	}
	fmt.Fprintf(stdout, "全量能力对账与上游替代评估（%d 项）\n", len(plan.Features))
	for _, feature := range plan.Features {
		fmt.Fprintf(stdout, "  - %s %s", feature.ID, feature.Title)
		if feature.Candidate {
			fmt.Fprint(stdout, " [优先评估退出]")
		}
		if feature.Retirement != "" {
			fmt.Fprintf(stdout, "  %s", feature.Retirement)
		}
		fmt.Fprintln(stdout)
	}
	for _, file := range plan.Changes {
		for _, path := range []string{file.Path, file.OldPath} {
			if count := plan.ConflictHistory[path]; count > 0 {
				fmt.Fprintf(stdout, "  [冲突历史] %s 曾冲突 %d 次，本轮需评估能否移出上游文件。\n", path, count)
			}
		}
	}
	for _, w := range plan.Warnings {
		fmt.Fprintln(stdout, "  [WARN]", w)
	}
	fmt.Fprintln(stdout, "路径匹配仅供排序。请从用户入口核验全部能力和上游替代方案。未执行同步和测试。")
	return 0
}
