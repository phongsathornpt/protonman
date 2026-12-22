package sandbox

import (
	"net"
	"testing"
)

func TestParseNameAliases(t *testing.T) {
	cases := map[string]Name{
		"off":       NameOff,
		"workspace": NameWorkspace,
		"read-only": NameReadOnly,
		"readonly":  NameReadOnly,
		"strict":    NameStrict,
	}
	for input, want := range cases {
		got, err := ParseName(input)
		if err != nil {
			t.Fatalf("ParseName(%q) error = %v", input, err)
		}
		if got != want {
			t.Fatalf("ParseName(%q) = %s, want %s", input, got, want)
		}
	}
	if _, err := ParseName("custom"); err == nil {
		t.Fatal("ParseName(custom) error = nil, want invalid")
	}
	// Empty string must fail closed: operators opt out explicitly with "off".
	if _, err := ParseName(""); err == nil {
		t.Fatal("ParseName(\"\") error = nil, want invalid")
	}
}

func TestParseOriginRejectsIPAndPath(t *testing.T) {
	if _, err := ParseOrigin("https://example.com"); err != nil {
		t.Fatalf("valid origin error = %v", err)
	}
	for _, raw := range []string{
		"https://127.0.0.1",
		"https://example.com/secret",
		"ftp://example.com",
		"",
	} {
		if _, err := ParseOrigin(raw); err == nil {
			t.Fatalf("ParseOrigin(%q) error = nil", raw)
		}
	}
}

func TestNetworkPolicyAllowURL(t *testing.T) {
	blocked := NetworkPolicy{Mode: NetworkBlocked}
	if err := blocked.AllowURL("https://example.com"); err == nil {
		t.Fatal("blocked policy allowed a URL")
	}
	open := NetworkPolicy{Mode: NetworkUnrestricted}
	if err := open.AllowURL("https://example.com/x"); err != nil {
		t.Fatalf("unrestricted error = %v", err)
	}
	origin, err := ParseOrigin("https://example.com")
	if err != nil {
		t.Fatalf("ParseOrigin() error = %v", err)
	}
	allow := NetworkPolicy{Mode: NetworkAllowlist, Allowed: []Origin{origin}}
	if err := allow.AllowURL("https://example.com/docs"); err != nil {
		t.Fatalf("allowlist exact origin error = %v", err)
	}
	if err := allow.AllowURL("https://evil.example"); err == nil {
		t.Fatal("allowlist accepted a different host")
	}
}

func TestNetworkPolicyValidateResolvedIPs(t *testing.T) {
	policy := NetworkPolicy{Mode: NetworkUnrestricted}
	if err := policy.ValidateResolvedIPs("https://example.com", []net.IP{net.ParseIP("93.184.216.34")}); err != nil {
		t.Fatalf("public destination rejected: %v", err)
	}

	blocked := []string{
		"127.0.0.1", "10.0.0.1", "169.254.169.254", "::1", "fc00::1", "::",
		"100.100.100.200", "198.18.0.1", "240.0.0.1", "255.255.255.255", "224.0.0.1", "64:ff9b::1",
	}
	for _, raw := range blocked {
		if err := policy.ValidateResolvedIPs("https://example.com", []net.IP{net.ParseIP(raw)}); err == nil {
			t.Fatalf("resolved destination %s was allowed", raw)
		}
	}

	for _, blockedURL := range []string{
		"http://metadata.google.internal./computeMetadata/v1/",
		"http://instance-data./latest/meta-data/",
		"http://localhost./secret",
	} {
		if err := policy.AllowURL(blockedURL); err == nil {
			t.Fatalf("AllowURL(%q) was allowed", blockedURL)
		}
	}

	mixed := []net.IP{net.ParseIP("93.184.216.34"), net.ParseIP("10.0.0.8")}
	if err := policy.ValidateResolvedIPs("https://example.com", mixed); err == nil {
		t.Fatal("mixed public/private DNS answers were allowed")
	}
	if err := policy.ValidateResolvedIPs("https://example.com", nil); err == nil {
		t.Fatal("empty DNS answer was allowed")
	}
}

func TestNetworkPolicyValidateResolvedIPsHonorsLocalhostOptIn(t *testing.T) {
	policy := NetworkPolicy{Mode: NetworkUnrestricted, AllowLocalhost: true}
	if err := policy.ValidateResolvedIPs("http://localhost", []net.IP{net.ParseIP("127.0.0.1")}); err != nil {
		t.Fatalf("explicit localhost opt-in rejected loopback: %v", err)
	}
	if err := policy.ValidateResolvedIPs("http://localhost", []net.IP{net.ParseIP("10.0.0.1")}); err == nil {
		t.Fatal("localhost opt-in widened access to private networks")
	}
}

func TestNewProfileStrictBlocksNetwork(t *testing.T) {
	profile, err := NewProfile(NameStrict, "/tmp/ws")
	if err != nil {
		t.Fatalf("NewProfile() error = %v", err)
	}
	if !profile.RestrictNetwork || profile.Network.Mode != NetworkBlocked {
		t.Fatalf("strict profile = %+v", profile)
	}
	if !profile.Confines() {
		t.Fatal("strict profile does not confine")
	}
}

func FuzzParseName(f *testing.F) {
	for _, seed := range []string{"", "off", "workspace", "strict", "read-only", "nope"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		name, err := ParseName(value)
		if err != nil {
			if name != NameUnknown {
				t.Fatalf("invalid parse returned %s", name)
			}
			return
		}
		parsed, err := ParseName(name.String())
		if err != nil || parsed != name {
			t.Fatalf("round-trip %q -> %s", value, name)
		}
	})
}

func FuzzParseOrigin(f *testing.F) {
	for _, seed := range []string{
		"https://example.com",
		"http://example.com:8080",
		"https://127.0.0.1",
		"not a url",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		origin, err := ParseOrigin(value)
		if err != nil {
			return
		}
		if origin.Scheme != "http" && origin.Scheme != "https" {
			t.Fatalf("accepted scheme %q", origin.Scheme)
		}
		if origin.Host == "" || origin.Port == "" {
			t.Fatalf("incomplete origin %+v", origin)
		}
	})
}

func TestNameEnumAndTextMarshaling(t *testing.T) {
	names := []Name{NameOff, NameWorkspace, NameReadOnly, NameStrict}
	for _, n := range names {
		if !n.Valid() {
			t.Fatalf("expected name %s to be valid", n)
		}
		text, err := n.MarshalText()
		if err != nil {
			t.Fatalf("MarshalText() error = %v", err)
		}
		var decoded Name
		if err := decoded.UnmarshalText(text); err != nil {
			t.Fatalf("UnmarshalText() error = %v", err)
		}
		if decoded != n {
			t.Fatalf("round-trip failed: got %s, want %s", decoded, n)
		}
	}
	if NameUnknown.Valid() {
		t.Fatal("NameUnknown should not be valid")
	}
	if Name(99).Valid() {
		t.Fatal("Name(99) should not be valid")
	}
	var invalid Name
	if err := invalid.UnmarshalText([]byte("invalid")); err == nil {
		t.Fatal("UnmarshalText(invalid) error = nil, want error")
	}
}

func TestNetworkModeEnumAndTextMarshaling(t *testing.T) {
	modes := []NetworkMode{NetworkUnrestricted, NetworkBlocked, NetworkAllowlist}
	for _, m := range modes {
		if !m.Valid() {
			t.Fatalf("expected network mode %s to be valid", m)
		}
		text, err := m.MarshalText()
		if err != nil {
			t.Fatalf("MarshalText() error = %v", err)
		}
		var decoded NetworkMode
		if err := decoded.UnmarshalText(text); err != nil {
			t.Fatalf("UnmarshalText() error = %v", err)
		}
		if decoded != m {
			t.Fatalf("round-trip failed: got %s, want %s", decoded, m)
		}
	}
	if NetworkUnknown.Valid() {
		t.Fatal("NetworkUnknown should not be valid")
	}
	if NetworkMode(99).Valid() {
		t.Fatal("NetworkMode(99) should not be valid")
	}
	var invalid NetworkMode
	if err := invalid.UnmarshalText([]byte("invalid")); err == nil {
		t.Fatal("UnmarshalText(invalid) error = nil, want error")
	}
}
