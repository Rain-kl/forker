package guard

import (
	"fmt"
	"strings"

	"forker/internal/gitutil"
	"forker/internal/manifest"
)

type SyncPlan struct {
	HeadSHA         string             `json:"head_sha"`
	FromSHA         string             `json:"from_sha"`
	Source          string             `json:"from_source"`
	TargetSHA       string             `json:"target_sha"`
	TargetInHead    bool               `json:"target_in_head"`
	DirtyFiles      []string           `json:"dirty_files"`
	Changes         []gitutil.FileStat `json:"upstream_changes"`
	Impacts         []Impact           `json:"impacts"`
	Features        []Feature          `json:"features"`
	ConflictHistory map[string]int     `json:"conflict_history,omitempty"`
	Warnings        []string           `json:"warnings"`
	Error           string             `json:"error,omitempty"`
}

// Features is the inventory to reconcile, independent of path matches.
type Feature struct {
	ID              string   `json:"id"`
	Title           string   `json:"title"`
	Level           string   `json:"level"`
	LoadBearing     bool     `json:"load_bearing"`
	EntryPoints     []string `json:"entrypoints,omitempty"`
	Contract        string   `json:"contract,omitempty"`
	Constraints     any      `json:"constraints"`
	Verification    []string `json:"verification"`
	Retirement      string   `json:"retirement_criteria,omitempty"`
	AppliedUpstream string   `json:"applied_upstream,omitempty"`
	Candidate       bool     `json:"retirement_candidate"`
}

type Impact struct {
	ID           string   `json:"id"`
	Level        string   `json:"level"`
	LoadBearing  bool     `json:"load_bearing"`
	Matches      []string `json:"matches"`
	Verification []string `json:"verification"`
}

// PlanSync compares upstream trees, not the fork diff. A cherry-pick has
// exactly one parent here and never implies adoption of earlier upstream work.
func PlanSync(repo, from, target, pick string, data map[string]any) (SyncPlan, error) {
	p := SyncPlan{Features: []Feature{}, Impacts: []Impact{}, Warnings: []string{}}
	cfg, _ := data["fork"].(map[string]any)
	ledger, err := manifest.ReadLedger(repo, manifest.AsString(cfg["upstream_branch"]))
	if err != nil {
		return p, err
	}
	p.Warnings = append(p.Warnings, ledger.Warnings...)
	p.HeadSHA, err = gitutil.Commit(repo, "HEAD")
	if err != nil {
		return p, err
	}
	work, err := gitutil.Status(repo)
	if err != nil {
		return p, err
	}
	p.DirtyFiles = work.Dirty
	if len(work.Dirty) > 0 {
		p.Warnings = append(p.Warnings, "工作区有未提交改动。先隔离改动再执行同步。")
	}
	if pick != "" {
		target = pick
	}
	if target == "" {
		target = manifest.BaseCandidates("", data)[0]
	}
	p.TargetSHA, err = gitutil.Commit(repo, target)
	if err != nil {
		return p, err
	}
	_, base, err := gitutil.ResolveBaseRef(repo, []string{p.TargetSHA})
	if err != nil {
		return p, err
	}
	p.TargetInHead = base == p.TargetSHA
	switch {
	case pick != "":
		line, _, code := gitutil.Run(repo, "rev-list", "--parents", "-n", "1", p.TargetSHA)
		fields := strings.Fields(line)
		if code != 0 || len(fields) != 2 {
			return p, fmt.Errorf("--pick 仅支持单父提交，请核对合并提交或浅克隆")
		}
		p.Source, from = "pick_parent", fields[1]
	case from != "":
		p.Source = "explicit"
	case ledger.LastFull != "":
		p.Source, from = "ledger", ledger.LastFull
	case manifest.AsString(cfg["base_ref"]) != "":
		p.Source, from = "manifest", manifest.AsString(cfg["base_ref"])
	default:
		p.Source, from = "merge_base", base
	}
	if p.Source == "manifest" || p.Source == "merge_base" {
		p.Warnings = append(p.Warnings, "没有已验收的完整同步记录，起点为推断值。首次接管须另行核验存量补丁。")
	}
	p.FromSHA, err = gitutil.Commit(repo, from)
	if err != nil {
		return p, err
	}
	if pick == "" {
		for _, tip := range []string{p.HeadSHA, p.TargetSHA} {
			if _, _, code := gitutil.Run(repo, "merge-base", "--is-ancestor", p.FromSHA, tip); code != 0 {
				return p, fmt.Errorf("起点 %s 必须同时是 HEAD 和目标的祖先，请检查历史改写、版本线或浅克隆", from)
			}
		}
	}
	p.Changes, err = gitutil.DiffStats(repo, p.FromSHA, p.TargetSHA)
	if err != nil {
		return p, err
	}
	p.ConflictHistory = ledger.ConflictHistory
	for _, patch := range manifest.ActivePatches(data) {
		impact := Impact{ID: manifest.AsString(patch["id"]), Level: manifest.AsString(patch["level"]), LoadBearing: patch["load_bearing"] == true, Matches: []string{}, Verification: []string{}}
		feature := Feature{ID: impact.ID, Title: manifest.AsString(patch["title"]), Level: impact.Level, LoadBearing: impact.LoadBearing,
			Contract: manifest.AsString(patch["contract"]), Constraints: patch["constraints"], EntryPoints: manifest.Strings(patch["entrypoints"]), Verification: manifest.Strings(patch["verification"]),
			Retirement: manifest.AsString(patch["retirement_criteria"]), AppliedUpstream: manifest.AsString(patch["applied_upstream"]), Candidate: patch["status"] == "candidate_retire"}
		if feature.AppliedUpstream != "" && pick == "" {
			sha, err := gitutil.Commit(repo, feature.AppliedUpstream)
			if err != nil {
				p.Warnings = append(p.Warnings, fmt.Sprintf("%s 的 applied_upstream 无法解析，请核对上游采纳证据", feature.ID))
			} else if _, _, code := gitutil.Run(repo, "merge-base", "--is-ancestor", sha, p.TargetSHA); code == 0 {
				feature.Candidate = true
			}
		}
		p.Features = append(p.Features, feature)
		for _, field := range []string{"upstream_deps", "seams", "touches", "entrypoints"} {
			var patterns []string
			if field == "entrypoints" {
				patterns = feature.EntryPoints
			} else if field == "touches" {
				patterns = manifest.TouchPatterns(patch)
			} else {
				entries, _ := patch[field].([]any)
				for _, raw := range entries {
					item, _ := raw.(map[string]any)
					path := manifest.AsString(item["file"])
					if field == "upstream_deps" {
						path, _, _ = strings.Cut(manifest.AsString(item["target"]), ":")
					}
					if path != "" {
						patterns = append(patterns, path)
					}
				}
			}
			if len(patterns) == 0 {
				continue
			}
			paths := compilePaths(patterns)
			for _, f := range p.Changes {
				for _, path := range []string{f.OldPath, f.Path} {
					if path != "" && paths.matches(path) {
						impact.Matches = append(impact.Matches, field+": "+path)
					}
				}
			}
		}
		if len(impact.Matches) == 0 {
			if len(p.Changes) == 0 || !impact.LoadBearing {
				continue
			}
			impact.Matches = append(impact.Matches, "关键能力兜底复测（无直接路径命中）")
		}
		impact.Verification = feature.Verification
		p.Impacts = append(p.Impacts, impact)
	}
	return p, nil
}
