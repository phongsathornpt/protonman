package safehttp

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"testing"
)

func TestPolicyAllowURLAndIPValidation(t *testing.T) {
	gh, err := ParseOrigin("https://github.com")
	if err != nil {
		t.Fatal(err)
	}
	policy := Policy{
		AllowedOrigins: []Origin{gh},
		AllowedSchemes: []string{"https"},
	}
	if err := policy.AllowURL("https://github.com/phongsathornpt/protonman/releases/latest"); err != nil {
		t.Fatalf("expected allowed URL, got %v", err)
	}
	for _, blocked := range []string{
		"http://github.com/foo",
		"https://evil.example/foo",
		"https://user:pass@github.com/foo",
		"https://metadata.google.internal/computeMetadata/v1/",
	} {
		if err := policy.AllowURL(blocked); !errors.Is(err, ErrNetworkDenied) {
			t.Errorf("AllowURL(%q) = %v, want ErrNetworkDenied", blocked, err)
		}
	}
	for _, ip := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "100.100.100.200", "::1"} {
		if err := policy.ValidateResolvedIPs([]net.IP{net.ParseIP(ip)}); !errors.Is(err, ErrNetworkDenied) {
			t.Errorf("ValidateResolvedIPs(%q) = %v, want ErrNetworkDenied", ip, err)
		}
	}
	if err := policy.ValidateResolvedIPs([]net.IP{net.ParseIP("140.82.121.4")}); err != nil {
		t.Fatalf("public IP should pass, got %v", err)
	}
}

func TestRedirectStripsAuthorizationAcrossHosts(t *testing.T) {
	a, _ := ParseOrigin("https://api.github.com")
	b, _ := ParseOrigin("https://objects.githubusercontent.com")
	client := NewClient(ClientOptions{
		Policy: Policy{
			AllowedOrigins: []Origin{a, b},
			AllowedSchemes: []string{"https"},
		},
	})
	prevURL, _ := url.Parse("https://api.github.com/repos/o/r/releases/assets/1")
	nextURL, _ := url.Parse("https://objects.githubusercontent.com/blob")
	req := &http.Request{URL: nextURL, Header: http.Header{"Authorization": []string{"Bearer secret"}}}
	if err := client.CheckRedirect(req, []*http.Request{{URL: prevURL}}); err != nil {
		t.Fatalf("CheckRedirect unexpected error: %v", err)
	}
	if got := req.Header.Get("Authorization"); got != "" {
		t.Fatalf("Authorization leaked across host redirect: %q", got)
	}
}
