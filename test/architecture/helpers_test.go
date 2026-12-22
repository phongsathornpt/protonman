package architecture_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

type listedPackage struct {
	ImportPath string
	Imports    []string
}

const modulePath = "github.com/phongsathornpt/protonman"

var (
	packageGraphOnce sync.Once
	packageGraph     map[string]listedPackage
	packageGraphErr  error
)

var (
	desktopWailsGraphOnce sync.Once
	desktopWailsGraph     map[string]listedPackage
	desktopWailsGraphErr  error
)

func assertNoImports(t *testing.T, packages map[string]listedPackage, source string, forbidden []string) {
	t.Helper()
	pkg, ok := packages[source]
	if !ok {
		t.Fatalf("package %s not found", source)
	}
	blocked := make(map[string]struct{}, len(forbidden))
	for _, path := range forbidden {
		blocked[path] = struct{}{}
	}
	for _, imported := range pkg.Imports {
		if _, exists := blocked[imported]; exists {
			t.Errorf("package %s imports forbidden package %s", source, imported)
		}
	}
}

func assertNoImportPrefixes(t *testing.T, packages map[string]listedPackage, sourcePrefix string, forbiddenPrefixes []string) {
	t.Helper()
	foundSource := false
	for importPath, pkg := range packages {
		if !packageWithin(importPath, sourcePrefix) {
			continue
		}
		foundSource = true
		for _, imported := range pkg.Imports {
			for _, forbidden := range forbiddenPrefixes {
				if packageWithin(imported, forbidden) {
					t.Errorf("package %s imports forbidden package %s", importPath, imported)
				}
			}
		}
	}
	if !foundSource {
		t.Fatalf("package family %s not found", sourcePrefix)
	}
}

func assertPackageNoImportPrefixes(t *testing.T, packages map[string]listedPackage, source string, forbiddenPrefixes []string) {
	t.Helper()
	pkg, ok := packages[source]
	if !ok {
		t.Fatalf("package %s not found", source)
	}
	for _, imported := range pkg.Imports {
		for _, forbidden := range forbiddenPrefixes {
			if packageWithin(imported, forbidden) {
				t.Errorf("package %s imports forbidden package %s", source, imported)
			}
		}
	}
}

func packageWithin(importPath, packagePrefix string) bool {
	prefix := strings.TrimSuffix(packagePrefix, "/")
	return importPath == prefix || strings.HasPrefix(importPath, prefix+"/")
}

func listPackages(t *testing.T) map[string]listedPackage {
	t.Helper()
	root := repositoryRoot(t)
	packageGraphOnce.Do(func() {
		packageGraph, packageGraphErr = loadPackages(root)
	})
	if packageGraphErr != nil {
		t.Fatalf("load package graph: %v", packageGraphErr)
	}
	return packageGraph
}

func listDesktopWailsPackages(t *testing.T) map[string]listedPackage {
	t.Helper()
	root := repositoryRoot(t)
	desktopWailsGraphOnce.Do(func() {
		desktopWailsGraph, desktopWailsGraphErr = loadPackageGraph(root, "desktop_wails")
	})
	if desktopWailsGraphErr != nil {
		t.Fatalf("load Wails desktop package graph: %v", desktopWailsGraphErr)
	}
	return desktopWailsGraph
}

// runGoList executes `go list` capturing stderr for diagnostics. Under a
// full-suite parallel run (notably -race ./...) the shared module/build
// caches are heavily contended and a single invocation can fail transiently
// (lock timeouts, resource pressure); retry once after a short pause before
// failing the suite, and always surface the child's stderr so a genuine
// load failure (missing module, broken file) is visible in the output.
//
// GOFLAGS is scrubbed from the child environment: it is the caller's shell
// preference (e.g. -mod=vendor in a developer profile), not a repository
// property, and inheriting it makes the package graph load fail before any
// contract is evaluated. The test pins its own invocation deterministically.
func runGoList(root string, args []string) ([]byte, error) {
	env := make([]string, 0, len(os.Environ()))
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GOFLAGS=") {
			env = append(env, kv)
		}
	}
	var stderr bytes.Buffer
	var output []byte
	var err error
	for attempt := range 2 {
		stderr.Reset()
		cmd := exec.Command("go", args...)
		cmd.Dir = root
		cmd.Env = env
		cmd.Stderr = &stderr
		output, err = cmd.Output()
		if err == nil {
			return output, nil
		}
		if attempt == 0 {
			time.Sleep(2 * time.Second)
		}
	}
	return nil, fmt.Errorf("go list %s: %w (stderr: %s)", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
}

func loadPackages(root string) (map[string]listedPackage, error) {
	return loadPackageGraph(root, "")
}

// loadPackageGraph lists the package graph for the repository. A non-empty tags
// value is passed through as -tags so build-tag gated packages stay visible.
func loadPackageGraph(root string, tags string) (map[string]listedPackage, error) {
	args := []string{"list", "-json"}
	if tags != "" {
		args = append(args, "-tags="+tags)
	}
	args = append(args, "./...")
	output, err := runGoList(root, args)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(strings.NewReader(string(output)))
	packages := map[string]listedPackage{}
	for dec.More() {
		var pkg listedPackage
		if err := dec.Decode(&pkg); err != nil {
			return nil, fmt.Errorf("decode go list output: %w", err)
		}
		sort.Strings(pkg.Imports)
		packages[pkg.ImportPath] = pkg
	}
	return packages, nil
}

func repositoryRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve architecture test path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}
