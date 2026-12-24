package history

import (
	"strings"
	"testing"
)

var benchmarkExecLinesSink []string

func BenchmarkExecCellRenderWidth(b *testing.B) {
	code := 0
	cell := &ExecCell{
		Name:     "bash",
		Command:  "go test ./...",
		Stdout:   strings.Repeat("package example ok\n", 12),
		Stderr:   strings.Repeat("warning: something happened here\n", 4),
		ExitCode: &code,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		benchmarkExecLinesSink = cell.RenderWidth(100)
	}
}

func BenchmarkExecCellRenderWidthExpanded(b *testing.B) {
	code := 0
	expanded := true
	cell := &ExecCell{
		Name:     "bash",
		Command:  "go test ./...",
		Stdout:   strings.Repeat("package example ok\n", 40),
		Stderr:   strings.Repeat("warning: something happened here\n", 10),
		ExitCode: &code,
		Expanded: &expanded,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		benchmarkExecLinesSink = cell.RenderWidth(100)
	}
}

func BenchmarkExecCellCanExpand(b *testing.B) {
	cell := &ExecCell{
		Name:    "bash",
		Command: "go test ./...",
		Stdout:  strings.Repeat("package example ok\n", 40),
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		_ = cell.CanExpand()
	}
}
