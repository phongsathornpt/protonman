package releasever

import "testing"

func TestNormalizeAndValidateTag(t *testing.T) {
	if got := NormalizeTag(" 1.2.3 "); got != "v1.2.3" {
		t.Fatalf("NormalizeTag = %q, want v1.2.3", got)
	}
	if got := NormalizeTag(""); got != "" {
		t.Fatalf("NormalizeTag empty = %q", got)
	}
	for _, valid := range []string{"v1.2.3", "1.2.3", "v0.0.14-rc.1"} {
		if _, err := ValidateTag(valid); err != nil {
			t.Errorf("ValidateTag(%q) unexpected error: %v", valid, err)
		}
	}
	for _, invalid := range []string{"", "dev", "latest", "v1.2", "v1.2.3-", "1.2.3/foo"} {
		if _, err := ValidateTag(invalid); err == nil {
			t.Errorf("ValidateTag(%q) expected error", invalid)
		}
	}
}

func TestIsReleaseAndPrerelease(t *testing.T) {
	for _, nonRelease := range []string{"dev", "", "abc1234", "0.0.14-dirty", "0.0.14-3-g1a2b3c4", "0.0.14-3-g1a2b3c4-dirty"} {
		if IsRelease(nonRelease) {
			t.Errorf("IsRelease(%q) = true, want false", nonRelease)
		}
	}
	for _, release := range []string{"0.0.14", "v0.0.14", "1.2.3-rc.1"} {
		if !IsRelease(release) {
			t.Errorf("IsRelease(%q) = false, want true", release)
		}
	}
	if !IsPrerelease("v1.0.0-rc.1") || IsPrerelease("v1.0.0") {
		t.Fatal("IsPrerelease mismatch")
	}
}

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.2.3", "v1.2.3", 0},
		{"1.2.3", "1.2.4", -1},
		{"1.3.0", "1.2.9", 1},
		{"2.0.0", "1.9.9", 1},
		{"1.2.3-rc.1", "1.2.3", -1},
		{"1.2.3-rc.1", "1.2.3-rc.2", -1},
		{"1.2.3-rc.2", "1.2.3-rc.10", -1},
		{"1.2.3", "1.2.3-rc.1", 1},
	}
	for _, tc := range cases {
		if got := Compare(tc.a, tc.b); got != tc.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}
