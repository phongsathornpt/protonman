package architecture_test

import "testing"

type layerContract struct {
	name              string
	packagePrefix     string
	forbiddenPrefixes []string
}

func TestLayerDependencyContract(t *testing.T) {
	packages := listPackages(t)
	contracts := []layerContract{
		{
			name:          "proton-sdk is independent from apps and shared modules",
			packagePrefix: sdkModulePath,
			forbiddenPrefixes: []string{
				modulePath + "/internal",
				modulePath + "/cmd",
				"github.com/phongsathornpt/protonman/apps/desktop",
				sharedModulePath,
			},
		},
		{
			name:          "base is the innermost internal layer",
			packagePrefix: modulePath + "/internal/base",
			forbiddenPrefixes: []string{
				modulePath + "/internal",
				modulePath + "/cmd",
			},
		},
		{
			name:          "core does not depend on outer application layers",
			packagePrefix: modulePath + "/internal/core",
			forbiddenPrefixes: []string{
				modulePath + "/internal/app",
				modulePath + "/internal/engine",
				modulePath + "/internal/feature",
				modulePath + "/internal/adapter",
				modulePath + "/cmd",
			},
		},
		{
			name:          "application does not depend on concrete adapters",
			packagePrefix: modulePath + "/internal/app",
			forbiddenPrefixes: []string{
				modulePath + "/internal/adapter",
				modulePath + "/cmd",
			},
		},
		{
			name:          "OpenAI provider depends on SDK contracts, not the use cases",
			packagePrefix: sdkModulePath + "/provider/openai",
			forbiddenPrefixes: []string{
				sdkModulePath + "/usecase",
			},
		},
		{
			name:          "Anthropic provider depends on SDK contracts, not the use cases",
			packagePrefix: sdkModulePath + "/provider/anthropic",
			forbiddenPrefixes: []string{
				sdkModulePath + "/usecase",
			},
		},
	}

	for _, contract := range contracts {
		contract := contract
		t.Run(contract.name, func(t *testing.T) {
			assertNoImportPrefixes(t, packages, contract.packagePrefix, contract.forbiddenPrefixes)
		})
	}
}

// TestSDKHasNoFacadePackage pins the facade removal: no package may import the
// former root facade, and the facade package itself must not exist.
func TestSDKHasNoFacadePackage(t *testing.T) {
	packages := listPackages(t)
	for importPath, pkg := range packages {
		if importPath == sdkModulePath {
			t.Errorf("facade package %s must not exist; depend on domain, port, or usecase directly", importPath)
			continue
		}
		for _, imported := range pkg.Imports {
			if imported == sdkModulePath {
				t.Errorf("package %s imports the removed SDK facade; depend on domain, port, or usecase directly", importPath)
			}
		}
	}
}

func TestSDKLayerDependencyDirection(t *testing.T) {
	packages := listPackages(t)
	assertNoImportPrefixes(t, packages, sdkModulePath+"/domain", []string{
		sdkModulePath + "/port",
		sdkModulePath + "/usecase",
		sdkModulePath + "/provider",
		sdkModulePath + "/internal",
	})
	assertNoImportPrefixes(t, packages, sdkModulePath+"/port", []string{
		sdkModulePath + "/usecase",
		sdkModulePath + "/provider",
		sdkModulePath + "/internal",
	})
	assertNoImportPrefixes(t, packages, sdkModulePath+"/usecase", []string{
		sdkModulePath + "/provider",
		sdkModulePath + "/internal/providerutil",
	})
}
