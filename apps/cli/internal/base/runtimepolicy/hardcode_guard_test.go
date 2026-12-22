package runtimepolicy_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestMutableProductLiteralsStayCentralized(t *testing.T) {
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test file")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(currentFile), "..", "..", ".."))
	monoRoot := filepath.Clean(filepath.Join(root, "..", ".."))
	// Standalone packages/proton-sdk cannot import apps/cli, so its OpenAI and
	// Anthropic providers pin their own default API base URLs explicitly here.
	allowed := map[string][]string{
		"PROTONMAN_HOME":               {"packages/shared/envconfig/env.go"},
		"PROTONMAN_TRUST_PROJECT":      {"packages/shared/envconfig/env.go"},
		"PROTONMAN_SESSION_ID":         {"packages/shared/envconfig/env.go"},
		"PROTONMAN_SANDBOX":            {"packages/shared/envconfig/env.go"},
		"PROTONMAN_TELEMETRY":          {"packages/shared/envconfig/env.go"},
		"PROTONMAN_DEBUG_LOG":          {"packages/shared/envconfig/env.go"},
		"PROTONMAN_FORCE_TTY":          {"packages/shared/envconfig/env.go"},
		".protonman":                   {"packages/shared/appdirs/dirs.go"},
		"~/.protonman/config.json":     {"packages/shared/appdirs/dirs.go"},
		"~/.protonman/skills/":         {"packages/shared/appdirs/dirs.go"},
		"~/.protonman/logs/mcp/":       {"packages/shared/appdirs/dirs.go"},
		"todo.md":                      {"apps/cli/internal/core/session/resources.go"},
		"https://protonman.dev/api/v1": {"apps/cli/internal/core/modelconfig/preset.go"},
		"https://opencode.ai/zen/v1":   {"apps/cli/internal/core/modelconfig/preset.go"},
		"https://api.openai.com/v1":    {"apps/cli/internal/core/modelconfig/preset.go", "packages/proton-sdk/provider/openai/provider.go"},
		"https://api.anthropic.com":    {"apps/cli/internal/core/modelconfig/preset.go", "packages/proton-sdk/provider/anthropic/provider.go"},
	}

	for _, dir := range []string{"apps/cli/cmd", "apps/cli/internal", "apps/desktop/cmd", "apps/desktop/internal", "packages/shared", "packages/proton-sdk"} {
		walkProductionGoFiles(t, filepath.Join(monoRoot, dir), func(path string, value string) {
			rel, err := filepath.Rel(monoRoot, path)
			if err != nil {
				t.Fatal(err)
			}
			rel = filepath.ToSlash(rel)
			if strings.Contains(value, "Protonman/1.0") {
				t.Errorf("legacy User-Agent hardcode in %s: %q", rel, value)
			}
			if want, guarded := allowed[value]; guarded && !slices.Contains(want, rel) {
				t.Errorf("mutable product literal %q escaped %v into %s", value, want, rel)
			}
		})
	}
}

func walkProductionGoFiles(t *testing.T, root string, visit func(path, value string)) {
	t.Helper()
	set := token.NewFileSet()
	err := filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(set, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			lit, ok := node.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			if value, err := strconv.Unquote(lit.Value); err == nil {
				visit(path, value)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLowConcurrencyPolicyDoesNotEscapeRuntimePolicy(t *testing.T) {
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test file")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(currentFile), "..", "..", ".."))
	path := filepath.Join(root, "internal", "adapter", "out", "model", "low_concurrency_mode.go")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	for _, forbidden := range []string{
		"LowConcurrencyPolicy{",
		"time.Millisecond",
		"time.Second",
		"time.Minute",
	} {
		if strings.Contains(source, forbidden) {
			t.Fatalf("low-concurrency product policy escaped runtimepolicy into %s: %q", filepath.ToSlash(path), forbidden)
		}
	}
}
