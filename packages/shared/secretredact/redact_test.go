package secretredact

import "testing"

func TestRedact(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "benign text unchanged",
			in:   "hello world status=ok count=42",
			want: "hello world status=ok count=42",
		},
		{
			name: "unquoted bearer header no double redaction",
			in:   "Authorization: Bearer tok_abc.123-xyz",
			want: "Authorization: Bearer " + Marker,
		},
		{
			name: "unquoted basic header no double redaction",
			in:   "Authorization: Basic dXNlcjpwYXNz==",
			want: "Authorization: Basic " + Marker,
		},
		{
			name: "double quoted bearer header preserves scheme",
			in:   `{"Authorization": "Bearer tok_abc123"}`,
			want: `{"Authorization": "Bearer ` + Marker + `"}`,
		},
		{
			name: "double quoted bearer with trailing text fully redacted",
			in:   `{"Authorization": "Bearer tok_abc123 extra"}`,
			want: `{"Authorization": "` + Marker + `"}`,
		},
		{
			name: "single quoted basic header preserves scheme",
			in:   `'authorization': 'Basic dXNlcjpwYXNz'`,
			want: `'authorization': 'Basic ` + Marker + `'`,
		},
		{
			name: "double quoted escaped quote",
			in:   `{"password": "foo\"bar\\baz"}`,
			want: `{"password": "` + Marker + `"}`,
		},
		{
			name: "single quoted escaped quote",
			in:   `password='foo\'bar'`,
			want: `password='` + Marker + `'`,
		},
		{
			name: "unquoted key value",
			in:   "api_key=my_secret_value, next=1",
			want: "api_key=" + Marker + ", next=1",
		},
		{
			name: "PEM private key block",
			in:   "before -----BEGIN RSA PRIVATE KEY-----\nabc\ndef\n-----END RSA PRIVATE KEY----- after",
			want: "before " + Marker + " after",
		},
		{
			name: "known token prefixes",
			in:   "sk-1234567890abcdef1234 ghp_1234567890abcdefghij AKIAIOSFODNN7EXAMPLE",
			want: Marker + " " + Marker + " " + Marker,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Redact(tc.in)
			if got != tc.want {
				t.Fatalf("Redact(%q) = %q, want %q", tc.in, got, tc.want)
			}
			// Redact must be idempotent.
			if twice := Redact(got); twice != got {
				t.Fatalf("Redact not idempotent: first=%q second=%q", got, twice)
			}
		})
	}
}
