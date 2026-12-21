//go:build desktop || desktop_gio

package shell

import (
	"gioui.org/layout"

	settingscomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/settings"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
)

func permissionSettingsDraft(snapshot controller.PermissionSettingsSnapshot) settingscomponent.PermissionsDraft {
	rules := make([]settingscomponent.PermissionRuleItem, 0, len(snapshot.Rules))
	for _, rule := range snapshot.Rules {
		rules = append(rules, settingscomponent.PermissionRuleItem{
			Action:      rule.Action,
			Tool:        rule.Tool,
			Pattern:     rule.Pattern,
			PatternMode: rule.PatternMode,
		})
	}
	return settingscomponent.PermissionsDraft{
		Mode:           snapshot.Mode,
		DefaultAction:  snapshot.DefaultAction,
		Rules:          rules,
		ProtectedPaths: append([]string(nil), snapshot.ProtectedPaths...),
		Approval: settingscomponent.PermissionApprovalInput{
			SessionGrants:          snapshot.Approval.SessionGrants,
			InteractiveReview:      snapshot.Approval.InteractiveReview,
			OutsideWorkspaceWrites: snapshot.Approval.OutsideWorkspaceWrites,
		},
	}
}

func permissionSettingsSnapshot(draft settingscomponent.PermissionsDraft) controller.PermissionSettingsSnapshot {
	rules := make([]controller.PermissionRuleSnapshot, 0, len(draft.Rules))
	for _, rule := range draft.Rules {
		rules = append(rules, controller.PermissionRuleSnapshot{
			Action:      rule.Action,
			Tool:        rule.Tool,
			Pattern:     rule.Pattern,
			PatternMode: rule.PatternMode,
		})
	}
	return controller.PermissionSettingsSnapshot{
		Mode:           draft.Mode,
		DefaultAction:  draft.DefaultAction,
		Rules:          rules,
		ProtectedPaths: append([]string(nil), draft.ProtectedPaths...),
		Approval: controller.PermissionApprovalSnapshot{
			SessionGrants:          draft.Approval.SessionGrants,
			InteractiveReview:      draft.Approval.InteractiveReview,
			OutsideWorkspaceWrites: draft.Approval.OutsideWorkspaceWrites,
		},
	}
}

func (s *Shell) cachedPermissionDraftFor(snapshot controller.Snapshot) settingscomponent.PermissionsDraft {
	if s.permissionDraftSet && s.permissionDraftRevision == snapshot.Revision {
		return s.cachedPermissionDraft
	}
	draft := permissionSettingsDraft(snapshot.PermissionSettings)
	s.cachedPermissionDraft = draft
	s.permissionDraftRevision = snapshot.Revision
	s.permissionDraftSet = true
	return draft
}

func (s *Shell) layoutPermissionsPanel(gtx layout.Context, snapshot controller.Snapshot) layout.Dimensions {
	_, remoteActive := activeRemoteConnection(snapshot)
	return s.settingsComponent.LayoutPermissions(gtx, settingscomponent.PermissionsInput{
		Chrome:              s.settingsChrome(),
		Draft:               s.cachedPermissionDraftFor(snapshot),
		Error:               snapshot.PermissionSettingsError,
		Saving:              snapshot.PermissionSettingsSaving,
		Loading:             !snapshot.PermissionSettingsLoaded && !snapshot.PermissionSettingsUnsupported && snapshot.Connection == controller.ConnectionConnected,
		Unsupported:         snapshot.PermissionSettingsUnsupported,
		RemoteSessionActive: remoteActive,
		OnOpenRemote: func() {
			s.settingsComponent.NavigateToTab(settingscomponent.RemoteTab)
		},
		OnSave: func(draft settingscomponent.PermissionsDraft, onDone func(error)) {
			if s.bind.SavePermissionSettings == nil {
				if onDone != nil {
					onDone(nil)
				}
				return
			}
			s.bind.SavePermissionSettings(permissionSettingsSnapshot(draft), onDone)
		},
	})
}
