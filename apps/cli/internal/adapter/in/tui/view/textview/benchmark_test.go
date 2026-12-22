package textview

import (
	"strings"
	"testing"
)

var benchmarkTextSink string
var benchmarkLinesSink []string

func BenchmarkWrapLinesLongThai(b *testing.B) {
	text := strings.Repeat("สวัสดีครับ นี่คือข้อความยาวที่ต้องตัดบรรทัด ", 80)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		benchmarkLinesSink = WrapLines(text, 60)
	}
}

func BenchmarkWrapLinesLongASCII(b *testing.B) {
	text := strings.Repeat("the quick brown fox jumps over the lazy dog ", 80)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		benchmarkLinesSink = WrapLines(text, 60)
	}
}

func BenchmarkTruncateLongThai(b *testing.B) {
	text := strings.Repeat("สวัสดีครับ นี่คือข้อความยาว ", 200)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		benchmarkTextSink = Truncate(text, 80)
	}
}

func BenchmarkTruncateEllipsisLongANSI(b *testing.B) {
	text := "\x1b[31m" + strings.Repeat("styled text with a long tail ", 200) + "\x1b[0m"
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		benchmarkTextSink = TruncateEllipsis(text, 80)
	}
}

func BenchmarkCutLongThai(b *testing.B) {
	text := strings.Repeat("สวัสดีครับ นี่คือข้อความยาว ", 200)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		benchmarkTextSink = Cut(text, 10, 90)
	}
}

func BenchmarkFitLinesLongThai(b *testing.B) {
	text := strings.Repeat(strings.Repeat("สวัสดีครับ นี่คือข้อความยาว ", 20)+"\n", 10)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		benchmarkTextSink = FitLines(text, 80)
	}
}
