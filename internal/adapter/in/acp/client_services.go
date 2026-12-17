package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"strings"
)

func (s *Server) activeReverseBroker() (*reverseBroker, error) {
	s.mu.Lock()
	reverse := s.reverse
	s.mu.Unlock()
	if reverse == nil {
		return nil, fmt.Errorf("ACP connection is not active")
	}
	return reverse, nil
}

func (s *Server) supportsClientReadTextFile() bool {
	caps := s.clientCapabilitiesSnapshot()
	return caps.FS != nil && caps.FS.ReadTextFile
}

func (s *Server) supportsClientWriteTextFile() bool {
	caps := s.clientCapabilitiesSnapshot()
	return caps.FS != nil && caps.FS.WriteTextFile
}

func (s *Server) supportsBooleanConfigOptions() bool {
	caps := s.clientCapabilitiesSnapshot()
	return caps.Session != nil && caps.Session.ConfigOptions != nil && caps.Session.ConfigOptions.Boolean != nil
}

func (s *Server) supportsClientTerminal() bool {
	return s.clientCapabilitiesSnapshot().Terminal
}

func (s *Server) supportsURLElicitation() bool {
	caps := s.clientCapabilitiesSnapshot()
	return caps.Elicitation != nil && caps.Elicitation.URL != nil
}

// ReadClientTextFile asks the client to read a text file through fs/read_text_file.
func (s *Server) ReadClientTextFile(ctx context.Context, params ReadTextFileParams) (string, error) {
	if !s.supportsClientReadTextFile() {
		return "", fmt.Errorf("client does not advertise fs.readTextFile capability")
	}
	params.SessionID = strings.TrimSpace(params.SessionID)
	params.Path = strings.TrimSpace(params.Path)
	if params.SessionID == "" || params.Path == "" {
		return "", invalidParamsf("fs/read_text_file requires sessionId and path")
	}
	if !filepath.IsAbs(params.Path) {
		return "", invalidParamsf("fs/read_text_file path must be absolute")
	}
	if params.Line != nil && *params.Line < 0 || params.Limit != nil && *params.Limit < 0 {
		return "", invalidParamsf("fs/read_text_file line and limit must be non-negative")
	}
	reverse, err := s.activeReverseBroker()
	if err != nil {
		return "", err
	}
	var result ReadTextFileResult
	if err := reverse.Call(ctx, "fs/read_text_file", params, &result); err != nil {
		return "", err
	}
	return result.Content, nil
}

// WriteClientTextFile asks the client to write a text file through fs/write_text_file.
func (s *Server) WriteClientTextFile(ctx context.Context, params WriteTextFileParams) error {
	if !s.supportsClientWriteTextFile() {
		return fmt.Errorf("client does not advertise fs.writeTextFile capability")
	}
	params.SessionID = strings.TrimSpace(params.SessionID)
	params.Path = strings.TrimSpace(params.Path)
	if params.SessionID == "" || params.Path == "" {
		return invalidParamsf("fs/write_text_file requires sessionId and path")
	}
	if !filepath.IsAbs(params.Path) {
		return invalidParamsf("fs/write_text_file path must be absolute")
	}
	reverse, err := s.activeReverseBroker()
	if err != nil {
		return err
	}
	return reverse.Call(ctx, "fs/write_text_file", params, &WriteTextFileResult{})
}

// CreateClientTerminal asks the client to spawn a terminal and returns its ID.
func (s *Server) CreateClientTerminal(ctx context.Context, params CreateTerminalParams) (string, error) {
	if !s.supportsClientTerminal() {
		return "", fmt.Errorf("client does not advertise terminal capability")
	}
	params.SessionID = strings.TrimSpace(params.SessionID)
	params.Command = strings.TrimSpace(params.Command)
	if params.SessionID == "" || params.Command == "" {
		return "", invalidParamsf("terminal/create requires sessionId and command")
	}
	if strings.TrimSpace(params.Cwd) != "" && !filepath.IsAbs(strings.TrimSpace(params.Cwd)) {
		return "", invalidParamsf("terminal/create cwd must be absolute")
	}
	if params.OutputByteLimit != nil && *params.OutputByteLimit > uint64(math.MaxInt) {
		return "", invalidParamsf("terminal/create outputByteLimit is too large")
	}
	reverse, err := s.activeReverseBroker()
	if err != nil {
		return "", err
	}
	var result CreateTerminalResult
	if err := reverse.Call(ctx, "terminal/create", params, &result); err != nil {
		return "", err
	}
	if strings.TrimSpace(result.TerminalID) == "" {
		return "", fmt.Errorf("terminal/create returned an empty terminalId")
	}
	return result.TerminalID, nil
}

func (s *Server) TerminalOutput(ctx context.Context, sessionID, terminalID string) (TerminalOutputResult, error) {
	params, err := s.terminalRefParams(sessionID, terminalID, "terminal/output")
	if err != nil {
		return TerminalOutputResult{}, err
	}
	reverse, err := s.activeReverseBroker()
	if err != nil {
		return TerminalOutputResult{}, err
	}
	var result TerminalOutputResult
	if err := reverse.Call(ctx, "terminal/output", params, &result); err != nil {
		return TerminalOutputResult{}, err
	}
	return result, nil
}

func (s *Server) WaitForTerminalExit(ctx context.Context, sessionID, terminalID string) (WaitForTerminalExitResult, error) {
	params, err := s.terminalRefParams(sessionID, terminalID, "terminal/wait_for_exit")
	if err != nil {
		return WaitForTerminalExitResult{}, err
	}
	reverse, err := s.activeReverseBroker()
	if err != nil {
		return WaitForTerminalExitResult{}, err
	}
	var result WaitForTerminalExitResult
	if err := reverse.Call(ctx, "terminal/wait_for_exit", params, &result); err != nil {
		return WaitForTerminalExitResult{}, err
	}
	return result, nil
}

func (s *Server) KillTerminal(ctx context.Context, sessionID, terminalID string) error {
	params, err := s.terminalRefParams(sessionID, terminalID, "terminal/kill")
	if err != nil {
		return err
	}
	reverse, err := s.activeReverseBroker()
	if err != nil {
		return err
	}
	return reverse.Call(ctx, "terminal/kill", params, &map[string]any{})
}

func (s *Server) ReleaseTerminal(ctx context.Context, sessionID, terminalID string) error {
	params, err := s.terminalRefParams(sessionID, terminalID, "terminal/release")
	if err != nil {
		return err
	}
	reverse, err := s.activeReverseBroker()
	if err != nil {
		return err
	}
	return reverse.Call(ctx, "terminal/release", params, &map[string]any{})
}

func (s *Server) terminalRefParams(sessionID, terminalID, method string) (TerminalRefParams, error) {
	if !s.supportsClientTerminal() {
		return TerminalRefParams{}, fmt.Errorf("client does not advertise terminal capability")
	}
	params := TerminalRefParams{SessionID: strings.TrimSpace(sessionID), TerminalID: strings.TrimSpace(terminalID)}
	if params.SessionID == "" || params.TerminalID == "" {
		return TerminalRefParams{}, invalidParamsf("%s requires sessionId and terminalId", method)
	}
	return params, nil
}

// RequestURLElicitation sends a URL-mode elicitation/create request and sends
// elicitation/complete after the client answers.
func (s *Server) RequestURLElicitation(ctx context.Context, sessionID, message, elicitationID, targetURL string) (CreateElicitationResponse, error) {
	if !s.supportsURLElicitation() {
		return CreateElicitationResponse{}, fmt.Errorf("client does not advertise URL elicitation capability")
	}
	message = strings.TrimSpace(message)
	elicitationID = strings.TrimSpace(elicitationID)
	targetURL = strings.TrimSpace(targetURL)
	if message == "" || elicitationID == "" || targetURL == "" {
		return CreateElicitationResponse{}, invalidParamsf("URL elicitation requires message, elicitationId, and url")
	}
	parsed, err := url.Parse(targetURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return CreateElicitationResponse{}, invalidParamsf("URL elicitation url must be an absolute URL")
	}
	reverse, err := s.activeReverseBroker()
	if err != nil {
		return CreateElicitationResponse{}, err
	}
	request := CreateElicitationRequest{
		Message:       message,
		Mode:          "url",
		SessionID:     strings.TrimSpace(sessionID),
		ElicitationID: elicitationID,
		URL:           targetURL,
	}
	var response CreateElicitationResponse
	if err := reverse.Call(ctx, "elicitation/create", request, &response); err != nil {
		return CreateElicitationResponse{}, err
	}
	s.notifyElicitationComplete(elicitationID)
	return response, nil
}

func (s *Server) notifyElicitationComplete(elicitationID string) {
	if strings.TrimSpace(elicitationID) == "" {
		return
	}
	s.mu.Lock()
	output := s.output
	s.mu.Unlock()
	if output == nil {
		return
	}
	_ = WriteJSON(output, &s.writeMu, RPCNotification{
		JSONRPC: "2.0",
		Method:  "elicitation/complete",
		Params:  map[string]any{"elicitationId": elicitationID},
	})
}

// authStatusWirePayload returns the JSON shape shared by auth/status and
// auth/status_update.
func authStatusWirePayload(result AuthStatusResult) (json.RawMessage, error) {
	return json.Marshal(result)
}
