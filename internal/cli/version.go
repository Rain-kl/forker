package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"forker/internal/gitutil"
)

const (
	// VersionFileRel stores Forker's installed version, options, and managed file hashes.
	VersionFileRel = ".fork/version.json"
	versionSchema  = 1
)

// InstallRecord records what a specific Forker init/upgrade installed into a target repo.
type InstallRecord struct {
	SchemaVersion  int               `json:"schema_version"`
	ForkerVersion  string            `json:"forker_version"`
	UpstreamRemote string            `json:"upstream_remote"`
	UpstreamBranch string            `json:"upstream_branch"`
	ExtensionRoot  string            `json:"extension_root"`
	Claude         bool              `json:"claude"`
	Cursor         bool              `json:"cursor"`
	Minimal        bool              `json:"minimal"`
	ManagedFiles   []string          `json:"managed_files"`
	MarkerFiles    []string          `json:"marker_files"`
	Files          map[string]string `json:"files"`
}

func sha256Tag(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func fileSHA256Tag(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return sha256Tag(raw), nil
}

func loadInstallRecord(repo string) (*InstallRecord, error) {
	p := filepath.Join(repo, filepath.FromSlash(VersionFileRel))
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var rec InstallRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return nil, fmt.Errorf("解析 %s 失败: %w", VersionFileRel, err)
	}
	if rec.SchemaVersion != versionSchema || strings.TrimSpace(rec.ForkerVersion) == "" {
		return nil, fmt.Errorf("%s 格式无效或版本字段缺失", VersionFileRel)
	}
	if rec.Files == nil {
		rec.Files = map[string]string{}
	}
	return &rec, nil
}

func marshalInstallRecord(rec InstallRecord) ([]byte, error) {
	sort.Strings(rec.ManagedFiles)
	sort.Strings(rec.MarkerFiles)
	out, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func isStateFile(rel string) bool {
	switch gitutil.NormalizePath(rel) {
	case ".fork/manifest.yaml", ".fork/manifest.yml", ".fork/manifest.json",
		".fork/ledger.yaml", ".fork/ledger.yml", ".fork/ledger.json",
		".fork/gates.yaml", ".fork/gates.yml", ".fork/gates.json",
		VersionFileRel:
		return true
	default:
		return false
	}
}

func isMarkerFile(rel string) bool {
	n := gitutil.NormalizePath(rel)
	return strings.EqualFold(n, "AGENTS.md") || strings.EqualFold(n, "CLAUDE.md")
}

// isManagedWorkflowPath identifies Forker-owned workflow/skill/template files
// even when discovered retroactively from an old Git commit.
func isManagedWorkflowPath(rel string) bool {
	n := gitutil.NormalizePath(rel)
	if isStateFile(n) || isMarkerFile(n) {
		return false
	}
	switch {
	case strings.HasPrefix(n, ".agents/skills/"):
		return true
	case strings.HasPrefix(n, ".claude/skills/"):
		return true
	case n == ".cursor/rules/forker.mdc":
		return true
	case n == ".fork/contracts/feature-contract.template.md":
		return true
	case strings.HasPrefix(n, ".fork/reviews/") && strings.HasSuffix(n, ".template.md"):
		return true
	default:
		return false
	}
}

type commitPreflight struct {
	canCommit bool
	warnMsg   string
}

// checkAutoCommitPreflight validates whether auto-commit can safely run without
// bundling unrelated staged changes or failing on missing Git identity.
func checkAutoCommitPreflight(repo string, disabled, dryRun bool) (commitPreflight, error) {
	if disabled || dryRun {
		return commitPreflight{canCommit: false}, nil
	}
	if !gitutil.IsRepo(repo) {
		return commitPreflight{canCommit: false, warnMsg: "当前目录不是 Git 仓库，已跳过自动提交。"}, nil
	}
	if _, _, code := gitutil.Run(repo, "diff", "--cached", "--quiet"); code != 0 {
		if code == 1 {
			return commitPreflight{}, fmt.Errorf("检测到暂存区已有未提交改动；为避免混入 Forker 提交，请先提交/取消暂存或传 --no-commit")
		}
		return commitPreflight{}, fmt.Errorf("检查 Git 暂存区失败")
	}
	if _, _, code := gitutil.Run(repo, "var", "GIT_COMMITTER_IDENT"); code != 0 {
		return commitPreflight{
			canCommit: false,
			warnMsg:   "未配置 Git 提交身份（user.name / user.email），已跳过自动提交，请配置后手动提交。",
		}, nil
	}
	return commitPreflight{canCommit: true}, nil
}

// findInstallCommit locates the commit that recorded oldVersion in .fork/version.json
// and returns the list of file paths modified in that commit.
func findInstallCommit(repo, oldVersion string) (sha string, files []string, ok bool) {
	if !gitutil.IsRepo(repo) {
		return "", nil, false
	}
	// Exact trailer match avoids substring collisions like "0.1.0" matching "0.1.0+abc".
	out, _, code := gitutil.Run(repo, "log", "-n", "50", "--format=%H%x00%(trailers:key=Forker-Version,valueonly,separator=%x2c)", "--", VersionFileRel)
	if code == 0 {
		for _, line := range strings.Split(out, "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			parts := strings.SplitN(line, "\x00", 2)
			if len(parts) != 2 {
				continue
			}
			h := strings.TrimSpace(parts[0])
			ver := strings.TrimSpace(parts[1])
			if ver == oldVersion && h != "" {
				sha = h
				break
			}
		}
	}
	if sha == "" {
		// Fallback for squashed/reworded history: latest commit touching .fork/version.json.
		fb, _, fbCode := gitutil.Run(repo, "log", "-n", "1", "--format=%H", "--", VersionFileRel)
		if fbCode == 0 {
			sha = strings.TrimSpace(fb)
		}
	}
	if sha == "" {
		return "", nil, false
	}
	treeOut, _, treeCode := gitutil.Run(repo, "diff-tree", "--no-commit-id", "--name-only", "-r", "-z", sha)
	if treeCode != 0 {
		return sha, nil, true
	}
	for _, entry := range strings.Split(treeOut, "\x00") {
		if entry != "" {
			files = append(files, gitutil.NormalizePath(entry))
		}
	}
	sort.Strings(files)
	return sha, files, true
}

// stageAndCommitPaths stages only the exact Forker-managed paths (handling
// additions, modifications, and deletions) and commits them with version trailers.
func stageAndCommitPaths(repo string, relPaths []string, message string) (string, error) {
	seen := map[string]bool{}
	var toStage []string
	for _, p := range relPaths {
		n := gitutil.NormalizePath(p)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		abs := filepath.Join(repo, filepath.FromSlash(n))
		if existsAny(abs) {
			toStage = append(toStage, n)
			continue
		}
		// Only stage deleted paths if Git actually tracks them.
		if _, _, code := gitutil.Run(repo, "ls-files", "--error-unmatch", "--", n); code == 0 {
			toStage = append(toStage, n)
		}
	}
	if len(toStage) == 0 {
		return "", nil
	}
	sort.Strings(toStage)
	addArgs := append([]string{"add", "-A", "--"}, toStage...)
	if _, stderr, code := gitutil.Run(repo, addArgs...); code != 0 {
		return "", fmt.Errorf("git add 失败: %s", strings.TrimSpace(stderr))
	}
	// Nothing actually changed in index (e.g., identical files re-applied with --force).
	if _, _, code := gitutil.Run(repo, "diff", "--cached", "--quiet"); code == 0 {
		return "", nil
	}
	if _, stderr, code := gitutil.Run(repo, "commit", "-m", message); code != 0 {
		return "", fmt.Errorf("git commit 失败: %s", strings.TrimSpace(stderr))
	}
	shaOut, _, _ := gitutil.Run(repo, "rev-parse", "--short=12", "HEAD")
	return strings.TrimSpace(shaOut), nil
}

func pruneEmptyAncestors(repo, relFile string, stopDirs map[string]bool) {
	dir := filepath.Dir(gitutil.NormalizePath(relFile))
	for dir != "." && dir != "/" && dir != "" {
		norm := gitutil.NormalizePath(dir)
		if stopDirs[norm] {
			return
		}
		abs := filepath.Join(repo, filepath.FromSlash(norm))
		entries, err := os.ReadDir(abs)
		if err != nil || len(entries) > 0 {
			return
		}
		if os.Remove(abs) != nil {
			return
		}
		dir = filepath.Dir(dir)
	}
}
