// Package gitutil wraps read-only git commands needed by Forker.
package gitutil

import (
	"bytes"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// FileStat represents a single changed file relative to the upstream merge-base.
type FileStat struct {
	Path       string `json:"path"`
	OldPath    string `json:"old_path,omitempty"`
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

// IsRepo reports whether repo is the root of a Git working tree.
func IsRepo(repo string) bool {
	out, _, code := Run(repo, "rev-parse", "--is-inside-work-tree", "--show-prefix")
	return code == 0 && out == "true\n\n"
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
			if sha, ok := detectedBase(repo, ref); ok {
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

	if out, _, c := Run(repo, "symbolic-ref", "--quiet", "refs/remotes/upstream/HEAD"); c == 0 {
		const prefix = "refs/remotes/upstream/"
		refName := strings.TrimSpace(out)
		if strings.HasPrefix(refName, prefix) {
			sha, ok := detectedBase(repo, refName)
			return UpstreamDetection{Remote: "upstream", Branch: strings.TrimPrefix(refName, prefix), BaseSHA: sha, Detected: ok}
		}
	}
	for _, br := range []string{"main", "master"} {
		if sha, ok := detectedBase(repo, "upstream/"+br); ok {
			return UpstreamDetection{Remote: "upstream", Branch: br, BaseSHA: sha, Detected: true}
		}
	}

	// Never silently select the first of several unrelated release branches.
	if out, _, c := Run(repo, "for-each-ref", "--format=%(refname:short)", "refs/remotes/upstream/"); c == 0 {
		refs := strings.Fields(out)
		if len(refs) == 1 && strings.HasPrefix(refs[0], "upstream/") {
			if sha, ok := detectedBase(repo, refs[0]); ok {
				return UpstreamDetection{Remote: "upstream", Branch: strings.TrimPrefix(refs[0], "upstream/"), BaseSHA: sha, Detected: true}
			}
		}
	}
	return UpstreamDetection{Remote: "upstream", Branch: "main"}
}

func detectedBase(repo, ref string) (string, bool) {
	_, base, err := ResolveBaseRef(repo, []string{ref})
	return base, err == nil
}

// Commit pins a revision before comparing it. Never interpret a ref as an option.
func Commit(repo, ref string) (string, error) {
	out, msg, code := Run(repo, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	if code != 0 || strings.TrimSpace(msg) != "" {
		return "", fmt.Errorf("无法唯一解析提交 %q，请检查本地引用或补齐历史", ref)
	}
	return strings.TrimSpace(out), nil
}

func ResolveBaseRef(repo string, candidates []string) (ref, mergeBase string, err error) {
	for _, cand := range candidates {
		target, e := Commit(repo, cand)
		if e != nil {
			continue
		}
		mb, _, code := Run(repo, "merge-base", "--all", "HEAD", target)
		if code != 0 || len(strings.Fields(mb)) != 1 {
			return cand, "", fmt.Errorf("HEAD 与 %s 没有唯一共同祖先，请核对上游、浅克隆或历史重写", cand)
		}
		return cand, strings.TrimSpace(mb), nil
	}
	return "", "", fmt.Errorf("无法解析上游基准 %v，请检查本地引用或显式指定基准", candidates)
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
