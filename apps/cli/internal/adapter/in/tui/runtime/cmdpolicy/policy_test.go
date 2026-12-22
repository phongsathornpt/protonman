package cmdpolicy

import "testing"

func TestClassifyCommands(t *testing.T) {
	tests := []struct {
		line     string
		wantKind Kind
		wantName string
		wantArg  string
	}{
		{"/help", KindHelp, "help", ""},
		{"/model gpt-4o", KindModel, "model", "gpt-4o"},
		{"/provider add", KindProvider, "provider", "add"},
		{"/low on", KindLow, "low", "on"},
		{"/clear", KindClear, "clear", ""},
		{"/resume abc", KindResume, "resume", "abc"},
		{"/todo show", KindTodo, "todo", "show"},
		{"/goal fix bug", KindGoal, "goal", "fix"},
		{"/quit", KindQuit, "quit", ""},
		{"/unknown-cmd", KindUnknown, "unknown-cmd", ""},
	}

	for _, tc := range tests {
		cmd := Classify(tc.line)
		if cmd.Kind != tc.wantKind {
			t.Errorf("Classify(%q).Kind = %v; want %v", tc.line, cmd.Kind, tc.wantKind)
		}
		if cmd.Name != tc.wantName {
			t.Errorf("Classify(%q).Name = %q; want %q", tc.line, cmd.Name, tc.wantName)
		}
		if cmd.Argument != tc.wantArg {
			t.Errorf("Classify(%q).Argument = %q; want %q", tc.line, cmd.Argument, tc.wantArg)
		}
	}
}

func TestCommandIsKnown(t *testing.T) {
	if !Classify("/help").IsKnown() {
		t.Error("expected /help to be known")
	}
	if Classify("/not-a-command").IsKnown() {
		t.Error("expected /not-a-command to be unknown")
	}
}

func TestEverySpecClassifies(t *testing.T) {
	for _, spec := range Specs() {
		got := Classify("/" + spec.Name)
		if got.Kind != spec.Kind || got.Kind == KindUnknown {
			t.Errorf("Classify(%q) = %+v, want kind %v", spec.Name, got, spec.Kind)
		}
		if got.Name != spec.Name {
			t.Errorf("Classify(%q).Name = %q, want %q", spec.Name, got.Name, spec.Name)
		}
	}
}

func TestParseCommandPreservesFullTrailingArgument(t *testing.T) {
	parsed := ParseCommand("/goal implement model-aware compaction safely")
	if parsed.Name != "goal" || parsed.Argument != "implement" || parsed.Rest != "implement model-aware compaction safely" {
		t.Fatalf("parsed command = %#v", parsed)
	}
}

func TestIsCommandLineDistinguishesFilePathsAndCommands(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"/help", true},
		{":help", true},
		{"/quit", true},
		{":quit", true},
		{"/skills active", true},
		{"/model gpt-4o", true},
		{"/definitely-missing", true},
		{"/unknown-cmd arg1 arg2", true},
		{"/Users/alice/Desktop/screenshot.png", false},
		{"/home/user/pictures/photo.jpg", false},
		{"/image.png", false},
		{"/foo/bar", false},
		{"/var/log/syslog", false},
		{"/path/to/diagram.webp what is this?", false},
		{"// comment", false},
		{":: comment", false},
		{"/", false},
		{":", false},
		{"/ ", false},
		{"/:", false},
		{"plain text", false},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			if got := IsCommandLine(tt.input); got != tt.want {
				t.Errorf("IsCommandLine(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}
