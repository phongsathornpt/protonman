package architecture_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTUIFacadeOnlyDependsOnRuntime(t *testing.T) {
	packages := listPackages(t)
	root := modulePath + "/internal/adapter/in/tui"
	pkg, ok := packages[root]
	if !ok {
		t.Fatalf("package %s not found", root)
	}
	allowed := modulePath + "/internal/adapter/in/tui/runtime"
	for _, imported := range pkg.Imports {
		if strings.HasPrefix(imported, modulePath+"/") && imported != allowed {
			t.Errorf("TUI facade imports %s; only runtime package is allowed", imported)
		}
	}
}

func TestTUIViewArchitectureContract(t *testing.T) {
	root := repositoryRoot(t)
	viewRoot := filepath.Join(root, "internal", "adapter", "in", "tui", "view")
	entries, err := os.ReadDir(viewRoot)
	if err != nil {
		t.Fatalf("read TUI view root: %v", err)
	}
	allowedViews := map[string]bool{
		"history":      true,
		"mentionview":  true,
		"pane":         true,
		"presentation": true,
		"slashview":    true,
		"style":        true,
		"textview":     true,
		"toolview":     true,
	}
	for _, entry := range entries {
		if !entry.IsDir() || !allowedViews[entry.Name()] {
			t.Errorf("unexpected TUI view entry %s", entry.Name())
		}
	}

	packages := listPackages(t)
	assertNoImportPrefixes(t, packages, modulePath+"/internal/adapter/in/tui/view", []string{
		modulePath + "/internal/adapter/in/tui/state",
		modulePath + "/internal/adapter/in/tui/runtime",
		modulePath + "/internal/app",
		modulePath + "/internal/adapter/out",
		modulePath + "/internal/platform",
		modulePath + "/internal/engine",
	})
	assertNoImportsByPrefix(t, packages, modulePath+"/internal/adapter/in/tui/view", []string{"os", "os/exec"})
}

func assertNoImportsByPrefix(t *testing.T, packages map[string]listedPackage, pkgPrefix string, forbidden []string) {
	t.Helper()
	forbiddenSet := make(map[string]bool, len(forbidden))
	for _, item := range forbidden {
		forbiddenSet[item] = true
	}
	for importPath, pkg := range packages {
		if importPath != pkgPrefix && !strings.HasPrefix(importPath, pkgPrefix+"/") {
			continue
		}
		for _, imported := range pkg.Imports {
			if forbiddenSet[imported] {
				t.Errorf("package %s imports forbidden package %s", importPath, imported)
			}
		}
	}
}

func TestTUIStateLayerContract(t *testing.T) {
	packages := listPackages(t)
	statePrefix := modulePath + "/internal/adapter/in/tui/state"
	assertNoImportPrefixes(t, packages, statePrefix, []string{
		modulePath + "/internal/adapter/in/tui/view",
		modulePath + "/internal/adapter/in/tui/runtime",
		modulePath + "/internal/adapter/out",
		modulePath + "/internal/engine",
	})
	assertNoImportsByPrefix(t, packages, statePrefix, []string{"os", "os/exec"})
}

func TestTUICmdPolicyDoesNotImportView(t *testing.T) {
	packages := listPackages(t)
	assertNoImportPrefixes(t, packages, modulePath+"/internal/adapter/in/tui/runtime/cmdpolicy", []string{
		modulePath + "/internal/adapter/in/tui/view",
	})
}

func TestTUISubpackagesNeverImportPresentationRoot(t *testing.T) {
	packages := listPackages(t)
	root := modulePath + "/internal/adapter/in/tui"
	prefix := root + "/"
	for pkgPath, pkg := range packages {
		if !strings.HasPrefix(pkgPath, prefix) {
			continue
		}
		for _, imported := range pkg.Imports {
			if imported == root {
				t.Errorf("TUI subpackage %s imports parent presentation package %s", pkgPath, imported)
			}
		}
	}
}

func TestTUIPaneDoesNotOwnApplicationServices(t *testing.T) {
	packages := listPackages(t)
	prefix := modulePath + "/internal/adapter/in/tui/view/pane/"
	for pkgPath := range packages {
		if !strings.HasPrefix(pkgPath, prefix) {
			continue
		}
		assertPackageNoImportPrefixes(t, packages, pkgPath, []string{
			modulePath + "/internal/adapter/in/tui/state",
			modulePath + "/internal/adapter/out/config",
			modulePath + "/internal/app",
			modulePath + "/internal/engine/turn",
			sharedModulePath + "/appdirs",
		})
		assertNoImports(t, packages, pkgPath, []string{
			modulePath + "/internal/adapter/in/tui",
			"os",
			"os/exec",
		})
	}
}

func TestTUISlashViewDoesNotOwnRuntimeState(t *testing.T) {
	packages := listPackages(t)
	pkgPath := modulePath + "/internal/adapter/in/tui/view/slashview"
	pkg, ok := packages[pkgPath]
	if !ok {
		t.Fatalf("package %s not found", pkgPath)
	}
	allowed := map[string]bool{
		modulePath + "/internal/adapter/in/tui/view/style":    true,
		modulePath + "/internal/adapter/in/tui/view/textview": true,
		sharedModulePath + "/strutil":                         true,
		modulePath + "/internal/core/tool":                    true,
	}
	for _, imported := range pkg.Imports {
		if (strings.HasPrefix(imported, modulePath+"/internal/") || strings.HasPrefix(imported, sharedModulePath+"/")) && !allowed[imported] {
			t.Errorf("TUI slashview imports forbidden runtime package %s", imported)
		}
	}
}

func TestTUIMentionViewDoesNotOwnRuntimeState(t *testing.T) {
	packages := listPackages(t)
	pkgPath := modulePath + "/internal/adapter/in/tui/view/mentionview"
	pkg, ok := packages[pkgPath]
	if !ok {
		t.Fatalf("package %s not found", pkgPath)
	}
	allowed := map[string]bool{
		modulePath + "/internal/adapter/in/tui/view/style":    true,
		modulePath + "/internal/adapter/in/tui/view/textview": true,
		sharedModulePath + "/strutil":                         true,
		modulePath + "/internal/core/agentprofile":            true,
		modulePath + "/internal/core/tool":                    true,
	}
	for _, imported := range pkg.Imports {
		if (strings.HasPrefix(imported, modulePath+"/internal/") || strings.HasPrefix(imported, sharedModulePath+"/")) && !allowed[imported] {
			t.Errorf("TUI mentionview imports forbidden runtime package %s", imported)
		}
	}
}

func TestTUIHistoryDependsOnlyOnPresentationAndDomainLeaves(t *testing.T) {
	packages := listPackages(t)
	pkgPath := modulePath + "/internal/adapter/in/tui/view/history"
	pkg, ok := packages[pkgPath]
	if !ok {
		t.Fatalf("package %s not found", pkgPath)
	}
	allowed := map[string]bool{
		modulePath + "/internal/adapter/in/tui/view/style":    true,
		modulePath + "/internal/adapter/in/tui/view/textview": true,
		modulePath + "/internal/adapter/in/tui/view/toolview": true,
		sharedModulePath + "/strutil":                         true,
		modulePath + "/internal/core/tool":                    true,
		modulePath + "/internal/feature/agent":                true,
	}
	for _, imported := range pkg.Imports {
		if (strings.HasPrefix(imported, modulePath+"/internal/") || strings.HasPrefix(imported, sharedModulePath+"/")) && !allowed[imported] {
			t.Errorf("TUI history imports forbidden application package %s", imported)
		}
	}
}

func TestTUIToolViewDoesNotDependOnPresentationRoot(t *testing.T) {
	packages := listPackages(t)
	assertNoImports(t, packages, modulePath+"/internal/adapter/in/tui/view/toolview", []string{
		modulePath + "/internal/adapter/in/tui",
		modulePath + "/internal/app",
		modulePath + "/internal/engine/turn",
	})
}

func TestTUIDiagnosticDoesNotDependOnPresentationRoot(t *testing.T) {
	packages := listPackages(t)
	assertNoImports(t, packages, modulePath+"/internal/adapter/in/tui/runtime/diagnostic", []string{
		modulePath + "/internal/adapter/in/tui",
		modulePath + "/internal/adapter/in/tui/view/history",
		modulePath + "/internal/adapter/in/tui/view/pane",
	})
}

func TestTUIRuntimePanesSubpackagesStayPure(t *testing.T) {
	packages := listPackages(t)
	panesPrefix := modulePath + "/internal/adapter/in/tui/runtime/panes"
	assertNoImportPrefixes(t, packages, panesPrefix, []string{
		modulePath + "/internal/adapter/in/tui/view",
		modulePath + "/internal/adapter/out",
	})
	assertNoImportsByPrefix(t, packages, panesPrefix, []string{"os", "os/exec"})
}

func TestTUIStyleAndTextViewDependenciesStayAcyclic(t *testing.T) {
	packages := listPackages(t)
	stylePath := modulePath + "/internal/adapter/in/tui/view/style"
	textPath := modulePath + "/internal/adapter/in/tui/view/textview"

	stylePkg, ok := packages[stylePath]
	if !ok {
		t.Fatalf("package %s not found", stylePath)
	}
	for _, imported := range stylePkg.Imports {
		if strings.HasPrefix(imported, modulePath+"/internal/") || strings.HasPrefix(imported, modulePath+"/cmd/") {
			t.Errorf("TUI style leaf imports application package %s", imported)
		}
	}

	textPkg, ok := packages[textPath]
	if !ok {
		t.Fatalf("package %s not found", textPath)
	}
	for _, imported := range textPkg.Imports {
		if imported == stylePath || imported == modulePath+"/internal/base/diffutil" {
			continue
		}
		if strings.HasPrefix(imported, modulePath+"/internal/") || strings.HasPrefix(imported, modulePath+"/cmd/") {
			t.Errorf("TUI textview imports forbidden application package %s", imported)
		}
	}
}

func TestTUIExecViewIsRemoved(t *testing.T) {
	packages := listPackages(t)
	for _, removed := range []string{
		modulePath + "/internal/adapter/in/tui/view/execview",
		modulePath + "/internal/adapter/in/tui/view/diagnostic",
		modulePath + "/internal/adapter/in/tui/view/pane/todo",
		modulePath + "/internal/adapter/in/tui/runtime/projectconfig",
		modulePath + "/internal/adapter/in/tui/runtime/modelcatalog",
		modulePath + "/internal/adapter/in/tui/runtime/conversation",
	} {
		if _, ok := packages[removed]; ok {
			t.Errorf("removed package %s must not reappear", removed)
		}
	}
}

func TestTUIDoesNotImportOutboundToolCallOrAppDirs(t *testing.T) {
	packages := listPackages(t)
	assertNoImportPrefixes(t, packages, modulePath+"/internal/adapter/in/tui", []string{
		modulePath + "/internal/adapter/out",
		modulePath + "/internal/engine/toolcall",
		sharedModulePath + "/appdirs",
	})
}

func TestTUIDoesNotControlAgentCoordinatorDirectly(t *testing.T) {
	assertNoCallsThroughField(t, "internal/adapter/in/tui", "coordinator", false, "TUI controls agent coordinator directly")
}

func TestTUIRuntimeSubpackagesDoNotImportRuntimeRoot(t *testing.T) {
	packages := listPackages(t)
	runtimeRoot := modulePath + "/internal/adapter/in/tui/runtime"
	for importPath, pkg := range packages {
		if !strings.HasPrefix(importPath, runtimeRoot+"/") {
			continue
		}
		for _, imported := range pkg.Imports {
			if imported == runtimeRoot {
				t.Errorf("TUI runtime subpackage %s must not import root runtime package %s; keep dependencies flowing from orchestration shell into focused ownership packages", importPath, runtimeRoot)
			}
		}
	}
}

func TestTUIRuntimeRootStaysWithinStructuralBudget(t *testing.T) {
	root := repositoryRoot(t)
	runtimeRoot := filepath.Join(root, "internal", "adapter", "in", "tui", "runtime")
	entries, err := os.ReadDir(runtimeRoot)
	if err != nil {
		t.Fatalf("read TUI runtime root: %v", err)
	}
	const maxProductionFiles = 32
	productionFiles := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		productionFiles++
	}
	if productionFiles > maxProductionFiles {
		t.Fatalf("TUI runtime root has %d production files; structural budget is %d; extract ownership into focused subpackages instead of growing the root", productionFiles, maxProductionFiles)
	}

	const defaultMaxFileLines = 1200
	fileLineCeilings := map[string]int{
		"panes.go": 1472,
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		data, readErr := os.ReadFile(filepath.Join(runtimeRoot, entry.Name()))
		if readErr != nil {
			t.Fatalf("read %s: %v", entry.Name(), readErr)
		}
		lines := strings.Count(string(data), "\n")
		limit := defaultMaxFileLines
		if override, ok := fileLineCeilings[entry.Name()]; ok {
			limit = override
		}
		if lines > limit {
			t.Errorf("TUI runtime file %s has %d lines (budget %d); extract ownership into runtime subpackages instead of growing root files", entry.Name(), lines, limit)
		}
	}
}

func TestTUIWidthAccountingUsesTextView(t *testing.T) {
	root := repositoryRoot(t)
	tuiRoot := filepath.Join(root, "internal", "adapter", "in", "tui")
	forbidden := []string{"ansi.StringWidth(", "ansi.StringWidthWc(", "lipgloss.Width(", "runewidth."}
	exempt := map[string]bool{
		filepath.Join("view", "style", "brand.go"): true,
	}
	err := filepath.WalkDir(tuiRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return walkErr
		}
		rel, _ := filepath.Rel(tuiRoot, path)
		if strings.HasPrefix(rel, filepath.Join("view", "textview")+string(filepath.Separator)) || exempt[rel] {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		src := string(data)
		for _, needle := range forbidden {
			if strings.Contains(src, needle) {
				t.Errorf("TUI file %s calls %s directly; use textview.Width so DEC mode 2027 and Thai width accounting stay consistent", rel, needle)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
