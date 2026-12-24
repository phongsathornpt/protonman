package runtime

import (
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/cmdpolicy"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/slashview"
)

// TestCmdPolicyMatchesSlashCatalog enforces exact set equality between the
// runtime command policy specs and the slashview completion catalog.
func TestCmdPolicyMatchesSlashCatalog(t *testing.T) {
	catalog := make(map[string]slashview.Command)
	for _, cmd := range slashview.Catalog() {
		catalog[cmd.Name] = cmd
	}
	policySpecs := make(map[string]cmdpolicy.Spec)
	for _, spec := range cmdpolicy.Specs() {
		policySpecs[spec.Name] = spec
		cmd, ok := catalog[spec.Name]
		if !ok {
			t.Errorf("cmdpolicy has %q but slashview.Catalog does not", spec.Name)
			continue
		}
		if cmd.EchoUser != spec.EchoUser {
			t.Errorf("command %q EchoUser mismatch: cmdpolicy=%v slashview=%v", spec.Name, spec.EchoUser, cmd.EchoUser)
		}
	}
	for name := range catalog {
		if _, ok := policySpecs[name]; !ok {
			t.Errorf("slashview.Catalog has %q but cmdpolicy.Specs does not", name)
		}
	}
}
