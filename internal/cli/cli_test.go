package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"forker/internal/guard"
	"forker/internal/manifest"
)

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func setupForkRepo(t *testing.T) (repo string, upstreamBare string) {
	t.Helper()
	tmp := t.TempDir()
	upstreamBare = filepath.Join(tmp, "upstream.git")
	seed := filepath.Join(tmp, "seed")
	repo = filepath.Join(tmp, "fork")

	runGit(t, tmp, "init", "--bare", "-b", "main", upstreamBare)
	runGit(t, tmp, "init", "-b", "main", seed)
	runGit(t, seed, "config", "user.name", "Test")
	runGit(t, seed, "config", "user.email", "test@example.com")

	writeFile(t, filepath.Join(seed, "src/app.py"), "def run():\n    return 'upstream'\n")
	writeFile(t, filepath.Join(seed, "README.md"), "# Demo\n")
	runGit(t, seed, "add", "-A")
	runGit(t, seed, "commit", "-m", "initial upstream")
	runGit(t, seed, "remote", "add", "origin", upstreamBare)
	runGit(t, seed, "push", "origin", "main")

	// Clone fork and wire upstream remote
	runGit(t, tmp, "clone", upstreamBare, repo)
	runGit(t, repo, "config", "user.name", "Forker")
	runGit(t, repo, "config", "user.email", "fork@example.com")
	runGit(t, repo, "remote", "rename", "origin", "upstream")
	runGit(t, repo, "remote", "add", "origin", "https://example.com/me/fork.git")
	return repo, upstreamBare
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSkillsListsAllNine(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := Run([]string{"skills", "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("skills failed (%d): %s", code, errBuf.String())
	}
	var items []skillMeta
	if err := json.Unmarshal(out.Bytes(), &items); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out.String())
	}
	if len(items) != 9 {
		t.Fatalf("expected 9 skills, got %d", len(items))
	}
}

func TestInitZeroConfigAndFlags(t *testing.T) {
	repo, _ := setupForkRepo(t)
	var out, errBuf bytes.Buffer

	// dry-run creates nothing
	code := Run([]string{"init", repo, "--dry-run", "--all-agents"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("init dry-run failed: %s", errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(repo, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatalf("dry-run should not write AGENTS.md")
	}

	// real init with flexible flag order (target before flags)
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"init", repo, "--claude", "--cursor"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("init failed: %s", errBuf.String())
	}

	for _, rel := range []string{
		"AGENTS.md",
		"CLAUDE.md",
		".cursor/rules/forker.mdc",
		".fork/manifest.yaml",
		".fork/ledger.yaml",
		".fork/gates.yaml",
		".fork/contracts/feature-contract.template.md",
		".agents/skills/upstream-analysis/SKILL.md",
		".agents/skills/patch-retirement/SKILL.md",
		".claude/skills/semantic-conflict-review/SKILL.md",
	} {
		if _, err := os.Stat(filepath.Join(repo, rel)); err != nil {
			t.Fatalf("expected %s to exist: %v", rel, err)
		}
	}

	// base_ref should be auto-populated with short merge-base SHA
	data, err := manifest.LoadStructured(filepath.Join(repo, ".fork/manifest.yaml"))
	if err != nil {
		t.Fatalf("manifest failed to parse: %v", err)
	}
	fc := data["fork"].(map[string]any)
	baseRef := manifest.AsString(fc["base_ref"])
	if len(baseRef) != 12 {
		t.Fatalf("expected 12-char auto-detected base_ref, got %q", baseRef)
	}

	// validate-manifest passes right after init
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"validate-manifest", "--repo", repo, "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("validate-manifest failed: %s %s", out.String(), errBuf.String())
	}

	// second init skips existing files without --force
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"init", repo}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("second init failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "已跳过") {
		t.Fatalf("expected skip notice on rerun, got:\n%s", out.String())
	}
}

func TestInitDoesNotTreatOriginAsUpstream(t *testing.T) {
	tmp := t.TempDir()
	runGit(t, tmp, "init", "-b", "main")
	runGit(t, tmp, "remote", "add", "origin", "https://example.com/me/my-fork.git")

	var out, errBuf bytes.Buffer
	code := Run([]string{"init", tmp, "--minimal"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("init failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "未检测到 upstream remote") {
		t.Fatalf("expected missing upstream remote hint, got:\n%s", out.String())
	}
	if _, err := os.Stat(filepath.Join(tmp, ".agents/skills")); !os.IsNotExist(err) {
		t.Fatalf("--minimal should not create .agents/skills")
	}
}

func TestDeltaAndCheckDiffWorkflow(t *testing.T) {
	repo, _ := setupForkRepo(t)
	var out, errBuf bytes.Buffer
	if code := Run([]string{"init", repo, "--minimal"}, &out, &errBuf); code != 0 {
		t.Fatalf("init failed: %s", errBuf.String())
	}

	// Add isolated extension + small upstream seam + untracked upstream edit
	writeFile(t, filepath.Join(repo, "fork/custom.py"), "def extra():\n    return 'ok'\n")
	writeFile(t, filepath.Join(repo, "src/app.py"), "# ===================\ndef run():\n    return 'seam'\n")
	writeFile(t, filepath.Join(repo, "README.md"), "# Modified without manifest\n")
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-m", "fork changes")

	// Register only fork/custom.py + src/app.py in manifest
	mYAML := `schema_version: 2
fork:
  upstream_remote: upstream
  upstream_branch: main
  extension_root: fork/
patches:
  - id: custom-seam
    title: Minimal seam
    level: L3
    extension_point: seam
    status: active
    load_bearing: true
    rationale: Keep logic isolated in fork/
    touches:
      files:
        - fork/**
        - src/app.py
      upstream_files:
        - src/app.py
    seams:
      - file: src/app.py
        symbol: run
        kind: call_forward
        note: forward to fork/custom.py
    constraints:
      - rule: MUST_NOT
        text: Do not re-enable legacy bypass
        pattern: "LEGACY_BYPASS"
`
	writeFile(t, filepath.Join(repo, ".fork/manifest.yaml"), mYAML)

	// delta catches README.md as untracked upstream
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"delta", "--repo", repo, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("delta failed: %s", errBuf.String())
	}
	var dr guard.DeltaReport
	if err := json.Unmarshal(out.Bytes(), &dr); err != nil {
		t.Fatalf("delta json invalid: %v", err)
	}
	if len(dr.UntrackedUpstreamFiles) != 1 || dr.UntrackedUpstreamFiles[0].Path != "README.md" {
		t.Fatalf("expected README.md untracked, got %+v", dr.UntrackedUpstreamFiles)
	}
	if len(dr.TrackedUpstreamFiles) != 1 || dr.TrackedUpstreamFiles[0].Path != "src/app.py" {
		t.Fatalf("expected src/app.py tracked, got %+v", dr.TrackedUpstreamFiles)
	}

	// check-diff fails due to untracked README.md (and MUST NOT false-positive on `# ===================`)
	out.Reset()
	errBuf.Reset()
	code := Run([]string{"check-diff", "--repo", repo, "--json"}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("expected check-diff fail for untracked file, got %d: %s", code, out.String())
	}
	var cr guard.CheckDiffReport
	if err := json.Unmarshal(out.Bytes(), &cr); err != nil {
		t.Fatalf("check-diff json invalid: %v", err)
	}
	for _, f := range cr.Failures {
		if strings.Contains(f, "冲突标记") {
			t.Fatalf("unexpected false-positive conflict marker on comment banner: %s", f)
		}
	}

	// Restore README.md, verify check-diff passes
	runGit(t, repo, "checkout", "upstream/main", "--", "README.md")
	runGit(t, repo, "commit", "-m", "revert unrelated README change")
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"check-diff", "--repo", repo, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("expected check-diff pass, got %d: %s", code, out.String())
	}

	// Introduce MUST_NOT pattern -> fails
	writeFile(t, filepath.Join(repo, "fork/custom.py"), "LEGACY_BYPASS = True\n")
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"check-diff", "--repo", repo, "--json"}, &out, &errBuf); code != 1 {
		t.Fatalf("expected MUST_NOT failure, got %d: %s", code, out.String())
	}
	if !strings.Contains(out.String(), "MUST_NOT") {
		t.Fatalf("expected MUST_NOT mention, got %s", out.String())
	}

	// Introduce real conflict marker -> fails
	writeFile(t, filepath.Join(repo, "fork/custom.py"), "<<<<<<< HEAD\na\n=======\nb\n>>>>>>> main\n")
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"check-diff", "--repo", repo, "--json"}, &out, &errBuf); code != 1 {
		t.Fatalf("expected conflict marker failure, got %d: %s", code, out.String())
	}
	if !strings.Contains(out.String(), "冲突标记") {
		t.Fatalf("expected conflict marker message, got %s", out.String())
	}

	// status returns valid JSON summary
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"status", "--repo", repo, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("status failed: %s", errBuf.String())
	}
}

func TestValidateManifestCatchesL3WithoutSeams(t *testing.T) {
	tmp := t.TempDir()
	writeFile(t, filepath.Join(tmp, ".fork/manifest.yaml"), `schema_version: 2
fork:
  upstream_remote: upstream
  upstream_branch: main
patches:
  - id: bad-l3
    title: Missing seams
    level: L3
    status: active
    load_bearing: false
    rationale: Testing validation
    touches:
      files: [src/a.go]
    constraints:
      - rule: MUST
        text: Keep invariant
`)
	var out, errBuf bytes.Buffer
	code := Run([]string{"validate-manifest", "--repo", tmp, "--json"}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("expected validation failure for L3 without seams, got %d: %s", code, out.String())
	}
	if !strings.Contains(out.String(), "seams") {
		t.Fatalf("expected seams error, got %s", out.String())
	}
}

func TestGlobMatching(t *testing.T) {
	cases := []struct {
		path, pat string
		want      bool
	}{
		{"fork/features/sso/a.py", "fork/features/sso/**", true},
		{"fork/features/sso/sub/b.py", "fork/features/sso/**", true},
		{"src/a.py", "src/**/*.py", true},
		{"src/sub/b.py", "src/**/*.py", true},
		{"src/auth/login.py", "src/auth/*.py", true},
		{"src/auth/sub/login.py", "src/auth/*.py", false},
		{"src/auth/login.py", "src/auth/login.py", true},
	}
	for _, tc := range cases {
		if got := guard.MatchGlob(tc.path, tc.pat); got != tc.want {
			t.Errorf("MatchGlob(%q, %q) = %v, want %v", tc.path, tc.pat, got, tc.want)
		}
	}
}
