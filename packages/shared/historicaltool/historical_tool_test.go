package historicaltool

import "testing"

func TestParseHistoricalToolResult(t *testing.T) {
	tests := []struct {
		name       string
		message    string
		wantOK     bool
		wantName   string
		wantStatus string
		wantText   string
	}{
		{
			name:       "bash result",
			message:    "Historical tool bash result:\nFilesystem Size Used Avail\n/dev/disk3s1 228Gi 203Gi\n",
			wantOK:     true,
			wantName:   "bash",
			wantStatus: "completed",
			wantText:   "Filesystem Size Used Avail\n/dev/disk3s1 228Gi 203Gi\n",
		},
		{
			name:       "truncated result keeps output",
			message:    "Historical tool read result (truncated, next_offset=42):\n   1\tpackage main\n",
			wantOK:     true,
			wantName:   "read",
			wantStatus: "completed",
			wantText:   "   1\tpackage main\n",
		},
		{
			name:       "failure keeps error detail",
			message:    "Historical tool git failed [permission_denied]: no permission prompt is configured",
			wantOK:     true,
			wantName:   "git",
			wantStatus: "failed",
			wantText:   "[permission_denied]: no permission prompt is configured",
		},
		{
			name:       "no output",
			message:    "Historical tool edit completed with no text output.",
			wantOK:     true,
			wantName:   "edit",
			wantStatus: "completed",
			wantText:   "",
		},
		{
			name:    "unavailable notice stays assistant text",
			message: "Historical tool bash was requested, but its result is no longer retained.",
			wantOK:  false,
		},
		{
			name:    "ordinary assistant message",
			message: "I checked the disk usage and here are the top directories.",
			wantOK:  false,
		},
		{
			name:    "missing tool name",
			message: "Historical tool  result:\noutput",
			wantOK:  false,
		},
		{
			name:    "unknown result header",
			message: "Historical tool bash result without delimiter",
			wantOK:  false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseHistoricalToolResult(tc.message)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (%#v)", ok, tc.wantOK, got)
			}
			if !ok {
				return
			}
			if got.Name != tc.wantName || got.Status != tc.wantStatus || got.Text != tc.wantText {
				t.Fatalf("parsed = %#v, want name=%q status=%q text=%q", got, tc.wantName, tc.wantStatus, tc.wantText)
			}
		})
	}
}
