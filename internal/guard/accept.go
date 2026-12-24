package guard

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"

	"forker/internal/gitutil"
	"forker/internal/manifest"
)

// A clean merge can bypass every known seam. Escalate an advancing upstream
// base even when the static checks did not find a single matching path.
func unreviewedBase(repo, ref, base string, data map[string]any, ledger manifest.Ledger) string {
	tracked := manifest.BaseCandidates("", data)[0]
	if ref != tracked {
		// --base can point at a PR branch. Do not treat its commits as upstream.
		_, common, err := gitutil.ResolveBaseRef(repo, []string{tracked})
		if err != nil {
			return "未能核对配置的上游基线: " + err.Error()
		}
		base = common
	}
	verified := ledger.LastFull
	if verified == "" {
		cfg, _ := data["fork"].(map[string]any)
		seed := manifest.AsString(cfg["base_ref"])
		if seed == "" {
			if len(manifest.ActivePatches(data)) == 0 {
				return ""
			}
			return "缺少初始上游基线，无法确认定制功能是否已复测。"
		}
		sha, err := gitutil.Commit(repo, seed)
		if err != nil {
			return err.Error()
		}
		verified = sha
	}
	if base != verified {
		return "上游共同祖先与最近验收点或初始基线不一致，请复核入口、执行双向回归并用 --sync-plan 验收。"
	}
	return ""
}

func verifySync(repo, file string, data map[string]any, ledger manifest.Ledger, work gitutil.Worktree) error {
	raw, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var plan SyncPlan
	if err := json.Unmarshal(raw, &plan); err != nil {
		return fmt.Errorf("无法解析同步计划: %w", err)
	}
	if plan.Error != "" || plan.Features == nil || len(plan.DirtyFiles) > 0 {
		return fmt.Errorf("需要从干净工作树生成的完整 sync-plan --json（含 features），不能使用失败或旧格式的计划")
	}
	run := ledger.Latest
	if run == nil || !run.HasEvidence() {
		return fmt.Errorf("缺少已完成的同步记录、四类检查或能力对账")
	}
	if plan.HeadSHA != run.Before || plan.TargetSHA != run.Target || plan.FromSHA != run.From || (plan.Source == "pick_parent") != (run.Method == "cherry-pick") {
		return fmt.Errorf("同步前 HEAD、上游区间或回补方式与台账不一致，不能复用其他轮次的证据")
	}
	// Record the tested commit before committing the ledger. A later change
	// to the code, its tests or the manifest invalidates this acceptance.
	if _, _, code := gitutil.Run(repo, "merge-base", "--is-ancestor", run.After, "HEAD"); code != 0 {
		return fmt.Errorf("fork_after_sha 必须是当前候选提交或其祖先")
	}
	if run.Method == "cherry-pick" {
		if run.After == run.Before {
			return fmt.Errorf("单项回补需新的本地落点，不能复用同步前提交")
		}
		if _, _, code := gitutil.Run(repo, "merge-base", "--is-ancestor", run.Before, run.After); code != 0 {
			return fmt.Errorf("回补后的提交与原分支不一致")
		}
	} else {
		if _, _, code := gitutil.Run(repo, "merge-base", "--is-ancestor", run.Target, run.After); code != 0 {
			return fmt.Errorf("验收提交未包含本轮上游目标")
		}
	}
	if _, _, code := gitutil.Run(repo, "diff", "--quiet", "--no-ext-diff", run.After, "--", ".", ":(exclude).fork/ledger.yaml"); code != 0 {
		return fmt.Errorf("与已验证提交 fork_after_sha 相比存在非台账改动，请重新验证当前代码")
	}
	for _, path := range work.Dirty {
		if path != ".fork/ledger.yaml" {
			return fmt.Errorf("验收工作树存在非台账改动 %s", path)
		}
	}
	return reconcile(repo, plan.Features, run, data)
}

func reconcile(repo string, before []Feature, run *manifest.SyncRun, data map[string]any) error {
	current := map[string]map[string]any{}
	for _, p := range manifest.AllPatches(data) {
		current[manifest.AsString(p["id"])] = p
	}
	byID := map[string]manifest.FeatureReview{}
	for _, r := range run.Features {
		byID[r.ID] = r
	}
	for _, old := range before {
		id := old.ID
		p := current[id]
		if p == nil {
			return fmt.Errorf("同步前的能力 %s 已从清单消失，请恢复历史条目", id)
		}
		r, ok := byID[id]
		if !ok {
			return fmt.Errorf("能力 %s 缺少入口验证和上游替代评估，未命中路径也需对账", id)
		}
		status := manifest.AsString(p["status"])
		switch r.Action {
		case "upstreamed", "retired":
			if status != r.Action {
				return fmt.Errorf("能力 %s 的退出决策和清单状态不一致", id)
			}
			if r.Action == "upstreamed" {
				ref := manifest.AsString(p["applied_upstream"])
				if ref == "" {
					return fmt.Errorf("能力 %s 缺少 applied_upstream 提交或标签", id)
				}
				adopted, err := gitutil.Commit(repo, ref)
				if err != nil {
					return fmt.Errorf("能力 %s 的 applied_upstream 无效: %w", id, err)
				}
				// A backport alone is not a complete upgrade of the support line.
				if _, _, code := gitutil.Run(repo, "merge-base", "--is-ancestor", adopted, run.After); code != 0 {
					return fmt.Errorf("能力 %s 的上游采纳版本尚未进入验收提交", id)
				}
			}
		default:
			if !manifest.ActiveStatuses[status] {
				return fmt.Errorf("能力 %s 未获退出决策，却已停用", id)
			}
			if r.Action == "downgrade" && manifest.AsString(p["level"]) >= old.Level {
				return fmt.Errorf("能力 %s 没有降低侵入等级", id)
			}
			if r.Action == "keep" && (old.LoadBearing && p["load_bearing"] != true ||
				old.Contract != manifest.AsString(p["contract"]) || !reflect.DeepEqual(old.Constraints, p["constraints"]) ||
				!reflect.DeepEqual(old.Verification, manifest.Strings(p["verification"]))) {
				return fmt.Errorf("能力 %s 的关键性、契约或验证步骤发生变化，不能按 keep 静默放行", id)
			}
		}
		delete(byID, id)
	}
	if len(byID) > 0 {
		return fmt.Errorf("对账条目存在同步前清单之外的能力，请核对计划和补丁 id")
	}
	return nil
}
