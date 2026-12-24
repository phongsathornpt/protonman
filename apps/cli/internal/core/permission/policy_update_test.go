package permission

import "testing"

func TestPolicySetDefaultAndSetRulesAtomic(t *testing.T) {
	policy, err := NewPolicy(Config{Default: ActionAsk, Rules: []Rule{{Action: ActionAllow, Tool: ToolRead, Pattern: "src/**"}}})
	if err != nil {
		t.Fatal(err)
	}
	request := Request{ToolName: "bash", ToolKind: ToolBash, Detail: "go test ./..."}
	if got := policy.Evaluate(request).Action; got != ActionAsk {
		t.Fatalf("initial decision = %v, want ask", got)
	}
	if err := policy.SetDefault(ActionAllow); err != nil {
		t.Fatal(err)
	}
	if got := policy.Evaluate(request).Action; got != ActionAllow {
		t.Fatalf("decision after SetDefault = %v, want allow", got)
	}
	if err := policy.SetDefault(ActionUnknown); err == nil {
		t.Fatal("expected invalid SetDefault error")
	}
	if err := policy.SetRules([]Rule{{Action: ActionDeny, Tool: ToolBash, Pattern: "go test *"}}); err != nil {
		t.Fatal(err)
	}
	if got := policy.Evaluate(request); got.Action != ActionDeny {
		t.Fatalf("decision after SetRules = %#v, want deny", got)
	}
	if rules := policy.Rules(); len(rules) != 1 || rules[0].Action != ActionDeny || rules[0].PatternMode != PatternModeGlob {
		t.Fatalf("rules after SetRules = %#v", rules)
	}
	if err := policy.SetRules([]Rule{{Action: ActionAllow, Tool: "invalid", Pattern: "*"}}); err == nil {
		t.Fatal("expected invalid SetRules error")
	}
	if got := policy.Evaluate(request).Action; got != ActionDeny {
		t.Fatalf("failed SetRules changed policy: %v", got)
	}
}

func TestPolicyEmptyPatternNormalizedAcrossNewAddAndRemove(t *testing.T) {
	rules := []Rule{
		{Action: ActionAllow, Tool: ToolBash, Pattern: ""},
		{Action: ActionAllow, Tool: ToolWeb, Pattern: "", PatternMode: PatternModeDomain},
		{Action: ActionAllow, Tool: ToolMCP, Pattern: ""},
	}
	policy, err := NewPolicy(Config{Default: ActionAsk, Rules: rules})
	if err != nil {
		t.Fatal(err)
	}
	for i, rule := range policy.Rules() {
		if rule.Pattern != "*" {
			t.Fatalf("rule[%d].Pattern = %q, want \"*\"", i, rule.Pattern)
		}
	}
	for _, dup := range rules {
		if err := policy.AddRule(dup); err != nil {
			t.Fatalf("AddRule(%+v) error = %v", dup, err)
		}
	}
	if got := len(policy.Rules()); got != len(rules) {
		t.Fatalf("rules count after duplicate AddRule = %d, want %d", got, len(rules))
	}
	for _, target := range rules {
		if !policy.RemoveRule(target) {
			t.Fatalf("RemoveRule(%+v) = false, want true", target)
		}
	}
	if got := len(policy.Rules()); got != 0 {
		t.Fatalf("rules count after RemoveRule = %d, want 0", got)
	}
}
