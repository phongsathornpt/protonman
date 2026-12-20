package acp

// legacyExtensionMethods maps pre-1.38 Protonman extension method names to
// their spec-compliant underscore-prefixed names. Servers accept both during
// migration; new clients use only the underscore form.
var legacyExtensionMethods = map[string]string{
	"protonman/session/context":             methodSessionContext,
	"protonman/session/memory":              methodSessionMemory,
	"protonman/session/memory/forget":       methodSessionMemoryForget,
	"protonman/session/skills":              methodSessionSkills,
	"protonman/session/skills/toggle":       methodSessionSkillsToggle,
	"protonman/session/runtime":             methodSessionRuntime,
	"protonman/session/models":              methodSessionModels,
	"protonman/session/set_model":           methodSessionSetModel,
	"protonman/session/set_reasoning":       methodSessionSetReasoning,
	"protonman/session/set_low_concurrency": methodSessionSetLowConcurrency,
	"protonman/session/set_permission_mode": methodSessionSetPermissionMode,
	"protonman/providers/list":              methodProvidersList,
	"protonman/providers/save":              methodProvidersSave,
	"protonman/providers/delete":            methodProvidersDelete,
	"protonman/providers/models":            methodProvidersModels,
	"protonman/permissions/get":             methodPermissionsGet,
	"protonman/permissions/save":            methodPermissionsSave,
}

func canonicalMethodName(method string) string {
	if canonical, ok := legacyExtensionMethods[method]; ok {
		return canonical
	}
	return method
}
