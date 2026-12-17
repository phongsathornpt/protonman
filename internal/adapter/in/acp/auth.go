package acp

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

var errAuthRequired = errors.New("authentication required")

// AuthControl allows the composition root to provide ACP authentication
// methods without coupling the protocol adapter to provider credentials.
type AuthControl struct {
	Methods      []AuthMethod
	Status       func(context.Context) (AuthStatusResult, error)
	Authenticate func(context.Context, string) error
	Logout       func(context.Context) error
}

func WithAuthControl(control AuthControl) Option {
	return func(server *Server) {
		if control.Methods == nil {
			control.Methods = []AuthMethod{}
		}
		copyControl := control
		server.authControl = &copyControl
	}
}

func (s *Server) authMethods() []AuthMethod {
	if s == nil || s.authControl == nil || len(s.authControl.Methods) == 0 {
		return []AuthMethod{}
	}
	out := make([]AuthMethod, len(s.authControl.Methods))
	copy(out, s.authControl.Methods)
	return out
}

func (s *Server) authStatus(ctx context.Context) (AuthStatusResult, error) {
	if s != nil && s.authControl != nil && s.authControl.Status != nil {
		result, err := s.authControl.Status(ctx)
		if err != nil {
			return AuthStatusResult{}, fmt.Errorf("query authentication status: %w", err)
		}
		if strings.TrimSpace(result.State) == "" {
			result.State = "unknown"
		}
		return result, nil
	}
	return AuthStatusResult{State: "not_required"}, nil
}

func (s *Server) requireAuthenticated(ctx context.Context) error {
	status, err := s.authStatus(ctx)
	if err != nil {
		return err
	}
	if strings.TrimSpace(status.State) == "unauthenticated" {
		return errAuthRequired
	}
	return nil
}

func (s *Server) authenticateMethod(ctx context.Context, methodID string) error {
	methodID = strings.TrimSpace(methodID)
	if methodID == "" {
		return invalidParamsf("methodId is required")
	}
	var found bool
	for _, method := range s.authMethods() {
		if method.ID == methodID {
			found = true
			break
		}
	}
	if !found {
		return invalidParamsf("unknown authentication method %q", methodID)
	}
	if s.authControl == nil || s.authControl.Authenticate == nil {
		return invalidParamsf("authentication method %q is not implemented", methodID)
	}
	if err := s.authControl.Authenticate(ctx, methodID); err != nil {
		return fmt.Errorf("authenticate: %w", err)
	}
	return nil
}

func (s *Server) logout(ctx context.Context) error {
	if s.authControl != nil && s.authControl.Logout != nil {
		if err := s.authControl.Logout(ctx); err != nil {
			return fmt.Errorf("logout: %w", err)
		}
	}
	return nil
}

func authStatusNotification(result AuthStatusResult) *RPCNotification {
	return &RPCNotification{
		JSONRPC: "2.0",
		Method:  "auth/status_update",
		Params:  result,
	}
}
