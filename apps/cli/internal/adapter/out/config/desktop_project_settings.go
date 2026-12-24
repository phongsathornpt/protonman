package config

import "github.com/phongsathornpt/protonman/packages/shared/userstores"

// UserDesktopProjectSettingsStore delegates to the shared preference store so
// CLI and Desktop share one implementation and one cross-process config lock.
type UserDesktopProjectSettingsStore = userstores.UserProjectSettingsStore

// NewUserDesktopProjectSettingsStore returns the shared project settings store.
var NewUserDesktopProjectSettingsStore = userstores.NewUserProjectSettingsStore
