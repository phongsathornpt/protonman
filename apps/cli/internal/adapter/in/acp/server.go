// Package acp implements the Agent Client Protocol (ACP) v1 specification.
package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/skill"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/shared/failure"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

var ErrInvalidServer = errors.New("invalid ACP server")
var ErrInvalidRequest = errors.New("invalid request")
var ErrMethodNotSupported = errors.New("method is not supported")

type Option func(*Server)
type RunnerFactory func(*toolcall.Service) (app.Conversation, error)
type SessionRegistryFactory func(sessionID string, cwd string, additionalDirectories []string) (tool.Registry, error)
type SessionRegistryAccessFactory func(sessionID string, cwd string, folders []AuthorizedFolder) (tool.Registry, error)
type MCPRegistryConfigurer func(ctx context.Context, cwd string, registry tool.Registry, servers []MCPServerConfig) (io.Closer, error)

func WithSessions(sessions *app.Sessions) Option {
	return func(server *Server) { server.sessionService = sessions }
}
func WithMemories(memories *app.Memories) Option {
	return func(server *Server) { server.memories = memories }
}
func WithAgents(agents app.Agents) Option { return func(server *Server) { server.agents = agents } }
func WithRunnerFactory(factory RunnerFactory) Option {
	return func(s *Server) { s.runnerFactory = factory }
}
func WithSessionRegistryFactory(factory SessionRegistryFactory) Option {
	return func(s *Server) { s.sessionRegistryFactory = factory }
}
func WithSessionRegistryAccessFactory(factory SessionRegistryAccessFactory) Option {
	return func(s *Server) { s.sessionRegistryAccessFactory = factory }
}
func WithMCPRegistryConfigurer(configurer MCPRegistryConfigurer) Option {
	return func(s *Server) { s.mcpRegistryConfigurer = configurer }
}

type Server struct {
	service                      *toolcall.Service
	registry                     tool.Registry
	runnerFactory                RunnerFactory
	sessionRegistryFactory       SessionRegistryFactory
	sessionRegistryAccessFactory SessionRegistryAccessFactory
	mcpRegistryConfigurer        MCPRegistryConfigurer
	sessionService               *app.Sessions
	memories                     *app.Memories
	agents                       app.Agents
	projectSettings              userstores.ProjectSettings
	skillRegistry                *skill.Registry
	skillSaver                   SkillSaver
	mu                           sync.Mutex
	writeMu                      sync.Mutex
	sessions                     map[string]*Session
	sessionDirectories           map[string][]string
	sessionFolders               map[string][]AuthorizedFolder
	// sessionOrder tracks resident sessions LRU→MRU for bounded residency:
	// each resident session holds its full message history in memory, and
	// clients may touch hundreds of sessions.
	sessionOrder     []string
	serverRequestSeq uint64
	// output is the transport used for server-initiated requests such as
	// session/request_permission. It is set for the duration of Serve.
	output io.Writer
	// permissions routes client answers to blocked tool calls. It is non-nil
	// only while Serve is running.
	permissions *permissionBroker
	// questions routes client answers to interactive clarifying questions. It is non-nil
	// only while Serve is running.
	questions          *questionBroker
	reverse            *reverseBroker
	clientCapabilities ClientCapabilities
	authControl        *AuthControl
	initialized        bool
	clientTerminalsMu  sync.Mutex
	clientTerminals    map[string][]string

	providersControl     *ProvidersControl
	permissionsControl   *PermissionsControl
	profilesControl      *ProfilesControl
	runtimeControl       *sessionRuntimeControl
	modelOptionsProvider SessionModelOptionsProvider

	delegateProgressMu sync.Mutex
	delegateProgress   map[string]func(agent.ExternalProgress)
}

func (s *Server) supportsFormElicitation() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clientCapabilities.Elicitation != nil && s.clientCapabilities.Elicitation.Form != nil
}

func (s *Server) supportsSubagents() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clientCapabilities.Subagents != nil
}

func (s *Server) clientCapabilitiesSnapshot() ClientCapabilities {
	if s == nil {
		return ClientCapabilities{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clientCapabilities
}

func (s *Server) isInitialized() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.initialized
}

func New(service *toolcall.Service, registry tool.Registry, runner app.Conversation, opts ...Option) (*Server, error) {
	if service == nil {
		return nil, fmt.Errorf("%w: service is required", ErrInvalidServer)
	}
	if registry == nil {
		return nil, fmt.Errorf("%w: registry is required", ErrInvalidServer)
	}
	s := &Server{
		service:            service,
		registry:           registry,
		sessions:           make(map[string]*Session),
		sessionDirectories: make(map[string][]string),
		sessionFolders:     make(map[string][]AuthorizedFolder),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	if s.runnerFactory == nil && runner != nil {
		s.runnerFactory = func(service *toolcall.Service) (app.Conversation, error) {
			return app.CloneConversationWithTools(runner, service)
		}
		if _, err := s.runnerFactory(service); err != nil {
			return nil, fmt.Errorf("%w: runner factory is required for a configured custom runner: %v", ErrInvalidServer, err)
		}
	}
	return s, nil
}

func (s *Server) Serve(ctx context.Context, input io.Reader, output io.Writer) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("start ACP server: %w", err)
	}
	if input == nil || output == nil {
		return fmt.Errorf("%w: input and output are required", ErrInvalidServer)
	}
	stopInputWatch := watchInputCancellation(ctx, input)
	defer stopInputWatch()
	defer s.closeSessions()

	// Interactive permission needs a reverse channel: the loop below only reads
	// client-to-server traffic, so tool calls blocked in ask mode are resolved
	// by matching inbound responses to the requests this server emitted.
	broker := newPermissionBroker(s)
	qBroker := newQuestionBroker(s)
	reverse := newReverseBroker(s)
	s.mu.Lock()
	s.output = output
	s.permissions = broker
	s.questions = qBroker
	s.reverse = reverse
	s.mu.Unlock()
	defer func() {
		s.stopSessionSubagentNotifications()
		broker.close()
		qBroker.close()
		reverse.close()
		s.mu.Lock()
		s.output = nil
		s.permissions = nil
		s.questions = nil
		s.reverse = nil
		s.mu.Unlock()
	}()

	scanner := bufio.NewScanner(input)
	// Match the client transport cap (acpclient.maxACPMessageBytes): prompt
	// payloads can carry base64 images up to ~43MB, and a lower cap killed
	// the whole connection with "token too long" instead of one error.
	scanner.Buffer(make([]byte, 0, 64*1024), maxACPLineBytes)
	serveCtx, cancelServe := context.WithCancel(ctx)
	defer cancelServe()
	dispatcher := newRequestDispatcher(serveCtx, s, output)
	// stop unwinds every admitted request before Serve returns, so no handler
	// outlives the output/broker state torn down by the deferred cleanup above.
	stop := func(err error) error {
		cancelServe()
		dispatcher.wait()
		return err
	}
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return stop(err)
		}
		if err := dispatcher.failed(); err != nil {
			return stop(err)
		}
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		// A payload with an id but no method is a response to a request this
		// server sent, such as session/request_permission. It must be consumed
		// before decodeRequest, which rejects method-less frames.
		if handled := s.handleServerResponse(broker, line); handled {
			continue
		}
		request, parseErr := decodeRequest(line)
		if parseErr != nil {
			if err := WriteJSON(output, &s.writeMu, parseErr); err != nil {
				return stop(err)
			}
			continue
		}
		if request.Method == methodCancelRequest {
			dispatcher.cancelRequest(request.Params)
			continue
		}
		if request.Method == "initialize" {
			if dispatcher.hasInFlight(request.ID) {
				if err := dispatcher.submit(request); err != nil {
					return stop(err)
				}
				continue
			}
			// Initialize establishes connection capabilities and must complete
			// before later requests on the same stream are admitted.
			result, notify, err := s.route(serveCtx, request, output)
			if err := s.writeResponse(output, request.ID, result, notify, err); err != nil {
				return stop(err)
			}
			continue
		}
		if !s.isInitialized() {
			if err := s.writeResponse(output, request.ID, nil, nil, invalidRequestError{errors.New("initialize required before other requests")}); err != nil {
				return stop(err)
			}
			continue
		}
		if request.Method != "session/prompt" {
			if err := dispatcher.submit(request); err != nil {
				return stop(err)
			}
			continue
		}
		if err := s.requireAuthenticated(serveCtx); err != nil {
			if err := s.writeResponse(output, request.ID, nil, nil, err); err != nil {
				return stop(err)
			}
			continue
		}
		var params SessionPromptParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			if err := s.writeResponse(output, request.ID, nil, nil, invalidParamsf("decode session/prompt: %v", err)); err != nil {
				return stop(err)
			}
			continue
		}
		params.SessionID = strings.TrimSpace(params.SessionID)
		if params.SessionID == "" {
			if err := s.writeResponse(output, request.ID, nil, nil, invalidParams(errors.New("sessionId is required"))); err != nil {
				return stop(err)
			}
			continue
		}
		if err := validatePromptBlocks(params.Prompt); err != nil {
			if err := s.writeResponse(output, request.ID, nil, nil, err); err != nil {
				return stop(err)
			}
			continue
		}
		sess, ok := s.lookupSession(params.SessionID)
		if !ok {
			err := unknownSessionError(params.SessionID)
			if s.isChildSession(params.SessionID) {
				err = invalidParamsf("session %q is a subagent child session and cannot be prompted", params.SessionID)
			}
			if err := s.writeResponse(output, request.ID, nil, nil, err); err != nil {
				return stop(err)
			}
			continue
		}
		if err := dispatcher.submitPrompt(request, sess, params.Prompt); err != nil {
			return stop(err)
		}
	}
	scanErr := scanner.Err()
	// Input ended: requests already admitted run to completion so a piped
	// script still receives every response.
	dispatcher.wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := dispatcher.failed(); err != nil {
		return err
	}
	if scanErr != nil {
		return fmt.Errorf("read ACP input: %w", scanErr)
	}
	return nil
}

// notifyClient writes an unsolicited session/update notification while Serve
// holds an active output stream. Returns nil once the server begins teardown.
func (s *Server) notifyClient(notification RPCNotification) error {
	s.mu.Lock()
	output := s.output
	s.mu.Unlock()
	if output == nil {
		return nil
	}
	return WriteJSON(output, &s.writeMu, notification)
}

func (s *Server) stopSessionSubagentNotifications() {
	s.mu.Lock()
	sessions := make([]*Session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		sessions = append(sessions, sess)
	}
	s.mu.Unlock()
	for _, sess := range sessions {
		sess.stopSubagentNotifications()
	}
}

func watchInputCancellation(ctx context.Context, input io.Reader) func() {
	closer, ok := input.(io.Closer)
	if !ok {
		return func() {}
	}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = closer.Close()
		case <-done:
		}
	}()
	return func() { close(done) }
}

const maxACPLineBytes = 64 * 1024 * 1024

func decodeRequest(line []byte) (RPCRequest, *RPCResponse) {
	if !json.Valid(line) {
		return RPCRequest{}, &RPCResponse{JSONRPC: "2.0", Error: &RPCError{Code: CodeParseError, Message: "parse error"}}
	}
	var request RPCRequest
	if err := json.Unmarshal(line, &request); err != nil {
		var probe struct {
			ID json.RawMessage `json:"id"`
		}
		_ = json.Unmarshal(line, &probe)
		return RPCRequest{}, &RPCResponse{JSONRPC: "2.0", ID: probe.ID, Error: &RPCError{Code: CodeInvalidRequest, Message: "invalid request: expected a JSON-RPC object"}}
	}
	if request.JSONRPC != "2.0" {
		return RPCRequest{}, &RPCResponse{JSONRPC: "2.0", ID: request.ID, Error: &RPCError{Code: CodeInvalidRequest, Message: `invalid request: jsonrpc must be "2.0"`}}
	}
	if request.Method == "" {
		return RPCRequest{}, &RPCResponse{JSONRPC: "2.0", ID: request.ID, Error: &RPCError{Code: CodeInvalidRequest, Message: "invalid request: method required"}}
	}
	return request, nil
}

// route resolves one request to its result, optional trailing notification, and
// error without writing anything, so callers decide how the outcome is framed.
func (s *Server) route(ctx context.Context, request RPCRequest, output io.Writer) (any, *RPCNotification, error) {
	request.Method = canonicalMethodName(request.Method)
	if result, notify, handled, err := s.dispatchSessionConfig(ctx, request); handled {
		return result, notify, err
	}
	if result, handled, err := s.dispatchSessionRuntime(ctx, request); handled {
		return result, nil, err
	}
	if result, handled, err := s.dispatchProviders(ctx, request); handled {
		return result, nil, err
	}
	if result, handled, err := s.dispatchPermissions(ctx, request); handled {
		return result, nil, err
	}
	if result, handled, err := s.dispatchProfiles(ctx, request); handled {
		return result, nil, err
	}
	if result, handled, err := s.dispatchSubagentProgress(ctx, request); handled {
		return result, nil, err
	}
	if result, handled, err := s.dispatchProjects(ctx, request); handled {
		return result, nil, err
	}
	return s.dispatch(ctx, request, output)
}

func rpcErrorFor(err error) *RPCError {
	var invalidRequest invalidRequestError
	var invalidParams invalidParamsError
	var sessionNotFound *sessionNotFoundError
	switch {
	case errors.Is(err, ErrMethodNotSupported):
		return &RPCError{Code: CodeMethodNotFound, Message: err.Error()}
	case errors.Is(err, errRequestCancelled):
		return &RPCError{Code: CodeRequestCancelled, Message: "Request cancelled"}
	case errors.Is(err, errAuthRequired):
		return &RPCError{Code: CodeAuthRequired, Message: "Authentication required"}
	case errors.As(err, &invalidRequest):
		return &RPCError{Code: CodeInvalidRequest, Message: invalidRequest.Error()}
	case errors.Is(err, ErrInvalidRequest):
		return &RPCError{Code: CodeInvalidRequest, Message: err.Error()}
	case errors.As(err, &invalidParams):
		return &RPCError{Code: CodeInvalidParams, Message: invalidParams.Error()}
	case errors.As(err, &sessionNotFound):
		return &RPCError{
			Code:    CodeResourceNotFound,
			Message: err.Error(),
			Data:    map[string]string{"sessionId": sessionNotFound.sessionID},
		}
	case errors.Is(err, errSessionNotFound):
		return &RPCError{Code: CodeResourceNotFound, Message: err.Error()}
	default:
		var providerErr *domain.ProviderError
		if errors.As(err, &providerErr) && providerErr != nil {
			return providerRPCError(err, providerErr)
		}
		return &RPCError{Code: CodeInternalError, Message: err.Error()}
	}
}

func providerRPCError(err error, providerErr *domain.ProviderError) *RPCError {
	code := failure.CodeModelError
	switch providerErr.Kind {
	case domain.ErrorAuthentication:
		code = failure.CodeModelAuthentication
	case domain.ErrorPermission:
		code = failure.CodeModelPermission
	case domain.ErrorRateLimit:
		code = failure.CodeModelRateLimited
	case domain.ErrorQuota:
		code = failure.CodeModelQuotaExceeded
	case domain.ErrorModelNotFound:
		code = failure.CodeModelUnavailable
	case domain.ErrorContextLength:
		code = failure.CodeModelContextLimit
	case domain.ErrorOverloaded:
		code = failure.CodeModelOverloaded
	case domain.ErrorTransport:
		code = failure.CodeNetworkUnavailable
	case domain.ErrorProtocol:
		code = failure.CodeModelProtocol
	case domain.ErrorInvalidRequest:
		code = failure.CodeModelInvalidRequest
	}
	data := map[string]any{
		"code":      string(code),
		"kind":      string(providerErr.Kind),
		"retryable": providerErr.Retryable,
	}
	if providerErr.Provider != "" {
		data["provider"] = providerErr.Provider
	}
	if providerErr.ModelID != "" {
		data["model"] = providerErr.ModelID
	}
	if providerErr.StatusCode > 0 {
		data["statusCode"] = providerErr.StatusCode
	}
	if providerErr.RequestID != "" {
		data["requestId"] = providerErr.RequestID
	}
	if providerErr.Message != "" {
		data["message"] = providerErr.Message
	}
	if providerErr.RateLimit != nil {
		if providerErr.RateLimit.RetryAfter > 0 {
			data["retryAfterMs"] = providerErr.RateLimit.RetryAfter.Milliseconds()
		}
		if !providerErr.RateLimit.ResetAt.IsZero() {
			data["resetAt"] = providerErr.RateLimit.ResetAt.UTC().Format("2006-01-02T15:04:05Z07:00")
		}
	}
	return &RPCError{
		Code:    CodeInternalError,
		Message: err.Error(),
		Data:    data,
	}
}

func (s *Server) writeResponse(output io.Writer, id json.RawMessage, result any, notify *RPCNotification, requestErr error) error {
	isNotification := len(id) == 0 || string(id) == "null"
	if requestErr != nil {
		if isNotification {
			return nil
		}
		return WriteJSON(output, &s.writeMu, RPCResponse{JSONRPC: "2.0", ID: id, Error: rpcErrorFor(requestErr)})
	}
	// Response before trailing notifications: session-scoped updates (for
	// example session/new's available_commands_update) reference an id the
	// client only learns from the response; writing them first led clients
	// to drop updates for unknown sessions.
	if !isNotification {
		if err := WriteJSON(output, &s.writeMu, RPCResponse{JSONRPC: "2.0", ID: id, Result: result}); err != nil {
			return err
		}
	}
	if notify != nil {
		return WriteJSON(output, &s.writeMu, notify)
	}
	return nil
}
