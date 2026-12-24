//go:build desktop_wails

package controller

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	acpHandoffOpenTag      = "<proton-acp-call"
	acpHandoffCloseTag     = "</proton-acp-call>"
	maxHandoffCallsPerTurn = 4
	defaultMaxMeshDepth    = 1
	defaultMaxHopsPerTurn  = 3
	defaultMaxParallelRead = 2
	defaultMeshTimeout     = 5 * time.Minute
	defaultMaxResultBytes  = 256 * 1024
)

// MeshBudget bounds pure-ACP many-to-many delegation to prevent loops,
// runaway fan-out, and oversized context feedback.
type MeshBudget struct {
	MaxDepth        int
	MaxHopsPerTurn  int
	MaxParallelRead int
	DefaultTimeout  time.Duration
	MaxResultBytes  int
}

func defaultMeshBudget() MeshBudget {
	return MeshBudget{
		MaxDepth:        defaultMaxMeshDepth,
		MaxHopsPerTurn:  defaultMaxHopsPerTurn,
		MaxParallelRead: defaultMaxParallelRead,
		DefaultTimeout:  defaultMeshTimeout,
		MaxResultBytes:  defaultMaxResultBytes,
	}
}

// MeshCall is a single pure-ACP routing edge executed by Desktop's hub router.
type MeshCall struct {
	CallID          string
	RootTurnID      string
	CallerAgentID   string
	CallerSessionID string
	TargetAgentID   string
	Profile         string
	Task            string
	Context         string
	Mutating        bool
	Depth           int
	Visited         []string
	Timeout         time.Duration
}

// ParsedHandoffCall represents one <proton-acp-call ...>task</proton-acp-call>
// block extracted from an external runtime's assistant output.
type ParsedHandoffCall struct {
	ID       string
	Target   string
	Profile  string
	Mutating bool
	Task     string
}

// MentionRoute represents an explicit leading @target task written by the user
// (for example, "@agility trace auth" or "@protonman explain router").
type MentionRoute struct {
	RawToken string
	Profile  string
	Target   string
	Mutating bool
	Task     string
}

func profileIsMutating(profile string) bool {
	return strings.ToLower(strings.TrimSpace(profile)) != "agility"
}

func normalizeHandoffProfile(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "agility":
		return "agility", true
	case "strength":
		return "strength", true
	case "intelligence":
		return "intelligence", true
	default:
		return "", false
	}
}

// ParseACPHandoffCalls extracts valid <proton-acp-call> blocks outside fenced
// markdown code blocks (``` or ~~~).
func ParseACPHandoffCalls(text string) []ParsedHandoffCall {
	if !strings.Contains(text, acpHandoffOpenTag) {
		return nil
	}
	unmasked := stripFencedCodeBlocks(text)
	var out []ParsedHandoffCall
	pos := 0
	for len(out) < maxHandoffCallsPerTurn {
		rel := strings.Index(unmasked[pos:], acpHandoffOpenTag)
		if rel < 0 {
			break
		}
		start := pos + rel
		afterName := start + len(acpHandoffOpenTag)
		if afterName >= len(unmasked) {
			break
		}
		nextCh := unmasked[afterName]
		if nextCh != ' ' && nextCh != '\t' && nextCh != '\n' && nextCh != '\r' && nextCh != '>' {
			pos = afterName
			continue
		}
		gtRel := strings.IndexByte(unmasked[afterName:], '>')
		if gtRel < 0 {
			break
		}
		attrText := unmasked[afterName : afterName+gtRel]
		bodyStart := afterName + gtRel + 1
		closeRel := strings.Index(unmasked[bodyStart:], acpHandoffCloseTag)
		if closeRel < 0 {
			break
		}
		body := strings.TrimSpace(unmasked[bodyStart : bodyStart+closeRel])
		pos = bodyStart + closeRel + len(acpHandoffCloseTag)
		if body == "" {
			continue
		}
		attrs := parseXMLAttrs(attrText)
		profile, ok := normalizeHandoffProfile(attrs["profile"])
		if !ok {
			continue
		}
		mutating := profileIsMutating(profile)
		if mode := strings.ToLower(strings.TrimSpace(attrs["mode"])); mode != "" {
			if mode == "read_only" || mode == "readonly" {
				mutating = false
			}
			// Fail closed: mode="mutating" never elevates a read-only profile such as agility.
		}
		out = append(out, ParsedHandoffCall{
			ID:       strings.TrimSpace(attrs["id"]),
			Target:   normalizeAgentID(attrs["target"]),
			Profile:  profile,
			Mutating: mutating,
			Task:     body,
		})
	}
	return out
}

// StripACPHandoffTags neutralizes nested handoff tags inside untrusted child
// outputs so delegated peers cannot inject spoofed delegation calls upward.
func StripACPHandoffTags(text string) string {
	if !strings.Contains(text, acpHandoffOpenTag) && !strings.Contains(text, acpHandoffCloseTag) {
		return text
	}
	out := strings.ReplaceAll(text, acpHandoffOpenTag, "&lt;proton-acp-call")
	out = strings.ReplaceAll(out, acpHandoffCloseTag, "&lt;/proton-acp-call&gt;")
	return out
}

func stripFencedCodeBlocks(input string) string {
	lines := strings.Split(input, "\n")
	var b strings.Builder
	b.Grow(len(input))
	fenceChar := byte(0)
	fenceLen := 0
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		if fenceChar == 0 {
			if fc, fl := detectFencePrefix(trimmed); fc != 0 {
				fenceChar = fc
				fenceLen = fl
			} else {
				b.WriteString(line)
			}
		} else {
			if fc, fl := detectFencePrefix(trimmed); fc == fenceChar && fl >= fenceLen && strings.TrimSpace(trimmed[fl:]) == "" {
				fenceChar = 0
				fenceLen = 0
			}
		}
		if i+1 < len(lines) {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func detectFencePrefix(trimmed string) (byte, int) {
	if len(trimmed) < 3 {
		return 0, 0
	}
	ch := trimmed[0]
	if ch != '`' && ch != '~' {
		return 0, 0
	}
	count := 0
	for count < len(trimmed) && trimmed[count] == ch {
		count++
	}
	if count >= 3 {
		return ch, count
	}
	return 0, 0
}

func parseXMLAttrs(raw string) map[string]string {
	attrs := make(map[string]string)
	i := 0
	for i < len(raw) {
		for i < len(raw) && (raw[i] == ' ' || raw[i] == '\t' || raw[i] == '\n' || raw[i] == '\r') {
			i++
		}
		nameStart := i
		for i < len(raw) && raw[i] != '=' && raw[i] != ' ' && raw[i] != '\t' && raw[i] != '\n' && raw[i] != '\r' {
			i++
		}
		name := strings.ToLower(strings.TrimSpace(raw[nameStart:i]))
		if name == "" {
			i++
			continue
		}
		for i < len(raw) && (raw[i] == ' ' || raw[i] == '\t') {
			i++
		}
		if i >= len(raw) || raw[i] != '=' {
			continue
		}
		i++
		for i < len(raw) && (raw[i] == ' ' || raw[i] == '\t') {
			i++
		}
		if i >= len(raw) {
			break
		}
		quote := raw[i]
		if quote != '"' && quote != '\'' {
			continue
		}
		i++
		valStart := i
		for i < len(raw) && raw[i] != quote {
			i++
		}
		attrs[name] = raw[valStart:i]
		if i < len(raw) {
			i++
		}
	}
	return attrs
}

// ParseLeadingMentionRoute checks for an explicit leading "@profile task" or
// "@runtime task" directive written by the user. File mentions containing "/"
// or "." are intentionally ignored.
func ParseLeadingMentionRoute(text string, knownRuntimes []string) (MentionRoute, bool) {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "@") {
		return MentionRoute{}, false
	}
	sep := strings.IndexAny(trimmed, " \t\n\r")
	if sep <= 1 {
		return MentionRoute{}, false
	}
	rawToken := trimmed[:sep]
	name := strings.ToLower(strings.TrimSpace(rawToken[1:]))
	task := strings.TrimSpace(trimmed[sep+1:])
	if name == "" || task == "" || strings.ContainsAny(name, `/\.:`) {
		return MentionRoute{}, false
	}
	switch name {
	case "agility":
		return MentionRoute{RawToken: rawToken, Profile: "agility", Mutating: false, Task: task}, true
	case "strength":
		return MentionRoute{RawToken: rawToken, Profile: "strength", Mutating: true, Task: task}, true
	case "intelligence":
		return MentionRoute{RawToken: rawToken, Profile: "intelligence", Mutating: true, Task: task}, true
	case "agy":
		name = AntigravityAgentID
	}
	for _, rt := range knownRuntimes {
		if normalizeAgentID(rt) == name {
			return MentionRoute{RawToken: rawToken, Profile: "agility", Target: name, Mutating: false, Task: task}, true
		}
	}
	return MentionRoute{}, false
}

// BuildACPMeshSystemPrompt returns the short pure-ACP handoff instruction appended
// via session/new._meta.antigravity.systemPrompt.append (or future standard ACP
// systemPrompt capability) without using MCP.
func BuildACPMeshSystemPrompt(callerID string, profiles []SubagentProfileSnapshot, enabledRuntimes []string) string {
	caller := normalizeAgentID(callerID)
	var peers []string
	for _, rt := range enabledRuntimes {
		id := normalizeAgentID(rt)
		if id == "" || id == caller || slices.Contains(peers, id) {
			continue
		}
		peers = append(peers, id)
	}
	if len(peers) == 0 {
		return ""
	}
	var profileDesc []string
	for _, sp := range profiles {
		rt := normalizeAgentID(sp.Runtime)
		if rt == "" {
			rt = ProtonmanAgentID
		}
		if rt == caller {
			continue
		}
		mode := "read_only"
		if sp.Mutating {
			mode = "mutating"
		}
		profileDesc = append(profileDesc, fmt.Sprintf("%s (default target=%s, %s)", sp.Profile, rt, mode))
	}
	var b strings.Builder
	b.WriteString("Pure ACP multi-agent delegation is enabled (no MCP). ")
	b.WriteString("To delegate a bounded task to another runtime, emit one or more tags at the end of your turn and stop:\n")
	b.WriteString(`<proton-acp-call target="<runtime>" profile="agility|strength|intelligence" mode="read_only|mutating">self-contained task</proton-acp-call>` + "\n")
	b.WriteString("Available target runtimes: " + strings.Join(peers, ", ") + ".\n")
	if len(profileDesc) > 0 {
		b.WriteString("Configured profiles: " + strings.Join(profileDesc, "; ") + ".\n")
	}
	b.WriteString("agility is always read-only; mutating requests prompt the user. The host runs each call over ACP and sends back [DELEGATED_RESULT ...] in the next turn. Do not call yourself.")
	return b.String()
}

// FormatDelegatedResultForParent wraps untrusted child output as bounded
// runtime evidence with nested handoff tags neutralized.
func FormatDelegatedResultForParent(call MeshCall, res delegatedSubagentResponse, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = defaultMaxResultBytes
	}
	body := StripACPHandoffTags(strings.TrimSpace(res.FinalText))
	if res.Status != "completed" && strings.TrimSpace(res.Error) != "" {
		errClean := StripACPHandoffTags(strings.TrimSpace(res.Error))
		if body == "" {
			body = "Error: " + errClean
		} else {
			body = body + "\nError: " + errClean
		}
	}
	body = truncateUTF8Bytes(body, maxBytes)
	var b strings.Builder
	fmt.Fprintf(&b, "[DELEGATED_RESULT id=%s caller=%s target=%s profile=%s status=%s",
		call.CallID, call.CallerAgentID, call.TargetAgentID, call.Profile, res.Status)
	if res.Model != "" {
		fmt.Fprintf(&b, " model=%s", res.Model)
	}
	b.WriteString("]\n")
	if body != "" {
		b.WriteString(body)
		b.WriteByte('\n')
	}
	if len(res.ChangedTargets) > 0 {
		b.WriteString("Changed targets: " + strings.Join(res.ChangedTargets, ", ") + "\n")
	}
	if len(res.Evidence) > 0 {
		var ev []string
		for _, e := range res.Evidence {
			if e.Target != "" {
				ev = append(ev, e.Tool+":"+e.Target)
			} else if e.Tool != "" {
				ev = append(ev, e.Tool)
			}
		}
		if len(ev) > 0 {
			b.WriteString("Evidence: " + strings.Join(ev, ", ") + "\n")
		}
	}
	b.WriteString("[/DELEGATED_RESULT]")
	return b.String()
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "\n… [truncated]"
}
