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

func TestEmbeddedSkills(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := Run([]string{"skills", "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("skills failed (%d): %s", code, errBuf.String())
	}
	var items []skillMeta
	if err := json.Unmarshal(out.Bytes(), &items); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out.String())
	}
	if len(items) != 10 {
		t.Fatalf("expected 10 skills, got %d", len(items))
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
	code = Run([]string{"init", repo, "--cursor", "--extension-root", "custom/"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("init failed: %s", errBuf.String())
	}

	for _, rel := range []string{
		"AGENTS.md",
		".cursor/rules/forker.mdc",
		".fork/manifest.yaml",
		".fork/ledger.yaml",
		".fork/gates.yaml",
		".fork/reviews/semantic-conflict-review.template.md",
		".agents/skills/fork-lifecycle/SKILL.md",
		".fork/contracts/feature-contract.template.md",
		".agents/skills/upstream-analysis/SKILL.md",
		".agents/skills/patch-retirement/SKILL.md",
	} {
		if _, err := os.Stat(filepath.Join(repo, rel)); err != nil {
			t.Fatalf("expected %s to exist: %v", rel, err)
		}
	}
	for _, absent := range []string{"CLAUDE.md", ".claude"} {
		if _, err := os.Stat(filepath.Join(repo, absent)); !os.IsNotExist(err) {
			t.Fatalf("did not expect %s to be created", absent)
		}
	}

	// Pin an exact inferred base, but never mark an untested sync complete.
	data, err := manifest.LoadStructured(filepath.Join(repo, ".fork/manifest.yaml"))
	if err != nil {
		t.Fatalf("manifest failed to parse: %v", err)
	}
	fc := data["fork"].(map[string]any)
	baseRef := manifest.AsString(fc["base_ref"])
	if baseRef != runGit(t, repo, "rev-parse", "upstream/main") {
		t.Fatalf("incorrect inferred base %q", baseRef)
	}
	ledger, err := manifest.LoadStructured(filepath.Join(repo, ".fork/ledger.yaml"))
	if err != nil || ledger["last_synced_sha"] != "" {
		t.Fatalf("init invented a completed sync: %v %v", ledger, err)
	}

	// A fresh multi-agent install auto-commits cleanly and must not trip its own strict gate.
	if st := runGit(t, repo, "status", "--porcelain"); st != "" {
		t.Fatalf("expected clean working tree after auto-commit init, got:\n%s", st)
	}
	if msg := runGit(t, repo, "log", "-n", "1", "--format=%B"); !strings.Contains(msg, "Forker-Version: "+Version) {
		t.Fatalf("expected Forker-Version trailer in init commit, got:\n%s", msg)
	}
	out.Reset()
	if code := Run([]string{"check-diff", "--strict", "--repo", repo}, &out, &errBuf); code != 0 {
		t.Fatal(out.String(), errBuf.String())
	}
	policy, err := manifest.LoadPolicy(repo)
	if err != nil || !guard.IsExtensionPath("custom/feature.go", policy.ExtensionRoots) {
		t.Fatalf("custom root missing: %+v, %v", policy, err)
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

	// Check the effective tree before committing, including files hidden by
	// ordinary porcelain directory summaries and quoted path names.
	writeFile(t, filepath.Join(repo, "src/app.py"), "unregistered\n")
	runGit(t, repo, "add", "src/app.py")
	writeFile(t, filepath.Join(repo, "README.md"), "unregistered\n")
	extra := "新目录/新 文件.go"
	writeFile(t, filepath.Join(repo, extra), "<<<<<<< HEAD\n")
	out.Reset()
	if code := Run([]string{"check-diff", "--repo", repo}, &out, &errBuf); code != 1 || !strings.Contains(out.String(), "src/app.py") || !strings.Contains(out.String(), "README.md") || !strings.Contains(out.String(), extra) || !strings.Contains(out.String(), "冲突标记") {
		t.Fatalf("missed worktree changes: %s", out.String())
	}
	if err := os.Remove(filepath.Join(repo, extra)); err != nil {
		t.Fatal(err)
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
      - rule: MUST
        text: Keep the isolated implementation
        pattern: "def extra"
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
	if !strings.Contains(out.String(), "MUST_NOT") || !strings.Contains(out.String(), "违反 MUST 约束") {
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
		{"管理/入口.go", "管理/**/??.go", true},
	}
	for _, tc := range cases {
		if got := guard.MatchGlob(tc.path, tc.pat); got != tc.want {
			t.Errorf("MatchGlob(%q, %q) = %v, want %v", tc.path, tc.pat, got, tc.want)
		}
	}
}

func TestInitAndRemovePreserveExistingAgentsAndUserFiles(t *testing.T) {
	repo, _ := setupForkRepo(t)
	origAgents := "# Upstream AGENTS\n\nFollow upstream coding style.\n"
	origClaude := "# Upstream CLAUDE\n\nRun pytest before committing.\n"
	writeFile(t, filepath.Join(repo, "AGENTS.md"), origAgents)
	writeFile(t, filepath.Join(repo, "CLAUDE.md"), origClaude)
	writeFile(t, filepath.Join(repo, ".agents/skills/custom-user-skill/SKILL.md"), "---\nname: custom-user-skill\n---\n")

	var out, errBuf bytes.Buffer
	if code := Run([]string{"init", repo, "--all-agents"}, &out, &errBuf); code != 0 {
		t.Fatalf("init failed: %s", errBuf.String())
	}

	gotAgentsRaw, err := os.ReadFile(filepath.Join(repo, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	gotAgents := string(gotAgentsRaw)
	if !strings.HasPrefix(gotAgents, origAgents) {
		t.Fatalf("existing AGENTS.md content was modified or overwritten:\n%s", gotAgents)
	}
	if !strings.Contains(gotAgents, MarkerStart) || !strings.Contains(gotAgents, MarkerEnd) {
		t.Fatalf("expected marker block in AGENTS.md")
	}

	// Add trailing user section after the marker block and ensure --force updates only the block
	trailing := "\n## Local Team Note\n\nDo not lose this line.\n"
	writeFile(t, filepath.Join(repo, "AGENTS.md"), gotAgents+trailing)
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"init", repo, "--all-agents", "--force", "--extension-root", "custom/"}, &out, &errBuf); code != 0 {
		t.Fatalf("init --force failed: %s", errBuf.String())
	}
	afterForceRaw, _ := os.ReadFile(filepath.Join(repo, "AGENTS.md"))
	afterForce := string(afterForceRaw)
	if !strings.HasPrefix(afterForce, origAgents) || !strings.Contains(afterForce, "Do not lose this line.") {
		t.Fatalf("init --force lost surrounding user content:\n%s", afterForce)
	}
	if !strings.Contains(afterForce, "`custom/`") {
		t.Fatalf("expected updated extension root inside marker block:\n%s", afterForce)
	}

	// remove --dry-run does not modify anything
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"remove", repo, "--dry-run"}, &out, &errBuf); code != 0 {
		t.Fatalf("remove --dry-run failed: %s", errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(repo, ".cursor/rules/forker.mdc")); err != nil {
		t.Fatalf("remove --dry-run should not delete cursor rule")
	}

	// Real remove restores upstream AGENTS.md & CLAUDE.md, keeps custom user skill, removes untouched .fork/
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"remove", repo}, &out, &errBuf); code != 0 {
		t.Fatalf("remove failed: %s", errBuf.String())
	}
	restoredAgents, err := os.ReadFile(filepath.Join(repo, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(restoredAgents), "Follow upstream coding style.") ||
		!strings.Contains(string(restoredAgents), "Do not lose this line.") ||
		strings.Contains(string(restoredAgents), MarkerStart) ||
		strings.Contains(string(restoredAgents), MarkerEnd) {
		t.Fatalf("AGENTS.md not cleanly restored:\n%s", string(restoredAgents))
	}
	// Ensure existing CLAUDE.md is completely untouched by init/remove when it has no Forker markers.
	if _, err := os.Stat(filepath.Join(repo, ".claude")); !os.IsNotExist(err) {
		t.Fatalf("init must not create .claude/, got err=%v", err)
	}
	restoredClaude, _ := os.ReadFile(filepath.Join(repo, "CLAUDE.md"))
	if string(restoredClaude) != origClaude {
		t.Fatalf("CLAUDE.md mismatch:\ngot:  %q\nwant: %q", string(restoredClaude), origClaude)
	}
	if _, err := os.Stat(filepath.Join(repo, ".agents/skills/custom-user-skill/SKILL.md")); err != nil {
		t.Fatalf("user skill should be preserved: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".agents/skills/upstream-analysis")); !os.IsNotExist(err) {
		t.Fatalf("forker skill should be removed")
	}
	for _, gone := range []string{".cursor", ".fork"} {
		if _, err := os.Stat(filepath.Join(repo, gone)); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be removed/pruned", gone)
		}
	}
}

func TestRemoveDeletesStandaloneAgentsAndPreservesForkData(t *testing.T) {
	repo, _ := setupForkRepo(t)
	var out, errBuf bytes.Buffer
	if code := Run([]string{"init", repo}, &out, &errBuf); code != 0 {
		t.Fatalf("init failed: %s", errBuf.String())
	}

	// Add a patch record to .fork/manifest.yaml so remove preserves .fork/
	writeFile(t, filepath.Join(repo, ".fork/manifest.yaml"), `schema_version: 2
fork:
  upstream_remote: upstream
  upstream_branch: main
patches:
  - id: keep-me
    title: Recorded patch
    level: L2
    status: active
    load_bearing: true
    rationale: User recorded work
    touches:
      files: [fork/**]
    constraints:
      - rule: MUST
        text: Keep behavior
`)

	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"remove", repo}, &out, &errBuf); code != 0 {
		t.Fatalf("remove failed: %s", errBuf.String())
	}
	// Standalone AGENTS.md contained only Forker block -> deleted
	if _, err := os.Stat(filepath.Join(repo, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatalf("expected standalone AGENTS.md to be deleted")
	}
	// .agents/ pruned cleanly
	if _, err := os.Stat(filepath.Join(repo, ".agents")); !os.IsNotExist(err) {
		t.Fatalf("expected empty .agents/ to be pruned")
	}
	// .fork/ preserved because manifest has patches
	if _, err := os.Stat(filepath.Join(repo, ".fork/manifest.yaml")); err != nil {
		t.Fatalf("expected .fork/ to be preserved when patches exist")
	}

	// --purge removes .fork/ too
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"remove", repo, "--purge"}, &out, &errBuf); code != 0 {
		t.Fatalf("remove --purge failed: %s", errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(repo, ".fork")); !os.IsNotExist(err) {
		t.Fatalf("expected .fork/ to be removed with --purge")
	}
}

func TestInitRejectsMalformedMarkers(t *testing.T) {
	tmp := t.TempDir()
	broken := "# Existing\n<!-- forker:start -->\nunclosed\n"
	writeFile(t, filepath.Join(tmp, "AGENTS.md"), broken)

	var out, errBuf bytes.Buffer
	if code := Run([]string{"init", tmp, "--minimal"}, &out, &errBuf); code != 1 {
		t.Fatalf("expected init failure on malformed markers, got %d", code)
	}
	got, _ := os.ReadFile(filepath.Join(tmp, "AGENTS.md"))
	if string(got) != broken {
		t.Fatalf("malformed AGENTS.md should not be mutated")
	}
}

func TestRemoveKeepStateFlag(t *testing.T) {
	repo, _ := setupForkRepo(t)
	var out, errBuf bytes.Buffer
	if code := Run([]string{"init", repo, "--minimal"}, &out, &errBuf); code != 0 {
		t.Fatalf("init failed: %s", errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"remove", repo, "--keep-state"}, &out, &errBuf); code != 0 {
		t.Fatalf("remove --keep-state failed: %s", errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(repo, ".fork/manifest.yaml")); err != nil {
		t.Fatalf("expected .fork/ to remain with --keep-state")
	}
}

func TestInitRefusesStagedChangesUnlessNoCommit(t *testing.T) {
	repo, _ := setupForkRepo(t)
	writeFile(t, filepath.Join(repo, "staged.txt"), "user work\n")
	runGit(t, repo, "add", "staged.txt")

	var out, errBuf bytes.Buffer
	if code := Run([]string{"init", repo, "--minimal"}, &out, &errBuf); code != 1 {
		t.Fatalf("expected init to refuse unrelated staged changes, got %d", code)
	}
	if !strings.Contains(errBuf.String(), "暂存区") {
		t.Fatalf("expected staged-changes warning, got: %s", errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(repo, VersionFileRel)); !os.IsNotExist(err) {
		t.Fatalf("init should abort before writing version file when staged changes exist")
	}

	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"init", repo, "--minimal", "--no-commit"}, &out, &errBuf); code != 0 {
		t.Fatalf("init --no-commit should succeed: %s", errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(repo, VersionFileRel)); err != nil {
		t.Fatalf("expected version.json with --no-commit: %v", err)
	}
}

func TestUpgradeRemovesOldCommitWorkflowAndPreservesState(t *testing.T) {
	origVersion := Version
	defer func() { Version = origVersion }()

	repo, _ := setupForkRepo(t)
	origAgents := "# Upstream AGENTS\n\nKeep upstream rules.\n"
	origClaude := "# Upstream CLAUDE\n\nKeep claude rules.\n"
	writeFile(t, filepath.Join(repo, "AGENTS.md"), origAgents)
	writeFile(t, filepath.Join(repo, "CLAUDE.md"), origClaude)
	writeFile(t, filepath.Join(repo, "unrelated.txt"), "do not commit me\n")
	writeFile(t, filepath.Join(repo, ".agents/skills/my-skill/SKILL.md"), "---\nname: my-skill\n---\n")

	// 1. Install v0.1.0-old and verify auto-commit skips unrelated files.
	Version = "0.1.0-old"
	var out, errBuf bytes.Buffer
	if code := Run([]string{"init", repo, "--all-agents"}, &out, &errBuf); code != 0 {
		t.Fatalf("init failed: %s", errBuf.String())
	}
	if st := runGit(t, repo, "status", "--porcelain"); !strings.Contains(st, "unrelated.txt") || !strings.Contains(st, "my-skill") {
		t.Fatalf("expected unrelated user files to remain untracked, got:\n%s", st)
	}
	initSHA := runGit(t, repo, "rev-parse", "HEAD")

	// 2. Simulate an old removed skill AND legacy CLAUDE.md marker block + .claude/skills/ from older Forker.
	legacyRel := ".agents/skills/legacy-removed-skill/SKILL.md"
	legacyBody := "---\nname: legacy-removed-skill\n---\nold skill\n"
	legacyClaudeSkill := ".claude/skills/legacy-claude-skill/SKILL.md"
	legacyClaudeBody := "---\nname: legacy-claude-skill\n---\nold claude skill\n"
	writeFile(t, filepath.Join(repo, legacyRel), legacyBody)
	writeFile(t, filepath.Join(repo, legacyClaudeSkill), legacyClaudeBody)
	writeFile(t, filepath.Join(repo, "CLAUDE.md"), origClaude+"\n<!-- forker:start -->\n@AGENTS.md\n<!-- forker:end -->\n")
	rec, err := loadInstallRecord(repo)
	if err != nil {
		t.Fatal(err)
	}
	rec.ManagedFiles = append(rec.ManagedFiles, legacyRel, legacyClaudeSkill)
	rec.Files[legacyRel] = sha256Tag([]byte(legacyBody))
	rec.Files[legacyClaudeSkill] = sha256Tag([]byte(legacyClaudeBody))
	recBytes, err := marshalInstallRecord(*rec)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, VersionFileRel), string(recBytes))
	runGit(t, repo, "add", "--", legacyRel, legacyClaudeSkill, "CLAUDE.md", VersionFileRel)
	runGit(t, repo, "commit", "--amend", "--no-edit")
	initSHA = runGit(t, repo, "rev-parse", "HEAD")

	// 3. Add real user customization inside .fork/ (must survive upgrade untouched).
	customManifest := `schema_version: 2
fork:
  upstream_remote: upstream
  upstream_branch: main
  extension_root: fork/
patches:
  - id: keep-patch
    title: Preserve me across upgrades
    level: L2
    status: active
    load_bearing: true
    rationale: Business rule
    touches:
      files: [fork/**]
    constraints:
      - rule: MUST
        text: Always keep
`
	customContract := "# My Feature Contract\n"
	writeFile(t, filepath.Join(repo, ".fork/manifest.yaml"), customManifest)
	writeFile(t, filepath.Join(repo, ".fork/contracts/my-feature.md"), customContract)
	runGit(t, repo, "add", "--", ".fork/manifest.yaml", ".fork/contracts/my-feature.md")
	runGit(t, repo, "commit", "-m", "record custom patch")

	// 4. Bump CLI version to 0.2.0-new and verify dry-run leaves everything untouched.
	Version = "0.2.0-new"
	beforeHead := runGit(t, repo, "rev-parse", "HEAD")
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"upgrade", repo, "--dry-run"}, &out, &errBuf); code != 0 {
		t.Fatalf("upgrade --dry-run failed: %s", errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(repo, legacyRel)); err != nil {
		t.Fatalf("dry-run should not remove legacy skill")
	}
	if runGit(t, repo, "rev-parse", "HEAD") != beforeHead {
		t.Fatalf("dry-run should not create a commit")
	}

	// 5. Locally modified managed skill blocks upgrade until restored or --force.
	skillPath := filepath.Join(repo, ".agents/skills/upstream-analysis/SKILL.md")
	origSkillRaw, _ := os.ReadFile(skillPath)
	writeFile(t, skillPath, "local edit\n")
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"upgrade", repo}, &out, &errBuf); code != 1 {
		t.Fatalf("expected upgrade to refuse overwriting modified skill, got %d", code)
	}
	if !strings.Contains(errBuf.String(), "upstream-analysis/SKILL.md") {
		t.Fatalf("expected modified file in error output, got: %s", errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(repo, legacyRel)); err != nil {
		t.Fatalf("aborted upgrade must not delete old files")
	}
	writeFile(t, skillPath, string(origSkillRaw))

	// 6. Real upgrade removes legacy skill, updates marker blocks & skills, preserves state, and auto-commits.
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"upgrade", repo}, &out, &errBuf); code != 0 {
		t.Fatalf("upgrade failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), initSHA[:12]) {
		t.Fatalf("expected old commit SHA %s in upgrade output:\n%s", initSHA[:12], out.String())
	}
	if _, err := os.Stat(filepath.Join(repo, ".agents/skills/legacy-removed-skill")); !os.IsNotExist(err) {
		t.Fatalf("expected legacy removed skill dir to be deleted and pruned")
	}
	if _, err := os.Stat(filepath.Join(repo, ".agents/skills/my-skill/SKILL.md")); err != nil {
		t.Fatalf("expected user skill to be preserved")
	}
	if got, _ := os.ReadFile(filepath.Join(repo, ".fork/manifest.yaml")); string(got) != customManifest {
		t.Fatalf("manifest.yaml must be preserved on upgrade")
	}
	if got, _ := os.ReadFile(filepath.Join(repo, ".fork/contracts/my-feature.md")); string(got) != customContract {
		t.Fatalf("custom contract must be preserved on upgrade")
	}
	gotAgents, _ := os.ReadFile(filepath.Join(repo, "AGENTS.md"))
	if !strings.HasPrefix(string(gotAgents), origAgents) || !strings.Contains(string(gotAgents), MarkerStart) {
		t.Fatalf("upstream AGENTS.md content must be preserved:\n%s", string(gotAgents))
	}
	gotClaude, _ := os.ReadFile(filepath.Join(repo, "CLAUDE.md"))
	if string(gotClaude) != origClaude {
		t.Fatalf("legacy Forker block should be stripped while preserving upstream CLAUDE.md:\ngot:  %q\nwant: %q", string(gotClaude), origClaude)
	}
	if _, err := os.Stat(filepath.Join(repo, ".claude")); !os.IsNotExist(err) {
		t.Fatalf("expected legacy .claude/ to be removed and pruned on upgrade")
	}
	newRec, err := loadInstallRecord(repo)
	if err != nil {
		t.Fatal(err)
	}
	if newRec.ForkerVersion != "0.2.0-new" || !newRec.Cursor {
		t.Fatalf("unexpected upgraded version record: %+v", newRec)
	}
	upgradeMsg := runGit(t, repo, "log", "-n", "1", "--format=%B")
	if !strings.Contains(upgradeMsg, "Forker-Action: upgrade") ||
		!strings.Contains(upgradeMsg, "Forker-From: 0.1.0-old") ||
		!strings.Contains(upgradeMsg, "Forker-Version: 0.2.0-new") {
		t.Fatalf("expected upgrade trailers in commit message, got:\n%s", upgradeMsg)
	}

	// 7. Running upgrade again on same version is a clean no-op.
	afterUpgradeHead := runGit(t, repo, "rev-parse", "HEAD")
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"upgrade", repo}, &out, &errBuf); code != 0 {
		t.Fatalf("noop upgrade failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "当前已是最新版本") {
		t.Fatalf("expected up-to-date message, got:\n%s", out.String())
	}
	if runGit(t, repo, "rev-parse", "HEAD") != afterUpgradeHead {
		t.Fatalf("noop upgrade must not create a commit")
	}
}

func TestSyncPlanSeparatesCandidateBackportAndFullSync(t *testing.T) {
	repo, bare := setupForkRepo(t)
	seed := filepath.Join(filepath.Dir(bare), "seed")
	var out bytes.Buffer
	run := func(want int, args ...string) string {
		t.Helper()
		out.Reset()
		code := Run(append(args, "--repo", repo, "--json"), &out, &out)
		if code != want || !json.Valid(out.Bytes()) {
			t.Fatalf("%v: code %d: %s", args, code, out.String())
		}
		return out.String()
	}
	if Run([]string{"init", repo, "--minimal"}, &out, &out) != 0 {
		t.Fatal(out.String())
	}
	base := runGit(t, repo, "rev-parse", "upstream/main")
	writeFile(t, filepath.Join(repo, ".fork/manifest.yaml"), `schema_version: 2
fork:
  upstream_remote: upstream
  upstream_branch: main
  base_ref: "`+base+`"
patches:
  - id: wrapper
    title: Wrapper
    level: L2
    status: candidate_retire
    load_bearing: true
    rationale: Wrap run
    touches:
      files: [fork/**]
    upstream_deps:
      - target: src/app.py:run
        kind: signature
        expectation: Returns a string
    constraints:
      - rule: MUST
        text: Preserve run
    verification: [test-wrapper]
`)
	writeFile(t, filepath.Join(repo, "fork/wrapper.py"), "import app\n")
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-m", "local wrapper")
	before := runGit(t, repo, "rev-parse", "HEAD")
	writeFile(t, filepath.Join(seed, "README.md"), "upstream only\n")
	runGit(t, seed, "commit", "-am", "notes")
	parent := runGit(t, seed, "rev-parse", "HEAD")
	name := "src/新 入口.py"
	runGit(t, seed, "mv", "src/app.py", name)
	runGit(t, seed, "commit", "-m", "move entry")
	runGit(t, seed, "push", "origin", "main")
	runGit(t, repo, "fetch", "upstream")
	target := runGit(t, repo, "rev-parse", "upstream/main")
	plan := func(args ...string) guard.SyncPlan {
		t.Helper()
		var p guard.SyncPlan
		if err := json.Unmarshal([]byte(run(0, append([]string{"sync-plan"}, args...)...)), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// Restrict the candidate to the documentation-only change. No path hit
	// may exempt a critical feature from the verification inventory.
	indirect := plan("--target", parent)
	if len(indirect.Features) != 1 || len(indirect.Impacts) != 1 || !indirect.Features[0].Candidate {
		t.Fatalf("lost critical feature: %+v", indirect)
	}
	saved := filepath.Join(t.TempDir(), "plan.json")
	writeFile(t, saved, run(0, "sync-plan"))
	p := plan()
	if p.Source != "manifest" || p.FromSHA != base || p.TargetSHA != target || p.TargetInHead || len(p.Changes) != 2 || len(p.Impacts) != 1 || p.Impacts[0].Matches[0] != "upstream_deps: src/app.py" {
		t.Fatalf("%+v", p)
	}
	pick := plan("--pick", target)
	if pick.FromSHA != parent || len(pick.Changes) != 1 || pick.Changes[0].Path != name || pick.Changes[0].OldPath != "src/app.py" {
		t.Fatalf("%+v", pick)
	}
	if runGit(t, repo, "status", "--porcelain") != "" || runGit(t, repo, "rev-parse", "HEAD") != before {
		t.Fatal("plan mutated fork")
	}
	ledger := func(method, validation string) {
		writeFile(t, filepath.Join(repo, ".fork/ledger.yaml"), `schema_version: 2
upstream_branch: main
last_synced_sha: "`+target+`"
sync_runs:
  - id: update
    method: `+method+`
    status: completed
    target_sha: "`+target+`"
    units:
      - ref: main
        status: processed
        semantic_review: passed
        validation: `+validation+"\n")
	}
	ledger("cherry-pick", "passed")
	run(1, "sync-plan")
	ledger("merge", "failed")
	run(1, "check-diff")
	ledger("merge", "passed")
	run(1, "sync-plan")
	writeFile(t, filepath.Join(repo, ".fork/ledger.yaml"), runGit(t, repo, "show", "HEAD:.fork/ledger.yaml")+"\n")
	runGit(t, repo, "merge", "--no-ff", "--no-edit", target)
	if res := run(1, "check-diff", "--strict"); !strings.Contains(res, "上游共同祖先") {
		t.Fatalf("a clean merge still needs review: %s", res)
	}
	ledger("merge", "passed")
	done := plan()
	if !done.TargetInHead || done.Source != "ledger" || done.FromSHA != target || len(done.Changes) != 0 {
		t.Fatalf("%+v", done)
	}
	// A legacy summary is readable, but cannot certify this sync.
	run(1, "check-diff", "--strict")
	after := runGit(t, repo, "rev-parse", "HEAD")
	record := `schema_version: 3
upstream_branch: main
last_synced_sha: "` + target + `"
sync_runs:
  - id: merge-release
    method: merge
    status: completed
    from_sha: "` + base + `"
    target_sha: "` + target + `"
    fork_before_sha: "` + before + `"
    fork_after_sha: "` + after + `"
    units:
      - status: processed
        strategy: BLEND
        conflicts: [src/app.py]
        root_cause: Local integration depended on the old name
        prevention: Use the public adapter
        semantic_review: passed
        validation: passed
    checks:
      custom:
        status: passed
        evidence: wrapper smoke
      upstream:
        status: passed
        evidence: existing upstream suite
      new_features:
        status: not_needed
        evidence: rename only
      coexistence:
        status: passed
        evidence: run with and without the wrapper
    features:
      - id: wrapper
        coverage: none
        action: keep
        reason: no equivalent upstream functionality
        reachability: entry to wrapper to run
        evidence: wrapper comparison
`
	writeLedger := func(body string) { writeFile(t, filepath.Join(repo, ".fork/ledger.yaml"), body) }
	check := func(want int, match string) {
		t.Helper()
		res := run(want, "check-diff", "--strict", "--sync-plan", saved)
		if !strings.Contains(res, match) {
			t.Fatalf("expected %s in %s", match, res)
		}
	}
	writeLedger(record)
	check(0, "passed")
	if plan().ConflictHistory["src/app.py"] != 1 {
		t.Fatal("conflict history missing")
	}
	manual := strings.Replace(record, "strategy: BLEND", "strategy: MANUAL_REVIEW", 1)
	writeLedger(manual)
	check(1, "decision")
	writeLedger(strings.Replace(manual, "        conflicts:", `        decision:
          approved_by: maintainer
          choice: Retain the wrapper
          reference: issue-42
        conflicts:`, 1))
	check(0, "passed")
	writeLedger(strings.Replace(record, "strategy: BLEND", "strategy: BLEND\n        tradeoff: true", 1))
	check(1, "decision")
	writeLedger(strings.Replace(record, "prevention: Use the public adapter", "prevention:", 1))
	check(1, "prevention")
	writeLedger(strings.Replace(record, "status: passed\n        evidence: run with", "status: failed\n        evidence: run with", 1))
	check(1, "coexistence")
	writeLedger(strings.Replace(record, "action: keep", "action: retired", 1))
	check(1, "decision")
	writeLedger(strings.Replace(record, "- id: wrapper", "- id: incorrect", 1))
	check(1, "wrapper")
	writeLedger(record)
	writeFile(t, filepath.Join(repo, "fork/wrapper.py"), "print('stale proof')\n")
	check(1, "fork_after_sha")
	writeFile(t, filepath.Join(repo, "fork/wrapper.py"), "import app\n")
	writeFile(t, filepath.Join(repo, ".fork/gates.yaml"), "delta_policy:\n  max_untracked_upstream_files: bad\n")
	run(1, "check-diff")
}
