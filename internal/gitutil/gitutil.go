// Package gitutil wraps read-only git commands needed by Forker.
package gitutil

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// FileStat represents a single changed file relative to the upstream merge-base.
type FileStat struct {
	Path       string `json:"path"`
	Status     string `json:"status"` // added | modified | deleted | renamed | copied
	Insertions int    `json:"insertions"`
	Deletions  int    `json:"deletions"`
	Binary     bool   `json:"binary"`
}

// UpstreamDetection describes the upstream baseline inferred for `forker init`.
type UpstreamDetection struct {
	Remote   string
	Branch   string
	BaseSHA  string
	Detected bool
}

var numstatRenameRe = regexp.MustCompile(`\{[^{}]*=>\s*([^{}]*)\}`)

// Run executes git inside repo and returns stdout, stderr, and exit code.
func Run(repo string, args ...string) (stdout, stderr string, code int) {
	cmdArgs := append([]string{"-C", repo}, args...)
	cmd := exec.Command("git", cmdArgs...)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	code = 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			code = -1
			errBuf.WriteString(err.Error())
		}
	}
	return outBuf.String(), errBuf.String(), code
}

// IsRepo reports whether repo is inside a git working tree.
func IsRepo(repo string) bool {
	out, _, code := Run(repo, "rev-parse", "--is-inside-work-tree")
	return code == 0 && strings.TrimSpace(out) == "true"
}

// NormalizePath converts paths to clean POSIX slash form without leading "./".
func NormalizePath(p string) string {
	s := filepath.ToSlash(p)
	s = strings.TrimPrefix(s, "./")
	return s
}

// DetectUpstream inspects the repository for an `upstream` remote (never
// silently treating `origin` as upstream, since `origin` is usually the fork).
func DetectUpstream(repo, explicit string) UpstreamDetection {
	if explicit != "" {
		remote, branch := "upstream", explicit
		if strings.Contains(explicit, "/") {
			parts := strings.SplitN(explicit, "/", 2)
			remote, branch = parts[0], parts[1]
		}
		if IsRepo(repo) {
			ref := remote + "/" + branch
			if sha, ok := mergeBaseOrRef(repo, ref); ok {
				return UpstreamDetection{Remote: remote, Branch: branch, BaseSHA: sha, Detected: true}
			}
		}
		return UpstreamDetection{Remote: remote, Branch: branch, Detected: false}
	}

	if !IsRepo(repo) {
		return UpstreamDetection{Remote: "upstream", Branch: "main", Detected: false}
	}

	remotesOut, _, code := Run(repo, "remote")
	if code != 0 {
		return UpstreamDetection{Remote: "upstream", Branch: "main", Detected: false}
	}
	hasUpstream := false
	for _, line := range strings.Split(remotesOut, "\n") {
		if strings.TrimSpace(line) == "upstream" {
			hasUpstream = true
			break
		}
	}
	if !hasUpstream {
		return UpstreamDetection{Remote: "upstream", Branch: "main", Detected: false}
	}

	var candidates []string
	if out, _, c := Run(repo, "symbolic-ref", "--quiet", "refs/remotes/upstream/HEAD"); c == 0 {
		const prefix = "refs/remotes/upstream/"
		refName := strings.TrimSpace(out)
		if strings.HasPrefix(refName, prefix) {
			candidates = append(candidates, strings.TrimPrefix(refName, prefix))
		}
	}
	candidates = append(candidates, "main", "master")
	for _, br := range candidates {
		if sha, ok := mergeBaseOrRef(repo, "upstream/"+br); ok {
			return UpstreamDetection{Remote: "upstream", Branch: br, BaseSHA: sha, Detected: true}
		}
	}

	if out, _, c := Run(repo, "for-each-ref", "--format=%(refname:short)", "refs/remotes/upstream/"); c == 0 {
		for _, line := range strings.Split(out, "\n") {
			short := strings.TrimSpace(line)
			if strings.HasPrefix(short, "upstream/") && !strings.HasSuffix(short, "/HEAD") {
				br := strings.TrimPrefix(short, "upstream/")
				sha, _ := mergeBaseOrRef(repo, short)
				return UpstreamDetection{Remote: "upstream", Branch: br, BaseSHA: sha, Detected: true}
			}
		}
	}

	return UpstreamDetection{Remote: "upstream", Branch: "main", Detected: false}
}

func mergeBaseOrRef(repo, ref string) (string, bool) {
	out, _, code := Run(repo, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	if code != 0 {
		return "", false
	}
	if mb, _, mc := Run(repo, "merge-base", "HEAD", ref); mc == 0 && strings.TrimSpace(mb) != "" {
		return shortSHA(strings.TrimSpace(mb)), true
	}
	return shortSHA(strings.TrimSpace(out)), true
}

// ResolveBaseRef returns the first reachable reference and its merge-base SHA with HEAD.
func ResolveBaseRef(repo string, candidates []string) (ref, mergeBase string) {
	for _, cand := range candidates {
		if cand == "" {
			continue
		}
		out, _, code := Run(repo, "rev-parse", "--verify", "--quiet", cand+"^{commit}")
		if code != 0 {
			continue
		}
		if mb, _, mc := Run(repo, "merge-base", "HEAD", cand); mc == 0 && strings.TrimSpace(mb) != "" {
			return cand, strings.TrimSpace(mb)
		}
		return cand, strings.TrimSpace(out)
	}
	return "", ""
}

// DiffStats collects committed file changes from mergeBase..HEAD.
func DiffStats(repo, mergeBase string) []FileStat {
	nsOut, _, _ := Run(repo, "diff", "--name-status", "-M", mergeBase+"..HEAD")
	numOut, _, _ := Run(repo, "diff", "--numstat", "-M", mergeBase+"..HEAD")

	statusMap := map[string]string{}
	for _, line := range strings.Split(nsOut, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		code := parts[0]
		switch {
		case (strings.HasPrefix(code, "R") || strings.HasPrefix(code, "C")) && len(parts) >= 3:
			st := "copied"
			if strings.HasPrefix(code, "R") {
				st = "renamed"
			}
			statusMap[NormalizePath(parts[2])] = st
		case len(parts) >= 2:
			st := "modified"
			switch code[:1] {
			case "A":
				st = "added"
			case "D":
				st = "deleted"
			}
			statusMap[NormalizePath(parts[1])] = st
		}
	}

	seen := map[string]bool{}
	stats := []FileStat{}
	for _, line := range strings.Split(numOut, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 3 {
			continue
		}
		insRaw, delRaw := parts[0], parts[1]
		rawPath := parts[len(parts)-1]
		if strings.Contains(rawPath, "=>") && strings.Contains(rawPath, "{") && strings.Contains(rawPath, "}") {
			rawPath = numstatRenameRe.ReplaceAllString(rawPath, "$1")
			rawPath = strings.ReplaceAll(rawPath, "//", "/")
		} else if strings.Contains(rawPath, " => ") {
			rawPath = strings.SplitN(rawPath, " => ", 2)[1]
		}
		norm := NormalizePath(rawPath)
		binary := insRaw == "-" || delRaw == "-"
		ins, dels := 0, 0
		if !binary {
			ins, _ = strconv.Atoi(insRaw)
			dels, _ = strconv.Atoi(delRaw)
		}
		st, ok := statusMap[norm]
		if !ok {
			st = "modified"
		}
		seen[norm] = true
		stats = append(stats, FileStat{
			Path:       norm,
			Status:     st,
			Insertions: ins,
			Deletions:  dels,
			Binary:     binary,
		})
	}

	for p, st := range statusMap {
		if !seen[p] {
			stats = append(stats, FileStat{Path: p, Status: st})
		}
	}

	sort.Slice(stats, func(i, j int) bool { return stats[i].Path < stats[j].Path })
	return stats
}

// DirtyFiles returns deduplicated sorted uncommitted/untracked file paths.
func DirtyFiles(repo string) []string {
	out, _, _ := Run(repo, "status", "--porcelain")
	set := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if len(line) < 4 {
			continue
		}
		entry := strings.TrimSpace(line[3:])
		if strings.Contains(entry, " -> ") {
			entry = strings.SplitN(entry, " -> ", 2)[1]
		}
		entry = strings.Trim(entry, `"`)
		if entry != "" {
			set[NormalizePath(entry)] = true
		}
	}
	res := make([]string, 0, len(set))
	for f := range set {
		res = append(res, f)
	}
	sort.Strings(res)
	return res
}

// UnmergedFiles returns files with active git merge conflicts.
func UnmergedFiles(repo string) []string {
	out, _, _ := Run(repo, "diff", "--name-only", "--diff-filter=U")
	res := []string{}
	for _, line := range strings.Split(out, "\n") {
		if s := strings.TrimSpace(line); s != "" {
			res = append(res, NormalizePath(s))
		}
	}
	sort.Strings(res)
	return res
}

// AheadBehind computes commits ahead of and behind baseRef relative to HEAD.
func AheadBehind(repo, baseRef string) (ahead, behind *int) {
	out, _, code := Run(repo, "rev-list", "--left-right", "--count", baseRef+"...HEAD")
	if code != 0 {
		return nil, nil
	}
	fields := strings.Fields(out)
	if len(fields) != 2 {
		return nil, nil
	}
	b, errB := strconv.Atoi(fields[0])
	a, errA := strconv.Atoi(fields[1])
	if errA != nil || errB != nil {
		return nil, nil
	}
	return &a, &b
}

func shortSHA(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}
