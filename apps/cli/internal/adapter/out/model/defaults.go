package model

import (
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelcatalog"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
)

// ResolvePrimaryModelDefaults applies built-in provider/model defaults.
func ResolvePrimaryModelDefaults(selection modelconfig.Selection, providers map[string]modelconfig.Provider) (modelconfig.Selection, map[string]modelconfig.Provider) {
	return modelcatalog.ResolvePrimaryModelDefaults(selection, providers)
}
