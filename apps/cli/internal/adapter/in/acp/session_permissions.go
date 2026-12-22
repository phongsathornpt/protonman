package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
)

const (
	methodPermissionsGet  = "_protonman/permissions/get"
	methodPermissionsSave = "_protonman/permissions/save"
)

// PermissionRuleInfo is the wire representation of one static permission rule.
type PermissionRuleInfo struct {
	Action      string `json:"action"`
	Tool        string `json:"tool"`
	Pattern     string `json:"pattern"`
	PatternMode string `json:"patternMode,omitempty"`
}

// PermissionApprovalInfo mirrors the interactive permission behavior switches.
type PermissionApprovalInfo struct {
	SessionGrants          bool `json:"sessionGrants"`
	InteractiveReview      bool `json:"interactiveReview"`
	OutsideWorkspaceWrites bool `json:"outsideWorkspaceWrites"`
}

// ProtonmanPermissionsResult is the complete permission settings payload
// exchanged with native clients.
type ProtonmanPermissionsResult struct {
	Mode           string                 `json:"mode"`
	DefaultAction  string                 `json:"defaultAction"`
	Rules          []PermissionRuleInfo   `json:"rules"`
	ProtectedPaths []string               `json:"protectedPaths"`
	Approval       PermissionApprovalInfo `json:"approval"`
}

// PermissionsControl wires permission settings get/save callbacks into the ACP
// server while keeping config persistence and policy ownership in the
// composition root.
type PermissionsControl struct {
	Get                      func(ctx context.Context) (ProtonmanPermissionsResult, error)
	Save                     func(ctx context.Context, params ProtonmanPermissionsResult) (ProtonmanPermissionsResult, error)
	InteractiveReviewEnabled func() bool
}

// WithPermissionsControl wires permission management capabilities into ACP.
func WithPermissionsControl(control PermissionsControl) Option {
	return func(server *Server) {
		server.permissionsControl = &control
	}
}

func permissionsControlFor(server *Server) (PermissionsControl, bool) {
	if server == nil || server.permissionsControl == nil {
		return PermissionsControl{}, false
	}
	return *server.permissionsControl, true
}

func (s *Server) interactiveReviewEnabled() bool {
	if control, ok := permissionsControlFor(s); ok && control.InteractiveReviewEnabled != nil {
		return control.InteractiveReviewEnabled()
	}
	return true
}

func (s *Server) dispatchPermissions(ctx context.Context, request RPCRequest) (any, bool, error) {
	switch request.Method {
	case methodPermissionsGet:
		control, ok := permissionsControlFor(s)
		if !ok || control.Get == nil {
			return nil, true, fmt.Errorf("permission settings are unavailable")
		}
		result, err := control.Get(ctx)
		if err != nil {
			return nil, true, err
		}
		return normalizePermissionsResult(result), true, nil

	case methodPermissionsSave:
		control, ok := permissionsControlFor(s)
		if !ok || control.Save == nil {
			return nil, true, fmt.Errorf("permission settings are unavailable")
		}
		var params ProtonmanPermissionsResult
		if err := json.Unmarshal(request.Params, &params); err != nil {
			return nil, true, invalidParams(fmt.Errorf("decode %s: %w", methodPermissionsSave, err))
		}
		result, err := control.Save(ctx, params)
		if err != nil {
			return nil, true, err
		}
		result = normalizePermissionsResult(result)
		s.applySessionPermissionState(result)
		return result, true, nil

	default:
		return nil, false, nil
	}
}

func normalizePermissionsResult(result ProtonmanPermissionsResult) ProtonmanPermissionsResult {
	result.Mode = strings.TrimSpace(result.Mode)
	result.DefaultAction = strings.TrimSpace(result.DefaultAction)
	if result.Rules == nil {
		result.Rules = []PermissionRuleInfo{}
	}
	if result.ProtectedPaths == nil {
		result.ProtectedPaths = []string{}
	}
	return result
}

func disabledInteractiveReviewPrompt(context.Context, permission.Request) (permission.Resolution, error) {
	return permission.Resolution{
		Action: permission.ActionDeny,
		Reason: "interactive permission review is disabled",
	}, nil
}

// applySessionPermissionState applies behavior switches that live on resident
// per-session tool services. Rules and default action share the policy pointer
// and are already live; mode applies to future sessions through the parent
// service.
func (s *Server) applySessionPermissionState(result ProtonmanPermissionsResult) {
	s.mu.Lock()
	sessions := make([]*Session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		sessions = append(sessions, sess)
	}
	s.mu.Unlock()
	for _, sess := range sessions {
		if sess == nil || sess.service == nil {
			continue
		}
		sess.service.SetSessionGrantsEnabled(result.Approval.SessionGrants)
		sess.service.SetOutsideWorkspaceWritesAsk(result.Approval.OutsideWorkspaceWrites)
		var prompt permission.Prompt
		if result.Approval.InteractiveReview {
			if s.permissions != nil {
				prompt = s.permissions.prompt(sess.id)
			}
		} else {
			prompt = disabledInteractiveReviewPrompt
		}
		sess.service.SetPrompt(prompt)
		sess.agents.SetPrompt(prompt)
	}
}
