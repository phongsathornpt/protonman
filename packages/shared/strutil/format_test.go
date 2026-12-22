package strutil

import (
	"testing"
	"time"
)

func TestFormatHelpers(t *testing.T) {
	if got := ExpandTabs("a\tb", 4); got != "a   b" {
		t.Fatalf("ExpandTabs = %q", got)
	}
	if !FuzzyContains("HelloWorld", "hwd") || FuzzyContains("abc", "cba") {
		t.Fatal("FuzzyContains mismatch")
	}
	if got := ShortHash("0123456789abcdef"); got != "0123456789ab" {
		t.Fatalf("ShortHash = %q", got)
	}
	if got := FormatDurationCompact(1500 * time.Millisecond); got != "1.5s" {
		t.Fatalf("FormatDurationCompact = %q", got)
	}
	if got := FormatDurationCompact(65 * time.Second); got != "1m 05s" {
		t.Fatalf("FormatDurationCompact(65s) = %q", got)
	}
	if got := FormatDurationCompact(0); got != "" {
		t.Fatalf("FormatDurationCompact(0) = %q", got)
	}
	if got := FormatByteSize(2048); got != "2.0 KB" {
		t.Fatalf("FormatByteSize = %q", got)
	}
}
