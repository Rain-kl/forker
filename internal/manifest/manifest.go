// Package manifest loads and validates .fork/manifest.(yaml|yml|json)
// and .fork/gates.(yaml|yml|json).
package manifest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"forker/internal/miniyaml"
)

var (
	ValidLevels          = []string{"L0", "L1", "L2", "L3", "L4", "L5"}
	ValidExtensionPoints = []string{"config", "plugin", "hook", "middleware", "adapter", "wrapper", "seam", "core_patch", "rewrite"}
	ValidStatuses        = []string{"active", "candidate_retire", "upstreamed", "retired"}
	ActiveStatuses       = map[string]bool{"active": true, "candidate_retire": true}
	ValidRules           = []string{"MUST", "MUST_NOT"}
	DefaultExtRoots      = []string{"fork/", "extensions/", ".fork/", ".agents/", "AGENTS.md"}
)

const (
	DefaultMaxUntrackedUpstream = 0
	DefaultWarnUpstreamLines    = 30
	DefaultWarnBulkFiles        = 20
)

// DeltaPolicy configures check-diff and delta thresholds.
type DeltaPolicy struct {
	MaxUntrackedUpstreamFiles    int
	WarnUpstreamFileChangedLines int
	WarnBulkModifiedFiles        int
	ExtensionRoots               []string
}

// DefaultPolicy returns built-in default delta thresholds.
func DefaultPolicy() DeltaPolicy {
	roots := make([]string, len(DefaultExtRoots))
	copy(roots, DefaultExtRoots)
	return DeltaPolicy{
		MaxUntrackedUpstreamFiles:    DefaultMaxUntrackedUpstream,
		WarnUpstreamFileChangedLines: DefaultWarnUpstreamLines,
		WarnBulkModifiedFiles:        DefaultWarnBulkFiles,
		ExtensionRoots:               roots,
	}
}

// ValidationResult contains errors and warnings from manifest validation.
type ValidationResult struct {
	Valid      bool     `json:"valid"`
	Path       string   `json:"path"`
	PatchCount int      `json:"patch_count"`
	Errors     []string `json:"errors"`
	Warnings   []string `json:"warnings"`
}

// FindManifest resolves an explicit manifest path or searches .fork/manifest.*
func FindManifest(repo, explicit string) (string, error) {
	if explicit != "" {
		p := explicit
		if !filepath.IsAbs(p) {
			p = filepath.Join(repo, p)
		}
		return p, nil
	}
	for _, name := range []string{"manifest.yaml", "manifest.yml", "manifest.json"} {
		cand := filepath.Join(repo, ".fork", name)
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand, nil
		}
	}
	return "", fmt.Errorf("未找到 .fork/manifest.yaml（可先运行 `forker init` 初始化）")
}

// LoadStructured parses a .json, .yaml, or .yml file into a top-level map.
func LoadStructured(path string) (map[string]any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取文件失败 (%s): %w", path, err)
	}
	ext := strings.ToLower(filepath.Ext(path))
	var parsed any
	switch ext {
	case ".json":
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return nil, fmt.Errorf("JSON 解析失败 (%s): %w", path, err)
		}
	case ".yaml", ".yml":
		parsed, err = miniyaml.Parse(string(raw))
		if err != nil {
			return nil, fmt.Errorf("YAML 解析失败 (%s): %w", path, err)
		}
	default:
		return nil, fmt.Errorf("不支持的文件扩展名: %s（仅支持 .yaml/.yml/.json）", filepath.Base(path))
	}
	obj, ok := parsed.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("顶层结构必须为对象/映射: %s", path)
	}
	return obj, nil
}

// LoadPolicy loads delta_policy from .fork/gates.* falling back to defaults.
func LoadPolicy(repo string) DeltaPolicy {
	policy := DefaultPolicy()
	for _, name := range []string{"gates.yaml", "gates.yml", "gates.json"} {
		cand := filepath.Join(repo, ".fork", name)
		if info, err := os.Stat(cand); err != nil || info.IsDir() {
			continue
		}
		data, err := LoadStructured(cand)
		if err != nil {
			break
		}
		dp, ok := data["delta_policy"].(map[string]any)
		if !ok {
			break
		}
		if v, ok := asInt(dp["max_untracked_upstream_files"]); ok {
			policy.MaxUntrackedUpstreamFiles = v
		}
		if v, ok := asInt(dp["warn_upstream_file_changed_lines"]); ok {
			policy.WarnUpstreamFileChangedLines = v
		}
		if v, ok := asInt(dp["warn_bulk_modified_files"]); ok {
			policy.WarnBulkModifiedFiles = v
		}
		if roots, ok := asStringSlice(dp["extension_roots"]); ok {
			policy.ExtensionRoots = roots
		}
		break
	}
	return policy
}

// BaseCandidates extracts ordered upstream reference candidates from manifest + defaults.
func BaseCandidates(explicit string, data map[string]any) []string {
	if explicit != "" {
		return []string{explicit}
	}
	var cands []string
	if data != nil {
		if fc, ok := data["fork"].(map[string]any); ok {
			remote := strings.TrimSpace(asString(fc["upstream_remote"]))
			branch := strings.TrimSpace(asString(fc["upstream_branch"]))
			if remote != "" && branch != "" {
				cands = append(cands, remote+"/"+branch)
			}
			if baseRef := strings.TrimSpace(asString(fc["base_ref"])); baseRef != "" {
				cands = append(cands, baseRef)
			}
		}
	}
	cands = append(cands, "upstream/main", "upstream/master")
	return cands
}

// Validate checks schema compliance for a parsed manifest map.
func Validate(data map[string]any, repo, path string) ValidationResult {
	res := ValidationResult{
		Path:     path,
		Errors:   []string{},
		Warnings: []string{},
	}

	sv, svOK := asInt(data["schema_version"])
	if !svOK || (sv != 1 && sv != 2) {
		res.Errors = append(res.Errors, fmt.Sprintf("schema_version 必须为 1 或 2，当前为: %v", data["schema_version"]))
	} else if sv == 1 {
		res.Warnings = append(res.Warnings, "检测到 schema_version: 1，建议升级至 2 以启用 L0-L5 与 seam 校验。")
	}

	forkCfg, ok := data["fork"].(map[string]any)
	if !ok {
		res.Errors = append(res.Errors, "缺少有效的 fork 对象。")
	} else {
		for _, k := range []string{"upstream_remote", "upstream_branch"} {
			if strings.TrimSpace(asString(forkCfg[k])) == "" {
				res.Errors = append(res.Errors, fmt.Sprintf("fork.%s 必须为非空字符串。", k))
			}
		}
	}

	patchesRaw, ok := data["patches"].([]any)
	if !ok {
		res.Errors = append(res.Errors, "patches 必须为列表。")
		res.Valid = false
		return res
	}
	res.PatchCount = len(patchesRaw)

	seenIDs := map[string]bool{}
	for idx, item := range patchesRaw {
		prefix := fmt.Sprintf("patches[%d]", idx)
		p, ok := item.(map[string]any)
		if !ok {
			res.Errors = append(res.Errors, prefix+" 必须为对象。")
			continue
		}

		pid := strings.TrimSpace(asString(p["id"]))
		label := prefix
		if pid == "" {
			res.Errors = append(res.Errors, prefix+".id 必须为非空字符串。")
		} else {
			label = fmt.Sprintf("patch '%s'", pid)
			if seenIDs[pid] {
				res.Errors = append(res.Errors, fmt.Sprintf("重复的 patch id: '%s'", pid))
			}
			seenIDs[pid] = true
		}

		if strings.TrimSpace(asString(p["title"])) == "" {
			res.Errors = append(res.Errors, label+": title 必须为非空字符串。")
		}

		status := asString(p["status"])
		if !contains(ValidStatuses, status) {
			res.Errors = append(res.Errors, fmt.Sprintf("%s: status 必须为 %v 之一，当前为: %v", label, ValidStatuses, p["status"]))
		}

		if _, ok := p["load_bearing"].(bool); !ok {
			res.Errors = append(res.Errors, label+": load_bearing 必须为布尔值。")
		}

		if strings.TrimSpace(asString(p["rationale"])) == "" {
			res.Errors = append(res.Errors, label+": rationale 必须为非空字符串。")
		}

		touches, ok := p["touches"].(map[string]any)
		if !ok {
			res.Errors = append(res.Errors, label+": touches 必须为对象。")
		} else {
			files, ok := asStringSlice(touches["files"])
			if !ok || len(files) == 0 || hasBlank(files) {
				res.Errors = append(res.Errors, label+": touches.files 必须为非空字符串列表。")
			}
			if rawUp, exists := touches["upstream_files"]; exists && rawUp != nil {
				upFiles, ok := asStringSlice(rawUp)
				if !ok || hasBlank(upFiles) {
					res.Errors = append(res.Errors, label+": touches.upstream_files 必须为字符串列表。")
				}
			}
		}

		constraints, ok := p["constraints"].([]any)
		if !ok || len(constraints) == 0 {
			res.Errors = append(res.Errors, label+": constraints 必须为非空列表。")
		} else {
			for cIdx, cItem := range constraints {
				c, ok := cItem.(map[string]any)
				if !ok {
					res.Errors = append(res.Errors, fmt.Sprintf("%s: constraints[%d] 必须为对象。", label, cIdx))
					continue
				}
				if !contains(ValidRules, asString(c["rule"])) {
					res.Errors = append(res.Errors, fmt.Sprintf("%s: constraints[%d].rule 必须为 MUST 或 MUST_NOT。", label, cIdx))
				}
				if strings.TrimSpace(asString(c["text"])) == "" {
					res.Errors = append(res.Errors, fmt.Sprintf("%s: constraints[%d].text 必须为非空字符串。", label, cIdx))
				}
				if rawPat, exists := c["pattern"]; exists && rawPat != nil {
					if strings.TrimSpace(asString(rawPat)) == "" {
						res.Errors = append(res.Errors, fmt.Sprintf("%s: constraints[%d].pattern 必须为非空字符串。", label, cIdx))
					}
				}
			}
		}

		if sv == 2 {
			level := asString(p["level"])
			if !contains(ValidLevels, level) {
				res.Errors = append(res.Errors, fmt.Sprintf("%s: level 必须为 %v 之一，当前为: %v", label, ValidLevels, p["level"]))
			}
			if rawExt, exists := p["extension_point"]; exists && rawExt != nil {
				if !contains(ValidExtensionPoints, asString(rawExt)) {
					res.Errors = append(res.Errors, fmt.Sprintf("%s: extension_point 必须为 %v 之一，当前为: %v", label, ValidExtensionPoints, rawExt))
				}
			}
			rawSeams, hasSeams := p["seams"]
			if level == "L3" {
				seamsList, ok := rawSeams.([]any)
				if !ok || len(seamsList) == 0 {
					res.Errors = append(res.Errors, label+": L3 补丁必须声明非空的 seams 接入点列表。")
				}
			}
			if hasSeams && rawSeams != nil {
				seamsList, ok := rawSeams.([]any)
				if !ok {
					res.Errors = append(res.Errors, label+": seams 必须为列表。")
				} else {
					for sIdx, sItem := range seamsList {
						sObj, ok := sItem.(map[string]any)
						if !ok {
							res.Errors = append(res.Errors, fmt.Sprintf("%s: seams[%d] 必须为对象。", label, sIdx))
							continue
						}
						for _, req := range []string{"file", "symbol", "kind"} {
							if strings.TrimSpace(asString(sObj[req])) == "" {
								res.Errors = append(res.Errors, fmt.Sprintf("%s: seams[%d].%s 必须为非空字符串。", label, sIdx, req))
							}
						}
					}
				}
			}
			if (level == "L4" || level == "L5") && ActiveStatuses[status] {
				approval, _ := p["approval"].(map[string]any)
				if approval == nil || strings.TrimSpace(asString(approval["approved_by"])) == "" {
					res.Warnings = append(res.Warnings, fmt.Sprintf("%s: %s 活跃补丁缺少 approval.approved_by 人工审批记录。", label, level))
				}
			}
			contract := strings.TrimSpace(asString(p["contract"]))
			if contract != "" {
				if _, err := os.Stat(filepath.Join(repo, contract)); err != nil {
					res.Warnings = append(res.Warnings, fmt.Sprintf("%s: 契约文件不存在: %s", label, contract))
				}
			} else if (level == "L4" || level == "L5") && ActiveStatuses[status] {
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s: %s 活跃补丁强烈建议配套 .fork/contracts/<id>.md 行为契约。", label, level))
			}
		}
	}

	res.Valid = len(res.Errors) == 0
	return res
}

// ActivePatches returns patches whose status is active or candidate_retire.
func ActivePatches(data map[string]any) []map[string]any {
	if data == nil {
		return nil
	}
	raw, ok := data["patches"].([]any)
	if !ok {
		return nil
	}
	var out []map[string]any
	for _, it := range raw {
		p, ok := it.(map[string]any)
		if !ok {
			continue
		}
		if ActiveStatuses[asString(p["status"])] {
			out = append(out, p)
		}
	}
	return out
}

// AllPatches returns all patch objects in the manifest.
func AllPatches(data map[string]any) []map[string]any {
	if data == nil {
		return nil
	}
	raw, ok := data["patches"].([]any)
	if !ok {
		return nil
	}
	var out []map[string]any
	for _, it := range raw {
		if p, ok := it.(map[string]any); ok {
			out = append(out, p)
		}
	}
	return out
}

// TouchPatterns collects touches.files and touches.upstream_files for a patch.
func TouchPatterns(p map[string]any) []string {
	t, ok := p["touches"].(map[string]any)
	if !ok {
		return nil
	}
	var out []string
	if files, ok := asStringSlice(t["files"]); ok {
		out = append(out, files...)
	}
	if up, ok := asStringSlice(t["upstream_files"]); ok {
		out = append(out, up...)
	}
	return out
}

// AsString exposes safe string extraction.
func AsString(v any) string { return asString(v) }

func asString(v any) string {
	s, _ := v.(string)
	return s
}

func asInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		if float64(int(n)) == n {
			return int(n), true
		}
	}
	return 0, false
}

func asStringSlice(v any) ([]string, bool) {
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(arr))
	for _, it := range arr {
		s, ok := it.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

func hasBlank(items []string) bool {
	for _, s := range items {
		if strings.TrimSpace(s) == "" {
			return true
		}
	}
	return false
}

func contains(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}
