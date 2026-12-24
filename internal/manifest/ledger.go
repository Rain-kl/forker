package manifest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Ledger checks the recorded evidence. It never executes project commands
// or authenticates the person named by a decision.
type Ledger struct {
	LastFull        string
	Latest          *SyncRun
	Warnings        []string
	ConflictHistory map[string]int
}

type SyncRun struct {
	ID       string           `json:"id"`
	Method   string           `json:"method"`
	Status   string           `json:"status"`
	From     string           `json:"from_sha"`
	Target   string           `json:"target_sha"`
	Before   string           `json:"fork_before_sha"`
	After    string           `json:"fork_after_sha"`
	Units    []unit           `json:"units"`
	Commits  []unit           `json:"commits"`
	Checks   map[string]check `json:"checks"`
	Features []FeatureReview  `json:"features"`
}

type decision struct {
	ApprovedBy string `json:"approved_by"`
	Choice     string `json:"choice"`
	Reference  string `json:"reference"`
}

func (d decision) complete() bool { return filled(d.ApprovedBy, d.Choice, d.Reference) }

type unit struct {
	Status     string   `json:"status"`
	Strategy   string   `json:"strategy"`
	Semantic   string   `json:"semantic_review"`
	Validation string   `json:"validation"`
	Tradeoff   bool     `json:"tradeoff"`
	Decision   decision `json:"decision"`
	Conflicts  []string `json:"conflicts"`
	RootCause  string   `json:"root_cause"`
	Prevention string   `json:"prevention"`
}

type check struct {
	Status   string `json:"status"`
	Evidence string `json:"evidence"`
}

type FeatureReview struct {
	ID           string   `json:"id"`
	Coverage     string   `json:"coverage"`
	Action       string   `json:"action"`
	Reachability string   `json:"reachability"`
	Evidence     string   `json:"evidence"`
	Reason       string   `json:"reason"`
	Decision     decision `json:"decision"`
}

func ReadLedger(repo, branch string) (Ledger, error) {
	l := Ledger{ConflictHistory: map[string]int{}}
	path := filepath.Join(repo, ".fork", "ledger.yaml")
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return l, nil
	}
	doc, err := LoadStructured(path)
	if err != nil {
		return l, err
	}
	raw, ok := doc["sync_runs"].([]any)
	version, _ := asInt(doc["schema_version"])
	if !ok || (version != 2 && version != 3) || asString(doc["upstream_branch"]) != branch {
		return l, fmt.Errorf("ledger.yaml 需要 v2/v3、匹配的 upstream_branch 和 sync_runs 列表")
	}
	last, ok := doc["last_synced_sha"].(string)
	if _, exists := doc["last_synced_sha"]; exists && !ok {
		return l, fmt.Errorf("ledger.yaml: last_synced_sha 必须为字符串")
	}
	ids := map[string]bool{}
	for i, item := range raw {
		var run SyncRun
		buf, err := json.Marshal(item)
		if err != nil {
			return l, err
		}
		if err := json.Unmarshal(buf, &run); err != nil {
			return l, fmt.Errorf("ledger.yaml: sync_runs[%d]: %w", i, err)
		}
		if !filled(run.ID) || ids[run.ID] || !contains([]string{"planned", "in_progress", "paused", "completed", "abandoned"}, run.Status) || !contains([]string{"merge", "rebase", "cherry-pick"}, run.Method) {
			return l, fmt.Errorf("ledger.yaml: sync_runs[%d] 需要唯一 id、有效的 status 和 method", i)
		}
		ids[run.ID] = true
		if run.Status != "completed" {
			if run.Status == "paused" || run.Status == "in_progress" {
				l.Warnings = append(l.Warnings, fmt.Sprintf("同步 %s 未完成，状态 %s", run.ID, run.Status))
			}
			continue
		}
		if run.Units == nil {
			run.Units = run.Commits
		}
		if err := run.validate(version == 3 || run.Checks != nil || run.Features != nil); err != nil {
			return l, fmt.Errorf("ledger.yaml: %s: %w", run.ID, err)
		}
		for _, u := range run.Units {
			for _, file := range u.Conflicts {
				l.ConflictHistory[file]++
			}
		}
		l.Latest = &run
		if run.Method != "cherry-pick" {
			l.LastFull = run.Target
		}
	}
	if l.Latest != nil && !l.Latest.HasEvidence() {
		l.Warnings = append(l.Warnings, "旧台账最近一次同步缺少四类验证证据和能力对账，请复核后追加验收记录。")
	}
	if l.LastFull != last {
		if len(raw) == 0 && last != "" {
			l.Warnings = append(l.Warnings, "旧版 last_synced_sha 没有完成记录，按未验收处理，请核查基线。")
		} else {
			return l, fmt.Errorf("ledger.yaml: last_synced_sha 必须对应最近一次 completed 的 merge/rebase，单独摘取不能推进全量基线")
		}
	}
	return l, nil
}

func (r SyncRun) HasEvidence() bool { return r.Checks != nil && r.Features != nil }

func (r SyncRun) validate(requireEvidence bool) error {
	if !isFullSHA(r.Target) || len(r.Units) == 0 {
		return fmt.Errorf("完成记录需要完整 target_sha 和验证单元")
	}
	for i, u := range r.Units {
		if u.Status != "processed" || u.Validation != "passed" || (u.Semantic != "passed" && u.Semantic != "not_needed") {
			return fmt.Errorf("单元 %d 缺少处理、语义审查或验证通过记录", i+1)
		}
		if u.Strategy != "" && !contains([]string{"CLEAN", "BLEND", "ACCEPT_UPSTREAM", "KEEP_OURS", "MANUAL_REVIEW"}, u.Strategy) {
			return fmt.Errorf("单元 %d 的 strategy 无效", i+1)
		}
		if u.Tradeoff || u.Strategy == "MANUAL_REVIEW" || u.Strategy == "KEEP_OURS" || u.Strategy == "ACCEPT_UPSTREAM" {
			if !u.Decision.complete() {
				return fmt.Errorf("单元 %d 涉及取舍，缺少 decision.approved_by、choice 或 reference，请暂停并询问用户", i+1)
			}
		}
		if !requireEvidence {
			continue
		}
		if u.Strategy == "" || (u.Strategy == "CLEAN" && len(u.Conflicts) > 0) {
			return fmt.Errorf("单元 %d 的 strategy 缺失或与冲突记录不符", i+1)
		}
		if u.Strategy != "CLEAN" && (len(u.Conflicts) == 0 || hasBlank(u.Conflicts) || !filled(u.RootCause, u.Prevention)) {
			return fmt.Errorf("单元 %d 需要 conflicts、root_cause 和 prevention", i+1)
		}
		if u.Semantic == "not_needed" && (len(r.Features) > 0 || u.Strategy != "CLEAN") {
			return fmt.Errorf("单元 %d 有定制或存在冲突，不可跳过语义审查", i+1)
		}
	}
	if !requireEvidence {
		return nil
	}
	if !isFullSHA(r.From) || !isFullSHA(r.Before) || !isFullSHA(r.After) || r.Features == nil {
		return fmt.Errorf("需要完整 from_sha、fork_before_sha、fork_after_sha 和 features 对账列表")
	}
	for _, key := range []string{"custom", "upstream", "new_features", "coexistence"} {
		c := r.Checks[key]
		optional := key == "new_features" || (len(r.Features) == 0 && key != "upstream")
		if !filled(c.Evidence) || (c.Status != "passed" && !(optional && c.Status == "not_needed")) {
			return fmt.Errorf("checks.%s 缺少通过记录或 evidence，未验证时保持 paused", key)
		}
	}
	seen := map[string]bool{}
	for _, f := range r.Features {
		if !filled(f.ID, f.Reachability, f.Evidence, f.Reason) || seen[f.ID] || !contains([]string{"none", "partial", "full", "extension"}, f.Coverage) || !contains([]string{"keep", "shrink", "downgrade", "change", "upstreamed", "retired"}, f.Action) {
			return fmt.Errorf("能力 %q 需要唯一 id、入口路径、上游覆盖结论、处置理由和验证证据", f.ID)
		}
		seen[f.ID] = true
		if f.Action != "keep" && !f.Decision.complete() {
			return fmt.Errorf("能力 %s 发生取舍，缺少用户 decision", f.ID)
		}
		if f.Action == "upstreamed" && f.Coverage != "full" {
			return fmt.Errorf("能力 %s 未证实上游完全覆盖", f.ID)
		}
	}
	return nil
}

func filled(values ...string) bool {
	for _, v := range values {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "", "pending", "todo", "unknown", "skipped", "n/a", "待定", "待确认":
			return false
		}
	}
	return true
}

func isFullSHA(s string) bool {
	return (len(s) == 40 || len(s) == 64) && strings.Trim(s, "0123456789abcdef") == ""
}
