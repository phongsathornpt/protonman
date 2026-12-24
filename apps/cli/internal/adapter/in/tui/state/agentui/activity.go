package agentui

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	agentprofile "github.com/phongsathornpt/protonman/apps/cli/internal/core/agentprofile"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
)

// TargetExtractor extracts a human-readable target and resolved tool kind from raw tool arguments.
type TargetExtractor func(name string, kind tool.Kind, args json.RawMessage) (string, tool.Kind)

type ActivityIntent string

const (
	ActivityWaiting    ActivityIntent = "waiting"
	ActivityRoaming    ActivityIntent = "roaming"
	ActivityFarming    ActivityIntent = "farming"
	ActivitySkilling   ActivityIntent = "skilling"
	ActivityGanking    ActivityIntent = "ganking"
	ActivityPushing    ActivityIntent = "pushing"
	ActivityCare       ActivityIntent = "care"
	ActivityRetreating ActivityIntent = "retreating"
	ActivitySticking   ActivityIntent = "sticking"
	ActivityIntegrated ActivityIntent = "integrated"
	ActivityDefending  ActivityIntent = "defending"
	ActivityReady      ActivityIntent = "ready"
)

func (i ActivityIntent) Label() string {
	switch i {
	case ActivityWaiting:
		return "W8"
	case ActivityRoaming:
		return "Roaming"
	case ActivityFarming:
		return "Farming"
	case ActivitySkilling:
		return "Skilling"
	case ActivityGanking:
		return "Ganking"
	case ActivityPushing:
		return "Pushing"
	case ActivityCare:
		return "Care"
	case ActivityRetreating:
		return "B"
	case ActivitySticking:
		return "Sticking"
	case ActivityIntegrated:
		return "Integrated"
	case ActivityDefending:
		return "Defending"
	case ActivityReady:
		return "Ready"
	default:
		return ""
	}
}

// LegendCompact returns a single-line summary of the status labels for help and pane displays.
func LegendCompact() string {
	return "W8 queued · Roam explore · Farm read · Skill think · Gank search · Push edit · Defend test · B cancel · Ready done"
}

type Activity struct {
	Intent   ActivityIntent
	ToolName string
	ToolKind tool.Kind
	Target   string
	Label    string
}

func ActivityForState(profile agent.Profile, state agent.State) Activity {
	intent := defaultIntent(profile)
	switch state {
	case agent.StateQueued:
		intent = ActivityWaiting
	case agent.StateCanceling, agent.StateCanceled:
		intent = ActivityRetreating
	case agent.StateFailed, agent.StateInterrupted:
		intent = ActivityCare
	case agent.StateCompleted, agent.StateResumed:
		intent = ActivityReady
	}
	return activity(intent, "", "", "")
}

func ActivityFromEvent(ev agent.Event, extract TargetExtractor) Activity {
	switch ev.Kind {
	case agent.EventAgentQueued:
		return activity(ActivityWaiting, "", "", "")
	case agent.EventAgentStarted:
		return activity(defaultIntent(ev.Profile), "", "", "")
	case agent.EventAgentResultAvailable:
		return activity(ActivitySticking, "", "", "")
	case agent.EventAgentResultConsumed:
		if errors.Is(ev.Err, context.Canceled) {
			return activity(ActivityRetreating, "", "", "")
		}
		if ev.Err != nil {
			return activity(ActivityCare, "", "", "")
		}
		return activity(ActivityIntegrated, "", "", "")
	case agent.EventAgentFailed:
		if errors.Is(ev.Err, context.Canceled) {
			return activity(ActivityRetreating, "", "", "")
		}
		return activity(ActivityCare, "", "", "")
	case agent.EventAgentCompleted:
		return activity(ActivityReady, "", "", "")
	}
	if ev.Call == nil {
		return activity(defaultIntent(ev.Profile), "", "", "")
	}
	var target string
	var kind tool.Kind
	if extract != nil {
		target, kind = extract(ev.Call.Name, "", ev.Call.Arguments)
	}
	return activity(intentForTool(kind, target, ev.Profile), ev.Call.Name, kind, target)
}

func (a Activity) String() string { return strings.TrimSpace(a.Label) }

func activity(intent ActivityIntent, toolName string, kind tool.Kind, target string) Activity {
	label := intent.Label()
	target = strings.TrimSpace(target)
	if target != "" {
		label += " · " + target
	}
	return Activity{Intent: intent, ToolName: toolName, ToolKind: kind, Target: target, Label: label}
}

func defaultIntent(profile agent.Profile) ActivityIntent {
	switch profile {
	case agentprofile.ProfileIntelligence:
		return ActivitySkilling
	case agentprofile.ProfileStrength:
		return ActivityPushing
	default:
		return ActivityRoaming
	}
}

func intentForTool(kind tool.Kind, target string, profile agent.Profile) ActivityIntent {
	switch kind {
	case tool.KindGrep:
		return ActivityGanking
	case tool.KindRead, tool.KindGit, tool.KindWeb, tool.KindMCP:
		return ActivityFarming
	case tool.KindEdit:
		return ActivityPushing
	case tool.KindBash:
		if looksLikeVerification(target) {
			return ActivityDefending
		}
		return ActivityPushing
	case tool.KindCompute:
		return ActivitySkilling
	case tool.KindAgent:
		return ActivitySticking
	default:
		return defaultIntent(profile)
	}
}

// looksLikeVerification classifies bash activity as empirical verification.
// It delegates to the canonical core classifier first; turn-engine verification
// gating stays fail-closed on make because recipes are arbitrary, but
// presentation may still label the well-known make verifiers as Defending.
func looksLikeVerification(target string) bool {
	if _, ok := tool.VerificationCommand(target); ok {
		return true
	}
	fields := strings.Fields(target)
	if len(fields) < 2 || fields[0] != "make" {
		return false
	}
	switch fields[1] {
	case "test", "lint":
		return true
	}
	return false
}
