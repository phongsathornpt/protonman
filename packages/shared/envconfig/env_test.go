package envconfig

import "testing"

func TestValueAndDirectValueTrimWhitespace(t *testing.T) {
	const name = "PROTONMAN_TEST_ENVCONFIG_VALUE"
	t.Setenv(name, "  hello  ")
	if got := Value(name); got != "hello" {
		t.Fatalf("Value() = %q, want %q", got, "hello")
	}
	if got := DirectValue(name); got != "hello" {
		t.Fatalf("DirectValue() = %q, want %q", got, "hello")
	}
}

func TestTruthyAndBool(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{"", false},
		{"   ", false},
		{"0", false},
		{"false", false},
		{"no", false},
		{"off", false},
		{"1", true},
		{"true", true},
		{"TRUE", true},
		{" Yes ", true},
		{"on", true},
	} {
		if got := Truthy(tc.raw); got != tc.want {
			t.Errorf("Truthy(%q) = %v, want %v", tc.raw, got, tc.want)
		}
		const name = "PROTONMAN_TEST_ENVCONFIG_BOOL"
		t.Setenv(name, tc.raw)
		if got := Bool(name); got != tc.want {
			t.Errorf("Bool(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}
