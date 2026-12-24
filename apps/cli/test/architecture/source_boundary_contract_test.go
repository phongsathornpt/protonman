package architecture_test

import "testing"

func TestInboundAdaptersDoNotPerformConfigPersistence(t *testing.T) {
	configImport := modulePath + "/internal/adapter/out/config"
	// Every CLI inbound adapter is listed explicitly. The build-tag gated Wails
	// desktop module is enforced separately by apps/desktop/test/architecture.
	for _, adapter := range []string{
		"internal/adapter/in/tui",
		"internal/adapter/in/acp",
		"internal/adapter/in/headless",
	} {
		assertNoImportedPackageCallPrefixes(
			t,
			adapter,
			configImport,
			[]string{"Load", "Save", "Delete"},
			false,
			adapter+" performs config persistence directly",
		)
	}
}

func TestInboundAdaptersDoNotPerformProviderDiscoveryDirectly(t *testing.T) {
	for _, adapter := range []string{
		"internal/adapter/in/tui",
		"internal/adapter/in/acp",
		"internal/adapter/in/headless",
	} {
		assertNoImportedPackageCallPrefixes(
			t,
			adapter,
			modulePath+"/internal/adapter/out/model",
			[]string{"FetchProviderModels"},
			true,
			adapter+" performs provider discovery directly",
		)
	}
}

func TestApplicationDoesNotExposeAgentCoordinatorEscapeHatch(t *testing.T) {
	assertNoMethod(
		t,
		"internal/app",
		"Agents",
		"Coordinator",
		true,
		"application exposes concrete agent coordinator escape hatch",
	)
}
