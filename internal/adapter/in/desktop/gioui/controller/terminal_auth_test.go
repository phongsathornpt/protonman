//go:build desktop || desktop_gio

package controller

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestTerminalAuthEnvironmentMergesAndValidates(t *testing.T) {
	env, err := terminalAuthEnvironment([]string{"KEEP=1", "OVERRIDE=old"}, map[string]string{"OVERRIDE": "new", "EXTRA": "value"})
	if err != nil {
		t.Fatal(err)
	}
	if env["KEEP"] != "1" || env["OVERRIDE"] != "new" || env["EXTRA"] != "value" {
		t.Fatalf("merged env = %#v", env)
	}
	for _, tc := range []struct {
		name  string
		key   string
		value string
	}{
		{"empty key", "", "value"},
		{"digit first", "1KEY", "value"},
		{"dash", "BAD-KEY", "value"},
		{"command separator", "BAD;echo", "value"},
		{"NUL value", "GOOD_KEY", "bad\x00value"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := terminalAuthEnvironment(nil, map[string]string{tc.key: tc.value}); err == nil {
				t.Fatalf("invalid env %q=%q was accepted", tc.key, tc.value)
			}
		})
	}
}

func TestPOSIXTerminalAuthScriptExecutesAndReportsExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script test")
	}
	dir := t.TempDir()
	statusPath := filepath.Join(dir, "status")
	script := buildPOSIXTerminalAuthScript(
		"/bin/sh",
		[]string{"-c", `test "$PROTONMAN_TERM_TEST" = 'ok' && exit 3; exit 9`},
		map[string]string{"PROTONMAN_TERM_TEST": "ok"},
		statusPath,
	)
	if !strings.Contains(script, `export PROTONMAN_TERM_TEST='ok'`) {
		t.Fatalf("script missing env export:\n%s", script)
	}
	scriptPath := filepath.Join(dir, "auth.sh")
	if err := os.WriteFile(scriptPath, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	err := exec.Command("/bin/sh", scriptPath).Run()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 3 {
		t.Fatalf("script error = %v, want exit code 3", err)
	}
	code, ok, err := readTerminalAuthExitStatus(statusPath)
	if err != nil || !ok || code != 3 {
		t.Fatalf("status = (%d, %t, %v), want (3, true, nil)", code, ok, err)
	}
}

func TestPowerShellTerminalAuthScriptQuotesArgumentsAndEnv(t *testing.T) {
	script := buildPowerShellTerminalAuthScript(
		`C:\Program Files\Agent\agent.exe`,
		[]string{"--acp", "it's", "value"},
		map[string]string{"AUTH_ENV": "it's fine"},
		`C:\Temp\status`,
	)
	for _, want := range []string{
		`$env:AUTH_ENV = 'it''s fine'`,
		`& 'C:\Program Files\Agent\agent.exe' '--acp' 'it''s' 'value'`,
		`$code = $LASTEXITCODE`,
		`Move-Item -Force`,
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("PowerShell script missing %q:\n%s", want, script)
		}
	}
}

func TestReadTerminalAuthExitStatusInvalidContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "status")
	if _, ok, err := readTerminalAuthExitStatus(path); err != nil || ok {
		t.Fatalf("missing status = (%t, %v), want (false, nil)", ok, err)
	}
	if err := os.WriteFile(path, []byte("not-an-int"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readTerminalAuthExitStatus(path); err == nil {
		t.Fatal("invalid exit status content was accepted")
	}
}
