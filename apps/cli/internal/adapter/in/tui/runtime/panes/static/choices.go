package static

// Choice represents one static label/description row in a selector pane.
type Choice struct {
	Label string
	Desc  string
}

// LowConcurrencyChoices returns the options displayed in the low-concurrency pane.
func LowConcurrencyChoices() []Choice {
	return []Choice{
		{Label: "Auto", Desc: "use provider/model recommendation"},
		{Label: "On", Desc: "force low concurrency for this model"},
		{Label: "Off", Desc: "disable low concurrency"},
	}
}

// PermissionModeChoices returns the options displayed in the permission-mode pane.
func PermissionModeChoices() []Choice {
	return []Choice{
		{Label: "Ask", Desc: "prompt before guarded calls"},
		{Label: "Plan", Desc: "temporary read-only guard · research and plan only"},
		{Label: "Always Approve", Desc: "skip interactive prompts; fail-closed policy still applies"},
	}
}

// ClampStep moves idx by delta and clamps it inside [0, count-1].
func ClampStep(idx, delta, count int) int {
	if count <= 0 {
		return 0
	}
	next := idx + delta
	if next < 0 {
		return 0
	}
	if next >= count {
		return count - 1
	}
	return next
}

// EffectiveStatus formats the low-concurrency effective status line.
func EffectiveStatus(effective bool, modelID string) string {
	if modelID == "" {
		return "Effective  off · no active model"
	}
	state := "off"
	if effective {
		state = "on"
	}
	return "Effective  " + state + " · " + modelID
}
