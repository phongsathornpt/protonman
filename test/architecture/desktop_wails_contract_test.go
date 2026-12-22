package architecture_test

import (
	"strings"
	"testing"
)

const (
	desktopWailsPrefix    = modulePath + "/internal/adapter/in/desktop/wails"
	desktopControllerPath = modulePath + "/internal/adapter/in/desktop/controller"
	desktopWailsCmd       = modulePath + "/cmd/protonman-desktop-wails"
)

func desktopWailsPackages(t *testing.T) map[string]listedPackage {
	t.Helper()
	packages := listDesktopWailsPackages(t)
	selected := make(map[string]listedPackage)
	for importPath, pkg := range packages {
		if importPath == desktopWailsPrefix ||
			strings.HasPrefix(importPath, desktopWailsPrefix+"/") ||
			importPath == desktopWailsCmd {
			selected[importPath] = pkg
		}
	}
	if _, ok := selected[desktopWailsCmd]; !ok {
		t.Fatalf("Wails desktop composition root %s missing from desktop_wails package graph", desktopWailsCmd)
	}
	if _, ok := selected[desktopWailsPrefix]; !ok {
		t.Fatalf("Wails desktop adapter %s missing from desktop_wails package graph", desktopWailsPrefix)
	}
	return selected
}

func TestDesktopWailsPackagesStayVisibleToGuards(t *testing.T) {
	packages := desktopWailsPackages(t)
	if len(packages) < 6 {
		t.Fatalf("Wails desktop package graph collapsed to %d packages; feature view tree is no longer reachable", len(packages))
	}
	for importPath := range packages {
		if importPath == desktopWailsCmd || importPath == desktopWailsPrefix {
			continue
		}
		if !strings.HasPrefix(importPath, desktopWailsPrefix+"/") {
			t.Errorf("desktop package %s matched Wails prefix but sits outside the frontend tree", importPath)
		}
	}
}

func TestDesktopWailsUsesApplicationBoundary(t *testing.T) {
	packages := desktopWailsPackages(t)
	assertNoImportPrefixes(t, packages, desktopWailsPrefix, []string{
		modulePath + "/internal/engine/turn",
		modulePath + "/internal/core/session",
		modulePath + "/internal/adapter/out/sessionfs",
		modulePath + "/internal/feature/project",
		"gioui.org",
	})
	for importPath, pkg := range packages {
		if importPath == desktopWailsCmd {
			continue
		}
		for _, imported := range pkg.Imports {
			if packageWithin(imported, modulePath+"/internal/adapter/out/") &&
				imported != modulePath+"/internal/adapter/out/acpclient" {
				t.Errorf("Wails desktop package %s imports unexpected driven adapter %s", importPath, imported)
			}
		}
	}
}

func TestDesktopControllerOnlyDependsOnACPClient(t *testing.T) {
	packages := listDesktopWailsPackages(t)
	pkg, ok := packages[desktopControllerPath]
	if !ok {
		t.Fatalf("shared desktop controller %s missing from desktop_wails package graph", desktopControllerPath)
	}
	for _, imported := range pkg.Imports {
		if packageWithin(imported, modulePath+"/internal/adapter/out/") &&
			imported != modulePath+"/internal/adapter/out/acpclient" {
			t.Errorf("desktop controller imports unexpected driven adapter %s", imported)
		}
	}
	for _, forbidden := range []string{
		modulePath + "/internal/engine/turn",
		modulePath + "/internal/core/session",
		modulePath + "/internal/adapter/out/sessionfs",
		modulePath + "/internal/feature/project",
	} {
		for _, imported := range pkg.Imports {
			if packageWithin(imported, forbidden) {
				t.Errorf("desktop controller imports forbidden package %s", imported)
			}
		}
	}
}

func TestSharedControllerDoesNotImportWails(t *testing.T) {
	packages := listDesktopWailsPackages(t)
	pkg, ok := packages[desktopControllerPath]
	if !ok {
		t.Fatalf("shared desktop controller %s missing from desktop_wails package graph", desktopControllerPath)
	}
	for _, imported := range pkg.Imports {
		if imported == desktopWailsPrefix || strings.HasPrefix(imported, desktopWailsPrefix+"/") || strings.HasPrefix(imported, "github.com/wailsapp/wails") {
			t.Errorf("shared desktop controller imports Wails presentation package %s", imported)
		}
	}
}
