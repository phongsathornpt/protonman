package architecture_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type listedPkg struct {
	ImportPath string
	Imports    []string
}

func desktopRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func listDesktopPackages(t *testing.T) map[string]listedPkg {
	t.Helper()
	cmd := exec.Command("go", "list", "-json", "-tags=desktop_mygo", "./...")
	cmd.Dir = desktopRoot(t)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list desktop (desktop_mygo): %v", err)
	}
	dec := json.NewDecoder(strings.NewReader(string(out)))
	pkgs := map[string]listedPkg{}
	for dec.More() {
		var p listedPkg
		if err := dec.Decode(&p); err != nil {
			t.Fatal(err)
		}
		pkgs[p.ImportPath] = p
	}
	return pkgs
}

func TestSharedControllerDoesNotImportUI(t *testing.T) {
	pkgs := listDesktopPackages(t)
	const ctrlPrefix = "github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	found := false
	for path, pkg := range pkgs {
		if path != ctrlPrefix && !strings.HasPrefix(path, ctrlPrefix+"/") {
			continue
		}
		found = true
		for _, imp := range pkg.Imports {
			if strings.Contains(imp, "/apps/desktop/internal/mygoui") ||
				strings.HasPrefix(imp, "github.com/egoist/mygo") ||
				strings.HasPrefix(imp, "github.com/lobehub/lobe-mygo") ||
				strings.HasPrefix(imp, "github.com/wailsapp/wails") {
				t.Errorf("controller package %s imports UI package %s", path, imp)
			}
		}
	}
	if !found {
		t.Fatalf("package %s missing", ctrlPrefix)
	}
}

func TestDesktopViewRemainsFrameworkNeutral(t *testing.T) {
	pkgs := listDesktopPackages(t)
	const dvPrefix = "github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
	found := false
	for path, pkg := range pkgs {
		if path != dvPrefix && !strings.HasPrefix(path, dvPrefix+"/") {
			continue
		}
		found = true
		for _, imp := range pkg.Imports {
			if strings.Contains(imp, "/apps/desktop/internal/mygoui") ||
				strings.HasPrefix(imp, "github.com/egoist/mygo") ||
				strings.HasPrefix(imp, "github.com/lobehub/lobe-mygo") ||
				strings.HasPrefix(imp, "github.com/wailsapp/wails") ||
				strings.HasPrefix(imp, "github.com/a-h/templ") ||
				strings.HasPrefix(imp, "github.com/yuin/goldmark") ||
				imp == "net/http" {
				t.Errorf("desktopview package %s imports forbidden package %s", path, imp)
			}
		}
	}
	if !found {
		t.Fatalf("package %s missing", dvPrefix)
	}
}

func TestDesktopProductionFilesStayWithinStructuralBudget(t *testing.T) {
	root := desktopRoot(t)
	const defaultMaxFileLines = 1200
	for _, relDir := range []string{
		filepath.Join("internal", "controller"),
		filepath.Join("internal", "desktopview"),
		filepath.Join("internal", "mygoui"),
	} {
		dir := filepath.Join(root, relDir)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read %s: %v", relDir, err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			data, readErr := os.ReadFile(filepath.Join(dir, entry.Name()))
			if readErr != nil {
				t.Fatalf("read %s/%s: %v", relDir, entry.Name(), readErr)
			}
			lines := strings.Count(string(data), "\n")
			if lines > defaultMaxFileLines {
				t.Errorf("%s/%s has %d lines (budget %d); split cohesive ownership into focused files instead of growing hubs", relDir, entry.Name(), lines, defaultMaxFileLines)
			}
		}
	}
}

func TestDesktopDoesNotDependOnCLIOrSDK(t *testing.T) {
	pkgs := listDesktopPackages(t)
	for path, pkg := range pkgs {
		for _, imp := range pkg.Imports {
			if strings.HasPrefix(imp, "github.com/phongsathornpt/protonman/apps/cli") ||
				strings.HasPrefix(imp, "github.com/phongsathornpt/protonman/packages/proton-sdk") {
				t.Errorf("desktop package %s imports forbidden package %s", path, imp)
			}
		}
	}
	goMod, err := os.ReadFile(filepath.Join(desktopRoot(t), "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{
		"charm.land/bubbletea",
		"charm.land/lipgloss",
		"charm.land/bubbles",
		"proton-sdk",
		"github.com/wailsapp/wails",
		"github.com/a-h/templ",
		"github.com/yuin/goldmark",
		"github.com/lobehub/lobe-mygo",
	} {
		if strings.Contains(string(goMod), forbidden) {
			t.Errorf("apps/desktop/go.mod must not require %s", forbidden)
		}
	}
}
