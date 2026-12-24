package toolcall

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/base/contextutil"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/packages/shared/pathutil"
)

func (s *Service) guardCall(ctx context.Context, request permission.Request) error {
	s.mu.RLock()
	guard := s.guard
	s.mu.RUnlock()
	if guard == nil {
		return nil
	}
	return guard(ctx, request)
}

func (s *Service) authorize(ctx context.Context, request permission.Request) (permission.Resolution, error) {
	staticDecision := s.policy.Evaluate(request)
	switch staticDecision.Action {
	case permission.ActionDeny:
		return permission.Resolution{
			Action: permission.ActionDeny,
			Reason: staticDecision.Reason,
		}, nil
	case permission.ActionAllow:
		return permission.Resolution{
			Action: permission.ActionAllow,
			Reason: staticDecision.Reason,
		}, nil
	}

	s.mu.RLock()
	_, granted := s.grants[request.Key()]
	mode := s.mode
	prompt := s.prompt
	sessionGrantsEnabled := s.sessionGrantsEnabled
	outsideWorkspaceWritesAsk := s.outsideWorkspaceWritesAsk
	s.mu.RUnlock()
	if mode == permission.ModeDeny {
		return permission.Resolution{
			Action: permission.ActionDeny,
			Reason: "deny mode",
		}, nil
	}
	if request.ToolKind == permission.ToolAgent && (mode == permission.ModeAsk || mode == permission.ModeAuto) {
		return permission.Resolution{Action: permission.ActionAllow, Reason: "subagent orchestration is allowed"}, nil
	}
	if taskMetadataAutoAllowed(request) && (mode == permission.ModeAsk || mode == permission.ModeAuto) {
		return permission.Resolution{Action: permission.ActionAllow, Reason: "safe task metadata transition is allowed"}, nil
	}
	if granted && sessionGrantsEnabled && request.Effect == tool.CommandEffectReadOnly && request.Risk == tool.CommandRiskNormal {
		return permission.Resolution{
			Action: permission.ActionAllow,
			Reason: "allowed by session grant",
		}, nil
	}

	if mode == permission.ModeAlwaysApprove && outsideWorkspaceWritesAsk && s.targetsOutsideWorkspace(request) {
		mode = permission.ModeAsk
	}

	switch mode {
	case permission.ModeAlwaysApprove:
		return permission.Resolution{
			Action: permission.ActionAllow,
			Reason: "always-approve mode",
		}, nil
	case permission.ModeAsk, permission.ModeAuto:
		if prompt == nil {
			return permission.Resolution{
				Action: permission.ActionDeny,
				Reason: "no permission prompt is configured",
			}, nil
		}
		resolution, err := prompt(ctx, request)
		if err != nil {
			return permission.Resolution{
				Action: permission.ActionDeny,
				Reason: "permission prompt failed: " + err.Error(),
			}, fmt.Errorf("permission prompt: %w", err)
		}
		if resolution.Action != permission.ActionAllow && resolution.Action != permission.ActionDeny {
			return permission.Resolution{
				Action: permission.ActionDeny,
				Reason: "permission prompt returned an invalid decision",
			}, nil
		}
		if resolution.Reason == "" {
			resolution.Reason = "interactive permission decision"
		}
		if resolution.Action == permission.ActionDeny {
			resolution.Scope = permission.GrantScopeOnce
		}
		if resolution.Scope != permission.GrantScopeOnce && resolution.Scope != permission.GrantScopeSession {
			resolution.Scope = permission.GrantScopeOnce
		}
		if resolution.Scope == permission.GrantScopeSession && (!sessionGrantsEnabled || !permission.SessionGrantEligible(request)) {
			resolution.Scope = permission.GrantScopeOnce
		}
		return resolution, nil
	default:
		return permission.Resolution{
			Action: permission.ActionDeny,
			Reason: "invalid permission mode",
		}, nil
	}
}

func (s *Service) targetsOutsideWorkspace(request permission.Request) bool {
	if len(request.Arguments) == 0 {
		return false
	}
	s.mu.RLock()
	roots := append([]string(nil), s.authorizedRoots...)
	s.mu.RUnlock()
	ws := s.mutationWorkspace
	baseRoot := ""
	switch {
	case len(roots) > 0:
		baseRoot = roots[0]
	case ws != nil:
		baseRoot = ws.Root()
	default:
		return false
	}
	withinAuthorized := func(candidate string) bool {
		clean := filepath.Clean(candidate)
		resolved, err := pathutil.Canonical(clean)
		if err != nil {
			// Fail closed when canonical resolution fails (for example, dangling symlinks
			// or unreadable ancestors) so always-approve escalates to ask.
			return false
		}
		if len(roots) > 0 {
			for _, root := range roots {
				if pathutil.IsLexicallyWithin(resolved, root) {
					return true
				}
			}
			return false
		}
		return ws.IsWithinAuthorizedRoot(resolved)
	}
	resolve := func(base, target string) (absPath string, ok bool, homeFailed bool) {
		target = strings.TrimSpace(target)
		if target == "" {
			return "", false, false
		}
		if target == "~" || strings.HasPrefix(target, "~/") {
			home, err := os.UserHomeDir()
			if err != nil || strings.TrimSpace(home) == "" {
				return "", false, true
			}
			if target == "~" {
				target = home
			} else {
				target = filepath.Join(home, target[2:])
			}
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(base, target)
		}
		abs, err := filepath.Abs(target)
		if err != nil {
			return "", false, true
		}
		return filepath.Clean(abs), true, false
	}
	switch request.ToolKind {
	case permission.ToolEdit:
		var input struct {
			FilePath string `json:"filePath"`
			Path     string `json:"path"`
		}
		if err := json.Unmarshal(request.Arguments, &input); err != nil {
			return true
		}
		target := input.FilePath
		if strings.TrimSpace(target) == "" {
			target = input.Path
		}
		abs, ok, homeFailed := resolve(baseRoot, target)
		if homeFailed {
			return true
		}
		return ok && !withinAuthorized(abs)
	case permission.ToolBash:
		var input struct {
			Command string `json:"command"`
			Cwd     string `json:"cwd"`
		}
		if err := json.Unmarshal(request.Arguments, &input); err != nil {
			return true
		}
		analysis := tool.AnalyzeCommand(input.Command)
		if analysis.Effect == tool.CommandEffectReadOnly {
			return false
		}
		base := baseRoot
		if strings.TrimSpace(input.Cwd) != "" {
			cwdAbs, ok, homeFailed := resolve(baseRoot, input.Cwd)
			if homeFailed || !ok {
				return true
			}
			if !withinAuthorized(cwdAbs) {
				return true
			}
			base = cwdAbs
		}
		affectedPaths := tool.CommandMutationPaths(input.Command)
		if analysis.Effect == tool.CommandEffectMutating && len(affectedPaths) == 0 {
			return true
		}
		for _, affected := range affectedPaths {
			abs, ok, homeFailed := resolve(base, affected)
			if homeFailed || !ok || !withinAuthorized(abs) {
				return true
			}
		}
		return false
	case permission.ToolRead, permission.ToolGrep, permission.ToolGit,
		permission.ToolWeb, permission.ToolTask, permission.ToolAgent,
		permission.ToolCompute, permission.ToolQuestion, permission.ToolMCP:
		return false
	default:
		return request.Effect != tool.CommandEffectReadOnly
	}
}

func (s *Service) rememberGrant(key permission.GrantKey) {
	s.mu.Lock()
	if s.sessionGrantsEnabled {
		s.grants[key] = struct{}{}
	}
	s.mu.Unlock()
}

func permissionDetail(definition tool.Definition, arguments json.RawMessage) string {
	if definition.PermissionDetailKey == "" {
		return string(arguments)
	}

	fields := make(map[string]json.RawMessage)
	if err := json.Unmarshal(arguments, &fields); err != nil {
		return string(arguments)
	}
	field, ok := fields[definition.PermissionDetailKey]
	if !ok {
		return string(arguments)
	}
	var value string
	if err := json.Unmarshal(field, &value); err == nil {
		return value
	}
	return string(field)
}

func (s *Service) executionContext(parent context.Context, definition tool.Definition) (context.Context, context.CancelFunc) {
	if definition.ExecutionTimeoutPolicy == tool.ExecutionTimeoutCallerBounded {
		return context.WithCancel(parent)
	}
	s.mu.RLock()
	timeout := s.executionTimeout
	s.mu.RUnlock()
	return boundedContext(parent, timeout)
}

func (s *Service) permissionContext(parent context.Context) (context.Context, context.CancelFunc) {
	s.mu.RLock()
	timeout := s.permissionTimeout
	s.mu.RUnlock()
	return boundedContext(parent, timeout)
}

func boundedContext(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	return contextutil.OptionalTimeout(parent, timeout)
}
