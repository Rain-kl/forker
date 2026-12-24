package miniyaml

import (
	"testing"
)

func TestParseManifestSubset(t *testing.T) {
	src := `
schema_version: 2 # trailing comment
fork:
  upstream_remote: upstream
  upstream_branch: main
  base_ref: ""
  extension_root: fork/

patches:
  - id: custom-auth
    title: "SSO 校验: 入口拦截"
    level: L3
    load_bearing: true
    status: active
    tickets: [SEC-1, "SEC-2"]
    rationale: >
      First line
      second line

      new paragraph
    touches:
      files:
        - fork/auth/**
        - src/login.go
      upstream_files: [src/login.go]
    seams:
      - file: src/login.go
        symbol: Login
        kind: call_forward
        note: 'single ''quoted'''
    constraints:
      - rule: MUST_NOT
        text: 不允许绕过 SSO
        pattern: "skip_sso"
`
	raw, err := Parse(src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	root, ok := raw.(map[string]any)
	if !ok {
		t.Fatalf("expected map root, got %T", raw)
	}
	if root["schema_version"] != int64(2) {
		t.Fatalf("schema_version mismatch: %#v", root["schema_version"])
	}
	fork := root["fork"].(map[string]any)
	if fork["base_ref"] != "" {
		t.Fatalf("expected empty string base_ref, got %#v", fork["base_ref"])
	}
	patches := root["patches"].([]any)
	if len(patches) != 1 {
		t.Fatalf("expected 1 patch, got %d", len(patches))
	}
	p := patches[0].(map[string]any)
	if p["title"] != "SSO 校验: 入口拦截" {
		t.Fatalf("unexpected title: %#v", p["title"])
	}
	if p["load_bearing"] != true {
		t.Fatalf("expected true load_bearing")
	}
	wantRationale := "First line second line\nnew paragraph\n"
	if p["rationale"] != wantRationale {
		t.Fatalf("rationale mismatch: got %q want %q", p["rationale"], wantRationale)
	}
	seams := p["seams"].([]any)
	s0 := seams[0].(map[string]any)
	if s0["note"] != "single 'quoted'" {
		t.Fatalf("unexpected single-quoted value: %#v", s0["note"])
	}
}

func TestParseRejectsUnsupportedAndTabs(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"tab indent", "a:\n\tb: 1\n"},
		{"anchor", "a: &ref 1\n"},
		{"alias", "a: *ref\n"},
		{"tag", "a: !!str 1\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse(tc.src); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}
