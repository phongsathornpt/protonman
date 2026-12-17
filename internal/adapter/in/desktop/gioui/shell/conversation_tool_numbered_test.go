//go:build desktop || desktop_gio

package shell

import (
	"strings"
	"testing"
)

func TestExpandToolTabsAlignsTerminalColumns(t *testing.T) {
	got := expandToolTabs("129G\t/Users/gg\n 36G\t/Users/gg/Library\n    x\ty\n", 8)
	want := "129G    /Users/gg\n 36G    /Users/gg/Library\n    x   y\n"
	if got != want {
		t.Fatalf("expanded tabs = %q, want %q", got, want)
	}
	if plain := expandToolTabs("no tabs", 8); plain != "no tabs" {
		t.Fatalf("plain text changed to %q", plain)
	}
}

func TestParseNumberedLinesToolOutput(t *testing.T) {
	text := "Historical tool read result:\n" +
		"   121\t\n" +
		"   122\tInbound adapters must use `app.Conversation`.\n" +
		"   123\t\n" +
		"   124\t## Core Domain\n"

	lines, numbered := parseNumberedLines(text)
	if !numbered {
		t.Fatalf("numbered = false, want true for read-tool output")
	}
	if len(lines) != 5 {
		t.Fatalf("lines = %d, want 5: %#v", len(lines), lines)
	}
	if lines[0].number != "" || lines[0].text != "Historical tool read result:" {
		t.Fatalf("header line = %#v", lines[0])
	}
	if lines[1].number != "121" || lines[1].text != "" {
		t.Fatalf("empty numbered line = %#v", lines[1])
	}
	if lines[2].number != "122" || lines[2].text != "Inbound adapters must use `app.Conversation`." {
		t.Fatalf("content line = %#v", lines[2])
	}
}

func TestParseNumberedLinesPadsGutterAndRejectsPlainText(t *testing.T) {
	lines, numbered := parseNumberedLines("     9\tnine\n    10\tten\n   121\tbig\n")
	if !numbered {
		t.Fatal("numbered = false, want true")
	}
	if lines[0].number != "  9" || lines[1].number != " 10" || lines[2].number != "121" {
		t.Fatalf("padded numbers = %q %q %q, want right-aligned to width 3", lines[0].number, lines[1].number, lines[2].number)
	}

	if _, numbered := parseNumberedLines("plain output\nwith several\nordinary lines\n"); numbered {
		t.Fatal("plain text classified as numbered")
	}
	if _, numbered := parseNumberedLines("   42\tone numbered line\nplain\nplain\nplain\n"); numbered {
		t.Fatal("mostly-plain text classified as numbered")
	}
	if _, numbered := parseNumberedLines(strings.Repeat("x\n", 50)); numbered {
		t.Fatal("repeated plain lines classified as numbered")
	}
}
