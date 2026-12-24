package rules

import (
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
)

func TestParseAndFormatDraft(t *testing.T) {
	rule, err := ParseDraft(permission.ActionAllow, "bash go test ./...")
	if err != nil {
		t.Fatalf("ParseDraft error = %v", err)
	}
	if rule.Action != permission.ActionAllow || rule.Tool != permission.ToolBash || rule.Pattern != "go test ./..." || rule.PatternMode != permission.PatternModeGlob {
		t.Fatalf("unexpected rule: %+v", rule)
	}
	if got := FormatDraft(rule); got != "bash go test ./..." {
		t.Fatalf("FormatDraft = %q", got)
	}

	domainRule, err := ParseDraft(permission.ActionDeny, "web domain:example.com")
	if err != nil {
		t.Fatalf("ParseDraft domain error = %v", err)
	}
	if domainRule.PatternMode != permission.PatternModeDomain || domainRule.Pattern != "example.com" {
		t.Fatalf("unexpected domain rule: %+v", domainRule)
	}
	if got := FormatDraft(domainRule); got != "web domain:example.com" {
		t.Fatalf("FormatDraft(domain) = %q", got)
	}
	if _, err := ParseDraft(permission.ActionAsk, "   "); err == nil {
		t.Fatal("expected empty draft error")
	}
	if _, err := ParseDraft(permission.ActionAsk, "bogus *"); err == nil {
		t.Fatal("expected unknown tool kind error")
	}
}
