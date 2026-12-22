package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
)

type clientTerminalBashHandler struct {
	server     *Server
	sessionID  string
	cwd        string
	definition tool.Definition
}

type clientTerminalBashInput struct {
	Command        string `json:"command"`
	Cwd            string `json:"cwd,omitempty"`
	TimeoutSeconds int64  `json:"timeoutSeconds,omitempty"`
}

func (h clientTerminalBashHandler) Definition() tool.Definition {
	return h.definition
}

func (h clientTerminalBashHandler) Execute(ctx context.Context, call tool.Call) (tool.Result, error) {
	var input clientTerminalBashInput
	if err := json.Unmarshal(call.Arguments, &input); err != nil {
		return tool.Result{}, tool.WrapToolError(tool.ErrorCodeInvalidArguments, "decode bash arguments", err)
	}
	command := strings.TrimSpace(input.Command)
	if command == "" {
		return tool.Result{}, tool.NewToolError(tool.ErrorCodeInvalidArguments, "command is required")
	}
	workDir := h.cwd
	if strings.TrimSpace(input.Cwd) != "" {
		if filepath.IsAbs(input.Cwd) {
			workDir = filepath.Clean(input.Cwd)
		} else {
			workDir = filepath.Join(h.cwd, input.Cwd)
		}
	}
	terminalID, err := h.server.CreateClientTerminal(ctx, CreateTerminalParams{
		SessionID: h.sessionID,
		Command:   "sh",
		Args:      []string{"-c", command},
		Cwd:       workDir,
	})
	if err != nil {
		return tool.Result{}, fmt.Errorf("create client terminal: %w", err)
	}
	h.server.rememberClientTerminal(h.sessionID, terminalID)

	exitResult, waitErr := h.server.WaitForTerminalExit(ctx, h.sessionID, terminalID)
	if waitErr != nil {
		return tool.Result{}, fmt.Errorf("wait for client terminal: %w", waitErr)
	}
	output, outputErr := h.server.TerminalOutput(ctx, h.sessionID, terminalID)
	if outputErr != nil {
		return tool.Result{}, fmt.Errorf("read client terminal output: %w", outputErr)
	}
	exitCode := 0
	if exitResult.ExitCode != nil {
		exitCode = int(*exitResult.ExitCode)
	}
	structured, _ := json.Marshal(map[string]any{
		"terminalId": terminalID,
		"exitCode":   exitCode,
		"signal":     exitResult.Signal,
		"truncated":  output.Truncated,
	})
	result := tool.Result{
		CallID:           call.ID,
		ToolName:         call.Name,
		Output:           output.Output,
		StructuredOutput: structured,
		Truncated:        output.Truncated,
	}
	if exitResult.ExitCode != nil {
		code := int(*exitResult.ExitCode)
		result.ExitCode = &code
	}
	if exitCode != 0 || exitResult.Signal != "" {
		message := fmt.Sprintf("bash command exited with code %d", exitCode)
		if exitResult.Signal != "" {
			message = "bash command terminated by signal " + exitResult.Signal
		}
		result.Failure = &tool.Failure{Code: tool.ErrorCodeExecution, Message: message}
	}
	return result, nil
}
