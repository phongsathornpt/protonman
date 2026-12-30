//go:build desktop_mygo

package controller

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/packages/shared/goroutine"
	"github.com/phongsathornpt/protonman/packages/shared/safeio"
)

type terminalAuthLauncherFunc func(context.Context, ACPAgentProfile, ACPAuthMethod) (int, error)

const terminalAuthPollInterval = 100 * time.Millisecond

func supportsTerminalAuthentication() bool {
	switch runtime.GOOS {
	case "darwin", "linux", "windows":
		return true
	default:
		return false
	}
}

// launchTerminalAuthentication runs the configured agent invocation in a
// separate interactive terminal for ACP terminal authentication. The wrapper
// script performs the agent command and publishes its exit status atomically.
func launchTerminalAuthentication(ctx context.Context, profile ACPAgentProfile, method ACPAuthMethod) (int, error) {
	if !method.isTerminal() {
		return -1, errors.New("authentication method is not a terminal method")
	}
	spec := CommandSpecForACPAgent(profile)
	command := strings.TrimSpace(spec.Path)
	if command == "" {
		return -1, errors.New("agent executable is not configured")
	}
	args := append(slices.Clone(spec.Args), method.Args...)
	env, err := terminalAuthEnvironment(spec.Env, method.Env)
	if err != nil {
		return -1, err
	}
	dir, err := os.MkdirTemp("", "protonman-terminal-auth-*")
	if err != nil {
		return -1, fmt.Errorf("create terminal auth workspace: %w", err)
	}
	defer os.RemoveAll(dir)
	statusPath := filepath.Join(dir, "status")

	waitCh, err := startTerminalAuthProcess(ctx, dir, statusPath, command, args, env)
	if err != nil {
		return -1, err
	}
	return waitTerminalAuthExit(ctx, statusPath, waitCh)
}

func startTerminalAuthProcess(ctx context.Context, dir, statusPath, command string, args []string, env map[string]string) (<-chan error, error) {
	switch runtime.GOOS {
	case "darwin":
		scriptPath := filepath.Join(dir, "auth.command")
		if err := os.WriteFile(scriptPath, []byte(buildPOSIXTerminalAuthScript(command, args, env, statusPath)), 0o700); err != nil {
			return nil, fmt.Errorf("write terminal auth script: %w", err)
		}
		return startTerminalCommand(ctx, "open", "-a", "Terminal", scriptPath)
	case "linux":
		scriptPath := filepath.Join(dir, "auth.sh")
		if err := os.WriteFile(scriptPath, []byte(buildPOSIXTerminalAuthScript(command, args, env, statusPath)), 0o700); err != nil {
			return nil, fmt.Errorf("write terminal auth script: %w", err)
		}
		terminal, terminalArgs, err := linuxTerminalCommand(scriptPath)
		if err != nil {
			return nil, err
		}
		return startTerminalCommand(ctx, terminal, terminalArgs...)
	case "windows":
		scriptPath := filepath.Join(dir, "auth.ps1")
		if err := os.WriteFile(scriptPath, []byte(buildPowerShellTerminalAuthScript(command, args, env, statusPath)), 0o600); err != nil {
			return nil, fmt.Errorf("write terminal auth script: %w", err)
		}
		return startTerminalCommand(ctx, "cmd.exe", "/c", "start", "", "powershell.exe", "-NoExit", "-ExecutionPolicy", "Bypass", "-File", scriptPath)
	default:
		return nil, fmt.Errorf("terminal authentication is not supported on %s", runtime.GOOS)
	}
}

func startTerminalCommand(ctx context.Context, name string, args ...string) (<-chan error, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("open interactive terminal: %w", err)
	}
	done := make(chan error, 1)
	goroutine.Go("desktop.terminalAuth.wait", func(r any) {
		done <- fmt.Errorf("interactive terminal wait panicked: %v", r)
	}, func() {
		done <- cmd.Wait()
	})
	return done, nil
}

func waitTerminalAuthExit(ctx context.Context, statusPath string, waitCh <-chan error) (int, error) {
	ticker := time.NewTicker(terminalAuthPollInterval)
	defer ticker.Stop()
	for {
		if code, ok, err := readTerminalAuthExitStatus(statusPath); err != nil {
			return -1, err
		} else if ok {
			return code, nil
		}
		select {
		case <-ctx.Done():
			return -1, ctx.Err()
		case err, ok := <-waitCh:
			if !ok {
				waitCh = nil
				continue
			}
			if err != nil {
				if ctx.Err() != nil {
					return -1, ctx.Err()
				}
				return -1, fmt.Errorf("interactive terminal failed: %w", err)
			}
			waitCh = nil
		case <-ticker.C:
		}
	}
}

func readTerminalAuthExitStatus(statusPath string) (int, bool, error) {
	data, err := safeio.ReadFileBounded(statusPath, 4096, safeio.ReadOptions{
		RejectSymlink:  true,
		RequireRegular: true,
	})
	if errors.Is(err, os.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("read terminal authentication status: %w", err)
	}
	code, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return 0, false, fmt.Errorf("invalid terminal authentication status: %w", err)
	}
	return code, true, nil
}

func terminalAuthEnvironment(base []string, overrides map[string]string) (map[string]string, error) {
	env := make(map[string]string, len(base)+len(overrides))
	for _, entry := range base {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if err := validateTerminalAuthEnv(key, value); err != nil {
			return nil, err
		}
		env[key] = value
	}
	for key, value := range overrides {
		if err := validateTerminalAuthEnv(key, value); err != nil {
			return nil, err
		}
		env[key] = value
	}
	return env, nil
}

func validateTerminalAuthEnv(key, value string) error {
	if key == "" {
		return errors.New("terminal authentication environment name is empty")
	}
	for i, r := range key {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_' || (i > 0 && r >= '0' && r <= '9') {
			continue
		}
		return fmt.Errorf("invalid terminal authentication environment name %q", key)
	}
	if strings.ContainsRune(value, '\x00') {
		return fmt.Errorf("terminal authentication environment %s contains NUL", key)
	}
	return nil
}

func buildPOSIXTerminalAuthScript(command string, args []string, env map[string]string, statusPath string) string {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	for _, key := range slices.Sorted(maps.Keys(env)) {
		fmt.Fprintf(&b, "export %s=%s\n", key, shellSingleQuote(env[key]))
	}
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, shellSingleQuote(command))
	for _, arg := range args {
		parts = append(parts, shellSingleQuote(arg))
	}
	b.WriteString(strings.Join(parts, " "))
	b.WriteString("\nstatus=$?\n")
	tmpPath := statusPath + ".tmp"
	fmt.Fprintf(&b, "printf '%%s\\n' \"$status\" > %s\n", shellSingleQuote(tmpPath))
	fmt.Fprintf(&b, "mv -f %s %s\n", shellSingleQuote(tmpPath), shellSingleQuote(statusPath))
	b.WriteString("exit \"$status\"\n")
	return b.String()
}

func buildPowerShellTerminalAuthScript(command string, args []string, env map[string]string, statusPath string) string {
	var b strings.Builder
	for _, key := range slices.Sorted(maps.Keys(env)) {
		fmt.Fprintf(&b, "$env:%s = %s\n", key, powershellSingleQuote(env[key]))
	}
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, powershellSingleQuote(command))
	for _, arg := range args {
		parts = append(parts, powershellSingleQuote(arg))
	}
	fmt.Fprintf(&b, "& %s\n", strings.Join(parts, " "))
	b.WriteString("$code = $LASTEXITCODE\n")
	b.WriteString("if ($null -eq $code) { $code = 0 }\n")
	tmpPath := statusPath + ".tmp"
	fmt.Fprintf(&b, "Set-Content -LiteralPath %s -Value $code -Encoding ascii -NoNewline\n", powershellSingleQuote(tmpPath))
	fmt.Fprintf(&b, "Move-Item -Force -LiteralPath %s -Destination %s\n", powershellSingleQuote(tmpPath), powershellSingleQuote(statusPath))
	b.WriteString("exit $code\n")
	return b.String()
}

func shellSingleQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func powershellSingleQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

func linuxTerminalCommand(scriptPath string) (string, []string, error) {
	candidates := []struct {
		name string
		args []string
	}{
		{"x-terminal-emulator", []string{"-e", "/bin/sh", scriptPath}},
		{"gnome-terminal", []string{"--", "/bin/sh", scriptPath}},
		{"konsole", []string{"-e", "/bin/sh", scriptPath}},
		{"kitty", []string{"/bin/sh", scriptPath}},
		{"alacritty", []string{"-e", "/bin/sh", scriptPath}},
		{"foot", []string{"/bin/sh", scriptPath}},
		{"wezterm", []string{"start", "--", "/bin/sh", scriptPath}},
		{"xterm", []string{"-e", "/bin/sh", scriptPath}},
	}
	for _, candidate := range candidates {
		path, err := exec.LookPath(candidate.name)
		if err == nil {
			return path, candidate.args, nil
		}
	}
	return "", nil, errors.New("no interactive terminal emulator found")
}
