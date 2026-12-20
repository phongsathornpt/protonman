package memory

import (
	"strings"
	"testing"
)

func TestRedactSecrets(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		forbidden []string
	}{
		{
			name:      "authorization bearer token",
			input:     "Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.secretpayload.sig",
			forbidden: []string{"eyJhbGciOiJIUzI1NiJ9", "secretpayload"},
		},
		{
			name:      "authorization basic",
			input:     "Authorization: Basic dXNlcjpwYXNzd29yZA==",
			forbidden: []string{"dXNlcjpwYXNzd29yZA=="},
		},
		{
			name:      "prefixed env key",
			input:     "OPENAI_API_KEY=sk-proj-1234567890abcdefghij AWS_SECRET_ACCESS_KEY=mySuperSecretValue123",
			forbidden: []string{"sk-proj-1234567890abcdefghij", "mySuperSecretValue123"},
		},
		{
			name:      "quoted password with spaces",
			input:     `{"password": "my secret pass", "ok": true}`,
			forbidden: []string{"my secret pass", "secret pass"},
		},
		{
			name:      "google api key and private key field",
			input:     "key=AIzaSyDummyKeyForUnitTest123456789012345 private_key=abcdef123456",
			forbidden: []string{"AIzaSyDummyKeyForUnitTest123456789012345", "abcdef123456"},
		},
		{
			name:      "pem private key block",
			input:     "before\n-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEA\n-----END RSA PRIVATE KEY-----\nafter",
			forbidden: []string{"MIIEowIBAAKCAQEA", "BEGIN RSA PRIVATE KEY"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := redactSecrets(tc.input)
			for _, bad := range tc.forbidden {
				if strings.Contains(got, bad) {
					t.Fatalf("redactSecrets(%q) leaked %q in %q", tc.input, bad, got)
				}
			}
			if !strings.Contains(got, redactedSecret) {
				t.Fatalf("redactSecrets(%q) = %q, expected %s marker", tc.input, got, redactedSecret)
			}
		})
	}
}
