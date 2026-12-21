//go:build desktop || desktop_gio

// Package sshconnect owns the desktop Settings -> Remote surface using a
// Master -> Detail flow (saved connection list -> profile detail editor),
// inline validation, secret visibility toggles, collapsed connection logs,
// two-step delete confirmation, and actionable error recovery. Application
// persistence and SSH transport stay outside.
package sshconnect

import (
	"fmt"
	"image"
	"image/color"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

const compactBreakpointDp = 680

type viewMode uint8

const (
	viewList viewMode = iota
	viewDetail
)

type LogEntry struct {
	At   time.Time
	Text string
}

type Profile struct {
	ID              string
	Name            string
	Host            string
	Port            int
	User            string
	AuthMethod      string
	PrivateKeyPath  string
	RemoteWorkspace string
	KeepAlive       bool
	ForwardAgent    bool
	State           string
	LatencyMs       int64
	AuthMethodLabel string
	HostKey         string
	ConnectedAt     time.Time
	Error           string
	Logs            []LogEntry
}

// ProfileDraft is emitted to the shell for persistence/connect callbacks.
type ProfileDraft struct {
	ID              string
	Name            string
	Host            string
	Port            int
	User            string
	AuthMethod      string
	PrivateKeyPath  string
	RemoteWorkspace string
	KeepAlive       bool
	ForwardAgent    bool
	Password        string
	Passphrase      string
}

type Input struct {
	Chrome        uikit.Chrome
	Items         []Profile
	ActiveID      string
	Error         string
	Async         bool
	GuardBar      func(layout.Context) layout.Dimensions
	OnWake        func()
	OnSelect      func(string)
	OnNew         func()
	OnBack        func()
	OnRequestBack func(func())
	OnClose       func()
	OnDelete      func(string) error
	OnSave        func(ProfileDraft) (string, error)
	OnTest        func(id, password, passphrase string) error
	OnConnect     func(id, password, passphrase string) error
	OnDisconnect  func(id string) error
	OnOpenSession func(id string) error
	OnBrowseKey   func() (string, error)
}

type sshOpResult struct {
	seq       uint64
	action    string
	targetID  string
	savedID   string
	saved     ProfileDraft
	browseKey string
	deletedID string
	closeOK   bool
	err       error
}

type fieldErrors struct {
	name      string
	host      string
	port      string
	user      string
	key       string
	workspace string
}

func (e fieldErrors) any() bool {
	return e.name != "" || e.host != "" || e.port != "" || e.user != "" || e.key != "" || e.workspace != ""
}

func (e fieldErrors) first() string {
	for _, msg := range [...]string{e.name, e.host, e.port, e.user, e.key, e.workspace} {
		if msg != "" {
			return msg
		}
	}
	return ""
}

type rowButtonSet struct {
	card       widget.Clickable
	edit       widget.Clickable
	connect    widget.Clickable
	disconnect widget.Clickable
	open       widget.Clickable
	copyFix    widget.Clickable
}

type Component struct {
	mode              viewMode
	selectedID        string
	awaitingSavedID   string
	loaded            bool
	loadedFingerprint string
	inputFingerprint  string
	lastInputProfile  Profile
	hasInputProfile   bool
	lastUptimeAt      time.Time
	lastUptimeSec     int64
	lastUptimeLabel   string
	loadedDraft       ProfileDraft
	draft             ProfileDraft
	dirty             bool
	localError        string
	lastInputError    string
	dismissedError    string
	saveStatus        string
	fieldErrs         fieldErrors
	lastFailedOp      string
	copiedFixAt       time.Time
	copiedFixKey      string
	logExpanded       bool
	showPassword      bool
	showPassphrase    bool
	confirmDeleteID   string

	opSeq      uint64
	busyAction string
	busyID     string
	opResult   chan sshOpResult

	pendingPrompt string
	pendingAction func()

	listScroll   layout.List
	detailScroll layout.List

	nameEditor       widget.Editor
	hostEditor       widget.Editor
	portEditor       widget.Editor
	userEditor       widget.Editor
	keyEditor        widget.Editor
	workspaceEditor  widget.Editor
	passwordEditor   widget.Editor
	passphraseEditor widget.Editor

	newButton            widget.Clickable
	emptyNewButton       widget.Clickable
	backToListButton     widget.Clickable
	saveButton           widget.Clickable
	discardChangesButton widget.Clickable
	testButton           widget.Clickable
	disconnectButton     widget.Clickable
	primaryButton        widget.Clickable
	browseButton         widget.Clickable
	togglePassButton     widget.Clickable
	togglePhraseButton   widget.Clickable
	toggleLogButton      widget.Clickable
	deleteButton         widget.Clickable
	confirmDeleteButton  widget.Clickable
	cancelDeleteButton   widget.Clickable
	retryButton          widget.Clickable
	copyFixButton        widget.Clickable
	stayButton           widget.Clickable
	discardButton        widget.Clickable

	rowButtons    map[string]*rowButtonSet
	authButtons   map[string]*widget.Clickable
	switchButtons map[string]*widget.Clickable
}

func New() *Component {
	return &Component{
		mode:             viewList,
		listScroll:       layout.List{Axis: layout.Vertical},
		detailScroll:     layout.List{Axis: layout.Vertical},
		rowButtons:       make(map[string]*rowButtonSet),
		authButtons:      make(map[string]*widget.Clickable),
		switchButtons:    make(map[string]*widget.Clickable),
		nameEditor:       widget.Editor{SingleLine: true, MaxLen: 120},
		hostEditor:       widget.Editor{SingleLine: true, MaxLen: 512},
		portEditor:       widget.Editor{SingleLine: true, MaxLen: 5},
		userEditor:       widget.Editor{SingleLine: true, MaxLen: 256},
		keyEditor:        widget.Editor{SingleLine: true, MaxLen: 4096},
		workspaceEditor:  widget.Editor{SingleLine: true, MaxLen: 4096},
		passwordEditor:   widget.Editor{SingleLine: true, MaxLen: 1024, Mask: '•'},
		passphraseEditor: widget.Editor{SingleLine: true, MaxLen: 1024, Mask: '•'},
	}
}

// Reset clears transient interaction state and returns to the connection list.
func (c *Component) Reset() {
	if c == nil {
		return
	}
	c.opSeq++
	c.busyAction = ""
	c.busyID = ""
	c.opResult = nil
	c.pendingAction = nil
	c.pendingPrompt = ""
	c.mode = viewList
	c.selectedID = ""
	c.awaitingSavedID = ""
	c.loaded = false
	c.loadedFingerprint = ""
	c.inputFingerprint = ""
	c.hasInputProfile = false
	c.loadedDraft = ProfileDraft{}
	c.draft = ProfileDraft{}
	c.dirty = false
	c.localError = ""
	c.lastInputError = ""
	c.dismissedError = ""
	c.saveStatus = ""
	c.fieldErrs = fieldErrors{}
	c.lastFailedOp = ""
	c.logExpanded = false
	c.confirmDeleteID = ""
	c.resetSecretVisibility()
	c.passwordEditor.SetText("")
	c.passphraseEditor.SetText("")
}

func (c *Component) resetSecretVisibility() {
	c.showPassword = false
	c.showPassphrase = false
	c.passwordEditor.Mask = '•'
	c.passphraseEditor.Mask = '•'
}

// OpenList transitions cleanly to the saved connections list.
func (c *Component) OpenList() {
	if c == nil {
		return
	}
	c.mode = viewList
	c.selectedID = ""
	c.awaitingSavedID = ""
	c.loaded = false
	c.hasInputProfile = false
	c.dirty = false
	c.localError = ""
	c.saveStatus = ""
	c.fieldErrs = fieldErrors{}
	c.lastFailedOp = ""
	c.confirmDeleteID = ""
	c.pendingAction = nil
	c.pendingPrompt = ""
	c.resetSecretVisibility()
	c.passwordEditor.SetText("")
	c.passphraseEditor.SetText("")
	c.listScroll.Position = layout.Position{}
}

// EditProfile opens Detail View for the given saved profile ID.
func (c *Component) EditProfile(id string) {
	if c == nil || strings.TrimSpace(id) == "" {
		return
	}
	c.mode = viewDetail
	c.selectedID = id
	c.loaded = false
	c.confirmDeleteID = ""
	c.detailScroll.Position = layout.Position{}
}

// InDetail reports whether the component is currently displaying Detail View.
func (c *Component) InDetail() bool {
	return c != nil && c.mode == viewDetail
}

// Dirty reports whether the active Detail View has unsaved edits.
func (c *Component) Dirty() bool {
	return c != nil && c.mode == viewDetail && c.dirty
}

// Discard drops pending edits in Detail View and resets inline errors.
func (c *Component) Discard() {
	if c == nil {
		return
	}
	c.pendingAction = nil
	c.pendingPrompt = ""
	c.confirmDeleteID = ""
	c.localError = ""
	c.fieldErrs = fieldErrors{}
	c.lastFailedOp = ""
	c.saveStatus = ""
	c.dismissedError = c.lastInputError
	c.resetSecretVisibility()
	if c.selectedID == "" {
		c.loadEmptyDefault()
		c.mode = viewList
		return
	}
	c.draft = c.loadedDraft
	c.dirty = false
	c.setEditors(c.draft)
}

// HandleEscape consumes inner transient UI (such as delete confirmation).
// Settings handles stepping back from Detail to List with the unified guard.
func (c *Component) HandleEscape() bool {
	if c == nil {
		return false
	}
	if c.confirmDeleteID != "" {
		c.confirmDeleteID = ""
		return true
	}
	return false
}

// RequestClose closes immediately when clean, or shows the inline discard
// confirmation bar when unsaved edits are present in Detail View.
func (c *Component) RequestClose(onClose func()) {
	if c == nil || onClose == nil {
		return
	}
	if c.Dirty() {
		c.pendingPrompt = "Discard unsaved connection changes and close?"
		c.pendingAction = onClose
		return
	}
	onClose()
}

func (c *Component) SelectedID() string { return c.selectedID }

// NameEditor exposes the connection-name editor for focus restoration.
func (c *Component) NameEditor() *widget.Editor { return &c.nameEditor }

func (c *Component) AuthButton(method string) *widget.Clickable {
	if c.authButtons == nil {
		c.authButtons = make(map[string]*widget.Clickable)
	}
	btn := c.authButtons[method]
	if btn == nil {
		btn = new(widget.Clickable)
		c.authButtons[method] = btn
	}
	return btn
}

func (c *Component) SwitchButton(key string) *widget.Clickable {
	if c.switchButtons == nil {
		c.switchButtons = make(map[string]*widget.Clickable)
	}
	btn := c.switchButtons[key]
	if btn == nil {
		btn = new(widget.Clickable)
		c.switchButtons[key] = btn
	}
	return btn
}

func (c *Component) buttonsFor(id string) *rowButtonSet {
	if c.rowButtons == nil {
		c.rowButtons = make(map[string]*rowButtonSet)
	}
	set := c.rowButtons[id]
	if set == nil {
		set = new(rowButtonSet)
		c.rowButtons[id] = set
	}
	return set
}

func (c *Component) LoadProfile(profile Profile) {
	c.opSeq++
	c.busyAction = ""
	c.busyID = ""
	c.opResult = nil
	c.pendingAction = nil
	c.pendingPrompt = ""
	c.confirmDeleteID = ""
	c.mode = viewDetail
	c.selectedID = profile.ID
	c.awaitingSavedID = ""
	c.draft = draftFromProfile(profile)
	c.loadedDraft = c.draft
	fp := profileFingerprint(profile)
	c.loadedFingerprint = fp
	c.inputFingerprint = fp
	c.lastInputProfile = profile
	c.hasInputProfile = true
	c.loaded = true
	c.dirty = false
	c.localError = ""
	c.fieldErrs = fieldErrors{}
	c.lastFailedOp = ""
	c.saveStatus = ""
	c.dismissedError = c.lastInputError
	c.logExpanded = strings.EqualFold(strings.TrimSpace(profile.State), "failed") || strings.TrimSpace(profile.Error) != ""
	c.resetSecretVisibility()
	c.detailScroll.Position = layout.Position{}
	c.setEditors(c.draft)
}

func (c *Component) StartNew() {
	c.opSeq++
	c.busyAction = ""
	c.busyID = ""
	c.opResult = nil
	c.pendingAction = nil
	c.pendingPrompt = ""
	c.confirmDeleteID = ""
	c.mode = viewDetail
	c.selectedID = ""
	c.awaitingSavedID = ""
	c.draft = ProfileDraft{
		Name: "", Host: "", Port: 22, User: "", AuthMethod: "key",
		RemoteWorkspace: "/srv/app", KeepAlive: true, ForwardAgent: false,
	}
	c.loadedDraft = c.draft
	c.loadedFingerprint = ""
	c.inputFingerprint = ""
	c.hasInputProfile = false
	c.loaded = true
	c.dirty = true
	c.localError = ""
	c.fieldErrs = fieldErrors{}
	c.lastFailedOp = ""
	c.saveStatus = ""
	c.dismissedError = c.lastInputError
	c.logExpanded = false
	c.resetSecretVisibility()
	c.detailScroll.Position = layout.Position{}
	c.setEditors(c.draft)
}

func (c *Component) loadEmptyDefault() {
	c.selectedID = ""
	c.awaitingSavedID = ""
	c.draft = ProfileDraft{Port: 22, AuthMethod: "key", RemoteWorkspace: "/srv/app", KeepAlive: true}
	c.loadedDraft = c.draft
	c.loadedFingerprint = ""
	c.inputFingerprint = ""
	c.hasInputProfile = false
	c.loaded = true
	c.dirty = false
	c.localError = ""
	c.fieldErrs = fieldErrors{}
	c.lastFailedOp = ""
	c.saveStatus = ""
	c.confirmDeleteID = ""
	c.pendingAction = nil
	c.pendingPrompt = ""
	c.logExpanded = false
	c.resetSecretVisibility()
	c.setEditors(c.draft)
}

func (c *Component) setEditors(draft ProfileDraft) {
	c.nameEditor.SetText(draft.Name)
	c.hostEditor.SetText(draft.Host)
	port := draft.Port
	if port <= 0 {
		port = 22
	}
	c.portEditor.SetText(strconv.Itoa(port))
	c.userEditor.SetText(draft.User)
	c.keyEditor.SetText(draft.PrivateKeyPath)
	c.workspaceEditor.SetText(draft.RemoteWorkspace)
	c.passwordEditor.SetText("")
	c.passphraseEditor.SetText("")
}

func draftFromProfile(profile Profile) ProfileDraft {
	auth := strings.TrimSpace(profile.AuthMethod)
	if auth == "" {
		auth = "key"
	}
	return ProfileDraft{
		ID: profile.ID, Name: profile.Name, Host: profile.Host, Port: profile.Port,
		User: profile.User, AuthMethod: auth, PrivateKeyPath: profile.PrivateKeyPath,
		RemoteWorkspace: profile.RemoteWorkspace, KeepAlive: profile.KeepAlive, ForwardAgent: profile.ForwardAgent,
	}
}

func writeFingerprint(b *strings.Builder, id, name, host string, port int, user, auth, key, workspace string, keepAlive, forwardAgent bool) {
	b.Grow(len(id) + len(name) + len(host) + len(user) + len(auth) + len(key) + len(workspace) + 24)
	b.WriteString(id)
	b.WriteByte('\x00')
	b.WriteString(name)
	b.WriteByte('\x00')
	b.WriteString(host)
	b.WriteByte('\x00')
	var numBuf [16]byte
	b.Write(strconv.AppendInt(numBuf[:0], int64(port), 10))
	b.WriteByte('\x00')
	b.WriteString(user)
	b.WriteByte('\x00')
	b.WriteString(auth)
	b.WriteByte('\x00')
	b.WriteString(key)
	b.WriteByte('\x00')
	b.WriteString(workspace)
	b.WriteByte('\x00')
	if keepAlive {
		b.WriteByte('1')
	} else {
		b.WriteByte('0')
	}
	if forwardAgent {
		b.WriteByte('1')
	} else {
		b.WriteByte('0')
	}
}

func profileFingerprint(profile Profile) string {
	var b strings.Builder
	writeFingerprint(&b, profile.ID, profile.Name, profile.Host, profile.Port, profile.User, profile.AuthMethod, profile.PrivateKeyPath, profile.RemoteWorkspace, profile.KeepAlive, profile.ForwardAgent)
	return b.String()
}

func draftFingerprint(draft ProfileDraft) string {
	var b strings.Builder
	writeFingerprint(&b, draft.ID, draft.Name, draft.Host, draft.Port, draft.User, draft.AuthMethod, draft.PrivateKeyPath, draft.RemoteWorkspace, draft.KeepAlive, draft.ForwardAgent)
	return b.String()
}

func sameProfileConfig(left, right Profile) bool {
	return left.ID == right.ID &&
		left.Name == right.Name &&
		left.Host == right.Host &&
		left.Port == right.Port &&
		left.User == right.User &&
		left.AuthMethod == right.AuthMethod &&
		left.PrivateKeyPath == right.PrivateKeyPath &&
		left.RemoteWorkspace == right.RemoteWorkspace &&
		left.KeepAlive == right.KeepAlive &&
		left.ForwardAgent == right.ForwardAgent
}

func (c *Component) sync(input Input) {
	if c == nil || c.mode == viewList {
		return
	}
	if c.loaded {
		c.refreshDirty()
	}
	selected := findProfile(input.Items, c.selectedID)
	if selected != nil && c.selectedID == c.awaitingSavedID {
		c.awaitingSavedID = ""
	}
	if selected == nil && c.selectedID != "" {
		if c.selectedID == c.awaitingSavedID {
			return
		}
		c.loadEmptyDefault()
		c.mode = viewList
		return
	}
	if selected == nil {
		if !c.loaded {
			c.loadEmptyDefault()
		}
		return
	}
	if c.loaded && c.selectedID == selected.ID {
		if (c.hasInputProfile && sameProfileConfig(c.lastInputProfile, *selected)) || c.dirty || c.busyAction != "" {
			return
		}
		fp := profileFingerprint(*selected)
		if c.inputFingerprint == fp {
			c.lastInputProfile = *selected
			c.hasInputProfile = true
			return
		}
		if c.loadedFingerprint != fp {
			c.inputFingerprint = fp
			c.lastInputProfile = *selected
			c.hasInputProfile = true
			c.draft = draftFromProfile(*selected)
			c.loadedDraft = c.draft
			c.loadedFingerprint = fp
			pw := c.passwordEditor.Text()
			pp := c.passphraseEditor.Text()
			c.setEditors(c.draft)
			c.passwordEditor.SetText(pw)
			c.passphraseEditor.SetText(pp)
		}
		return
	}
	c.LoadProfile(*selected)
}

func findProfile(items []Profile, id string) *Profile {
	if id == "" {
		return nil
	}
	for index := range items {
		if items[index].ID == id {
			return &items[index]
		}
	}
	return nil
}

func parsePortInput(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 22, nil
	}
	port, err := strconv.Atoi(raw)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("Port must be between 1 and 65535")
	}
	return port, nil
}

func hasControlChar(value string) bool {
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func (c *Component) validateDraftFields(draft ProfileDraft) fieldErrors {
	var errs fieldErrors
	if _, err := parsePortInput(c.portEditor.Text()); err != nil {
		errs.port = err.Error()
	}
	if draft.Name == "" || utf8.RuneCountInString(draft.Name) > 120 || hasControlChar(draft.Name) {
		errs.name = "Connection name is required (1–120 chars)"
	}
	if draft.Host == "" || len(draft.Host) > 512 || strings.ContainsAny(draft.Host, " \t\r\n") || hasControlChar(draft.Host) {
		errs.host = "Enter a valid hostname or IP address"
	}
	if draft.User == "" || len(draft.User) > 256 || strings.ContainsAny(draft.User, " \t\r\n") || hasControlChar(draft.User) {
		errs.user = "Enter a valid SSH username"
	}
	if draft.AuthMethod == "key" && (draft.PrivateKeyPath == "" || hasControlChar(draft.PrivateKeyPath)) {
		errs.key = "Private key path is required for key auth"
	}
	if draft.RemoteWorkspace == "" || len(draft.RemoteWorkspace) > 4096 || hasControlChar(draft.RemoteWorkspace) {
		errs.workspace = "Remote workspace folder is required"
	} else if !strings.HasPrefix(draft.RemoteWorkspace, "/") {
		errs.workspace = "Must be an absolute path starting with /"
	}
	return errs
}

func (c *Component) validateAndSetErrors(draft ProfileDraft) bool {
	errs := c.validateDraftFields(draft)
	if draft.AuthMethod != "key" && draft.AuthMethod != "agent" && draft.AuthMethod != "password" {
		c.fieldErrs = errs
		c.localError = fmt.Sprintf("unsupported SSH authentication method %q", draft.AuthMethod)
		c.saveStatus = ""
		return false
	}
	c.fieldErrs = errs
	if errs.any() {
		c.localError = ""
		c.saveStatus = ""
		return false
	}
	return true
}

func (c *Component) clearFieldErrorIfEdited(draft ProfileDraft) {
	if !c.fieldErrs.any() {
		return
	}
	if c.fieldErrs.name != "" && draft.Name != "" && utf8.RuneCountInString(draft.Name) <= 120 && !hasControlChar(draft.Name) {
		c.fieldErrs.name = ""
	}
	if c.fieldErrs.host != "" && draft.Host != "" && len(draft.Host) <= 512 && !strings.ContainsAny(draft.Host, " \t\r\n") && !hasControlChar(draft.Host) {
		c.fieldErrs.host = ""
	}
	if c.fieldErrs.port != "" {
		if _, err := parsePortInput(c.portEditor.Text()); err == nil {
			c.fieldErrs.port = ""
		}
	}
	if c.fieldErrs.user != "" && draft.User != "" && len(draft.User) <= 256 && !strings.ContainsAny(draft.User, " \t\r\n") && !hasControlChar(draft.User) {
		c.fieldErrs.user = ""
	}
	if c.fieldErrs.key != "" && (draft.AuthMethod != "key" || (draft.PrivateKeyPath != "" && !hasControlChar(draft.PrivateKeyPath))) {
		c.fieldErrs.key = ""
	}
	if c.fieldErrs.workspace != "" && draft.RemoteWorkspace != "" && strings.HasPrefix(draft.RemoteWorkspace, "/") && !hasControlChar(draft.RemoteWorkspace) {
		c.fieldErrs.workspace = ""
	}
}

func (c *Component) currentDraft() ProfileDraft {
	port, err := parsePortInput(c.portEditor.Text())
	if err != nil {
		port = 0
	}
	privateKey := strings.TrimSpace(c.keyEditor.Text())
	if c.draft.AuthMethod != "key" {
		privateKey = ""
	}
	return ProfileDraft{
		ID:              c.draft.ID,
		Name:            strings.TrimSpace(c.nameEditor.Text()),
		Host:            strings.TrimSpace(c.hostEditor.Text()),
		Port:            port,
		User:            strings.TrimSpace(c.userEditor.Text()),
		AuthMethod:      c.draft.AuthMethod,
		PrivateKeyPath:  privateKey,
		RemoteWorkspace: strings.TrimSpace(c.workspaceEditor.Text()),
		KeepAlive:       c.draft.KeepAlive,
		ForwardAgent:    c.draft.ForwardAgent,
		Password:        c.passwordEditor.Text(),
		Passphrase:      c.passphraseEditor.Text(),
	}
}

func (c *Component) refreshDirty() {
	wasDirty := c.dirty
	port, err := parsePortInput(c.portEditor.Text())
	if err != nil {
		port = 0
	}
	privateKey := ""
	if c.draft.AuthMethod == "key" {
		privateKey = strings.TrimSpace(c.keyEditor.Text())
	}
	name := strings.TrimSpace(c.nameEditor.Text())
	host := strings.TrimSpace(c.hostEditor.Text())
	user := strings.TrimSpace(c.userEditor.Text())
	workspace := strings.TrimSpace(c.workspaceEditor.Text())
	// Compare persisted fields only so idle frames never read ephemeral secrets.
	loaded := c.loadedDraft
	c.dirty = c.draft.ID != loaded.ID ||
		name != loaded.Name ||
		host != loaded.Host ||
		port != loaded.Port ||
		user != loaded.User ||
		c.draft.AuthMethod != loaded.AuthMethod ||
		privateKey != loaded.PrivateKeyPath ||
		workspace != loaded.RemoteWorkspace ||
		c.draft.KeepAlive != loaded.KeepAlive ||
		c.draft.ForwardAgent != loaded.ForwardAgent
	if c.dirty && !wasDirty {
		c.saveStatus = ""
		c.dismissedError = c.lastInputError
	}
	if c.fieldErrs.any() {
		c.clearFieldErrorIfEdited(ProfileDraft{
			Name: name, Host: host, Port: port, User: user,
			AuthMethod: c.draft.AuthMethod, PrivateKeyPath: privateKey, RemoteWorkspace: workspace,
		})
	}
}

func (c *Component) requestDiscardOrRun(prompt string, action func()) {
	if action == nil {
		return
	}
	if c.Dirty() {
		c.pendingPrompt = prompt
		c.pendingAction = action
		return
	}
	action()
}

func (c *Component) runOp(input Input, action, targetID string, fn func() sshOpResult) {
	if c.busyAction != "" {
		return
	}
	c.opSeq++
	seq := c.opSeq
	c.localError = ""
	c.saveStatus = ""
	c.lastFailedOp = ""
	c.dismissedError = c.lastInputError
	if !input.Async {
		res := fn()
		res.seq = seq
		res.action = action
		res.targetID = targetID
		c.applyOpResult(input, res)
		return
	}
	ch := make(chan sshOpResult, 1)
	c.busyAction = action
	c.busyID = targetID
	c.opResult = ch
	go func() {
		res := fn()
		res.seq = seq
		res.action = action
		res.targetID = targetID
		select {
		case ch <- res:
		default:
		}
		if input.OnWake != nil {
			input.OnWake()
		}
	}()
}

func (c *Component) drainOpResult(input Input) {
	if c.busyAction == "" || c.opResult == nil {
		return
	}
	select {
	case res := <-c.opResult:
		if res.seq != c.opSeq {
			return
		}
		c.busyAction = ""
		c.busyID = ""
		c.opResult = nil
		c.applyOpResult(input, res)
	default:
	}
}

func (c *Component) applyOpResult(input Input, res sshOpResult) {
	if res.err != nil {
		c.localError = res.err.Error()
		c.saveStatus = ""
		c.lastFailedOp = res.action
		c.confirmDeleteID = ""
		if c.mode == viewDetail {
			c.logExpanded = true
		}
		return
	}
	c.localError = ""
	c.fieldErrs = fieldErrors{}
	c.lastFailedOp = ""
	if res.savedID != "" {
		saved := res.saved
		saved.ID = res.savedID
		saved.Password = ""
		saved.Passphrase = ""
		c.selectedID = res.savedID
		if findProfile(input.Items, res.savedID) == nil {
			c.awaitingSavedID = res.savedID
		} else {
			c.awaitingSavedID = ""
		}
		c.draft.ID = res.savedID
		c.loadedDraft = saved
		c.loadedFingerprint = draftFingerprint(saved)
		c.loaded = true
		c.dirty = false
		if input.OnSelect != nil {
			input.OnSelect(res.savedID)
		}
	}
	switch res.action {
	case "saving":
		c.saveStatus = "Saved"
	case "testing":
		c.saveStatus = "Connection test succeeded"
	case "connecting":
		c.saveStatus = "Connected"
	case "disconnecting":
		c.saveStatus = "Disconnected"
	case "deleting":
		c.saveStatus = "Deleted"
		c.confirmDeleteID = ""
		if res.deletedID != "" && res.deletedID == c.selectedID {
			c.awaitingSavedID = ""
			c.loadEmptyDefault()
			c.mode = viewList
			if input.OnNew != nil {
				input.OnNew()
			}
		}
	case "browsing":
		if path := strings.TrimSpace(res.browseKey); path != "" {
			c.keyEditor.SetText(path)
			c.draft.PrivateKeyPath = path
			c.fieldErrs.key = ""
			c.refreshDirty()
		}
	case "opening", "connect_open":
		if res.closeOK && input.OnClose != nil {
			input.OnClose()
		}
	}
}

// Layout renders the embeddable Settings -> Remote panel (List View or Detail View).
func (c *Component) Layout(gtx layout.Context, input Input) layout.Dimensions {
	if c == nil {
		return layout.Dimensions{}
	}
	c.lastInputError = strings.TrimSpace(input.Error)
	if c.dismissedError != "" && c.lastInputError != c.dismissedError {
		c.dismissedError = ""
	}
	c.drainOpResult(input)
	if c.busyAction != "" && input.OnWake == nil {
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(40 * time.Millisecond)})
	}
	c.sync(input)
	chrome := input.Chrome
	if chrome.Colors.Surface.A == 0 {
		chrome.Colors = uikit.ColorsForMode("mocha")
	}
	if gtx.Constraints.Max.X > 0 {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
	}
	if gtx.Constraints.Max.Y > 0 {
		gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
	}
	compact := gtx.Metric.PxToDp(gtx.Constraints.Max.X) < compactBreakpointDp
	if c.mode == viewList {
		return c.layoutListView(gtx, chrome, input, compact)
	}
	return c.layoutDetailView(gtx, chrome, input, compact)
}

func (c *Component) layoutListView(gtx layout.Context, chrome uikit.Chrome, input Input, compact bool) layout.Dimensions {
	connectedCount := 0
	for i := range input.Items {
		if strings.EqualFold(strings.TrimSpace(input.Items[i].State), "connected") {
			connectedCount++
		}
	}
	busy := c.busyAction != ""
	liveIDs := make(map[string]struct{}, len(input.Items))
	for i := range input.Items {
		liveIDs[input.Items[i].ID] = struct{}{}
	}
	for id := range c.rowButtons {
		if _, ok := liveIDs[id]; !ok {
			delete(c.rowButtons, id)
		}
	}
	errorText := c.activeError(input)
	copiedNow := !c.copiedFixAt.IsZero() && gtx.Now.Sub(c.copiedFixAt) < 2*time.Second
	if copiedNow {
		gtx.Execute(op.InvalidateCmd{At: c.copiedFixAt.Add(2 * time.Second)})
	}

	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 14, Bottom: 12, Left: 20, Right: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				summary := fmt.Sprintf("%d saved", len(input.Items))
				if len(input.Items) > 0 {
					summary = fmt.Sprintf("%d saved · %d connected", len(input.Items), connectedCount)
				}
				if len(input.Items) == 0 {
					return chrome.Label(gtx, summary, uikit.TextLabelMedium, font.Medium, chrome.Colors.OnSurfaceVariant, 1)
				}
				newBtn := func(gtx layout.Context) layout.Dimensions {
					return actionButtonWithIcon(gtx, chrome, &c.newButton, "New connection", uikit.IconPlus, actionPrimary, !busy, func() {
						c.StartNew()
						if input.OnNew != nil {
							input.OnNew()
						}
					})
				}
				if compact {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, summary, uikit.TextLabelMedium, font.Medium, chrome.Colors.OnSurfaceVariant, 1)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 10}.Layout(gtx, newBtn)
						}),
					)
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, summary, uikit.TextLabelMedium, font.Medium, chrome.Colors.OnSurfaceVariant, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 10}.Layout(gtx, newBtn)
					}),
				)
			})
		}),
	}
	if errorText != "" {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Bottom: 10, Left: 20, Right: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutErrorBanner(gtx, chrome, input, nil, errorText)
			})
		}))
	}
	children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		if len(input.Items) == 0 {
			gtx.Constraints.Min.Y = 0
			return layout.N.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 8, Bottom: 20, Left: 20, Right: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return c.layoutEmptyStateCard(gtx, chrome, input, busy)
				})
			})
		}
		return c.listScroll.Layout(gtx, len(input.Items), func(gtx layout.Context, index int) layout.Dimensions {
			profile := input.Items[index]
			bottom := unit.Dp(10)
			if index == len(input.Items)-1 {
				bottom = 20
			}
			return uikit.Inset{Left: 20, Right: 20, Bottom: bottom}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutProfileRowCard(gtx, chrome, input, profile, compact, busy, copiedNow)
			})
		})
	}))
	if input.GuardBar != nil {
		children = append(children, layout.Rigid(input.GuardBar))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *Component) layoutEmptyStateCard(gtx layout.Context, chrome uikit.Chrome, input Input, busy bool) layout.Dimensions {
	gtx.Constraints.Min.Y = 0
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainer, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.78), 1, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		gtx.Constraints.Min.Y = 0
		return uikit.Inset{Top: 36, Bottom: 36, Left: 24, Right: 24}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min = image.Point{}
				return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						size := gtx.Dp(42)
						iconGtx := gtx
						iconGtx.Constraints.Min = image.Pt(size, size)
						iconGtx.Constraints.Max = image.Pt(size, size)
						return chrome.RoundedSurface(iconGtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainerHigh, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min = image.Pt(size, size)
							gtx.Constraints.Max = image.Pt(size, size)
							return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								if chrome.ActionIcon == nil {
									return layout.Dimensions{}
								}
								return chrome.ActionIcon(gtx, uikit.IconTerminal, 18, chrome.Colors.Primary)
							})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "No remote connections yet", uikit.TextTitleMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 6, Bottom: 18}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "Save an SSH host profile to browse files, run terminals, and launch remote Protonman sessions.", uikit.TextLabelMedium, font.Normal, chrome.Colors.OnSurfaceVariant, 3)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return actionButtonWithIcon(gtx, chrome, &c.emptyNewButton, "New connection", uikit.IconPlus, actionPrimary, !busy, func() {
							c.StartNew()
							if input.OnNew != nil {
								input.OnNew()
							}
						})
					}),
				)
			})
		})
	})
}

func (c *Component) layoutProfileRowCard(gtx layout.Context, chrome uikit.Chrome, input Input, profile Profile, compact, busy, copiedNow bool) layout.Dimensions {
	btns := c.buttonsFor(profile.ID)
	state := strings.ToLower(strings.TrimSpace(profile.State))
	if c.busyID == profile.ID && c.busyAction == "connecting" {
		state = "connecting"
	}
	connected := state == "connected"
	failed := state == "failed"
	connecting := state == "connecting"
	target := targetLabel(profile)
	workspace := defaultText(profile.RemoteWorkspace, "/srv/app")
	hostKeyCmd := ""
	if failed {
		hostKeyCmd = hostKeyMismatchCommand(profile.Host, profile.Port, profile.Error)
	}

	bg := chrome.Colors.SurfaceContainer
	border := uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.78)
	if connected {
		bg = uikit.InterpolateColor(chrome.Colors.SurfaceContainer, chrome.Colors.SuccessContainer, 0.22)
		border = uikit.WithAlpha(chrome.Colors.OnSuccessContainer, 0.35)
	} else if failed {
		border = uikit.WithAlpha(chrome.Colors.OnErrorContainer, 0.45)
	}
	if btns.card.Clicked(gtx) {
		c.LoadProfile(profile)
		if input.OnSelect != nil {
			input.OnSelect(profile.ID)
		}
	}

	infoBlock := func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if chrome.ActionIcon == nil {
							return layout.Dimensions{}
						}
						tint := chrome.Colors.OnSurfaceVariant
						if connected {
							tint = chrome.Colors.OnSuccessContainer
						} else if failed {
							tint = chrome.Colors.OnErrorContainer
						}
						return chrome.ActionIcon(gtx, uikit.IconTerminal, 15, tint)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, defaultText(profile.Name, "Unnamed connection"), uikit.TextTitleSmall, font.SemiBold, chrome.Colors.OnSurface, 1)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return stateChip(gtx, chrome, state)
						})
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return monoLabel(gtx, chrome, target, unit.Sp(11.5), chrome.Colors.OnSurfaceVariant, 1)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					meta := workspace
					if connected && profile.LatencyMs > 0 {
						meta += " · " + latencyLabel(profile.LatencyMs)
					}
					return monoLabel(gtx, chrome, meta, unit.Sp(11.5), chrome.Colors.OnSurfaceVariant, 1)
				})
			}),
			func() layout.FlexChild {
				if !failed || strings.TrimSpace(profile.Error) == "" {
					return layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} })
				}
				return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if chrome.ActionIcon == nil {
									return layout.Dimensions{}
								}
								return chrome.ActionIcon(gtx, uikit.IconWarning, 13, chrome.Colors.OnErrorContainer)
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, profile.Error, unit.Sp(11.5), font.Normal, chrome.Colors.OnErrorContainer, 2)
								})
							}),
						)
					})
				})
			}(),
		)
	}

	actionsBlock := func(gtx layout.Context) layout.Dimensions {
		items := make([]layout.FlexChild, 0, 5)
		addSpacer := func() {
			if len(items) > 0 {
				items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Spacer{Width: unit.Dp(6)}.Layout(gtx)
				}))
			}
		}
		if hostKeyCmd != "" {
			copyLabel := "Copy fix"
			if copiedNow && c.copiedFixKey == profile.ID {
				copyLabel = "Copied"
			}
			addSpacer()
			items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return actionButtonWithIcon(gtx, chrome, &btns.copyFix, copyLabel, uikit.IconCopy, actionGhost, true, func() {
					c.copiedFixAt = gtx.Now
					c.copiedFixKey = profile.ID
					gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(hostKeyCmd))})
				})
			}))
		}
		switch {
		case connected:
			disconnectLabel := "Disconnect"
			if c.busyID == profile.ID && c.busyAction == "disconnecting" {
				disconnectLabel = "Disconnecting…"
			}
			openLabel := "Open session"
			if c.busyID == profile.ID && c.busyAction == "opening" {
				openLabel = "Opening…"
			}
			addSpacer()
			items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return actionButton(gtx, chrome, &btns.disconnect, disconnectLabel, actionGhost, !busy && input.OnDisconnect != nil, func() {
					connID := profile.ID
					c.runOp(input, "disconnecting", connID, func() sshOpResult {
						return sshOpResult{err: input.OnDisconnect(connID)}
					})
				})
			}))
			addSpacer()
			items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return actionButton(gtx, chrome, &btns.open, openLabel, actionSecondary, !busy && input.OnOpenSession != nil, func() {
					connID := profile.ID
					c.runOp(input, "opening", connID, func() sshOpResult {
						err := input.OnOpenSession(connID)
						return sshOpResult{closeOK: err == nil, err: err}
					})
				})
			}))
		case connecting:
			addSpacer()
			items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return actionButton(gtx, chrome, &btns.connect, "Connecting…", actionSecondary, false, nil)
			}))
		default:
			label := "Connect"
			if failed {
				label = "Retry"
			}
			addSpacer()
			items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return actionButton(gtx, chrome, &btns.connect, label, actionSecondary, !busy && input.OnConnect != nil, func() {
					connID := profile.ID
					c.runOp(input, "connecting", connID, func() sshOpResult {
						return sshOpResult{err: input.OnConnect(connID, "", "")}
					})
				})
			}))
		}
		addSpacer()
		items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return actionButton(gtx, chrome, &btns.edit, "Edit", actionGhost, !busy, func() {
				c.LoadProfile(profile)
				if input.OnSelect != nil {
					input.OnSelect(profile.ID)
				}
			})
		}))
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, items...)
	}

	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp(defaultText(profile.Name, "SSH connection") + ", " + sshStateLabel(state)).Add(gtx.Ops)
	dims := btns.card.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		return chrome.BorderSurface(gtx, uikit.ShapeLarge, bg, border, 1, func(gtx layout.Context) layout.Dimensions {
			if gtx.Constraints.Max.X > 0 {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
			}
			return uikit.Inset{Top: 12, Bottom: 12, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if compact {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(infoBlock),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 10}.Layout(gtx, actionsBlock)
						}),
					)
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, infoBlock),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 12}.Layout(gtx, actionsBlock)
					}),
				)
			})
		})
	})
	drawFocusRing(gtx, chrome, &btns.card, dims.Size, uikit.ShapeLarge)
	return dims
}

func (c *Component) layoutDetailView(gtx layout.Context, chrome uikit.Chrome, input Input, compact bool) layout.Dimensions {
	profile := findProfile(input.Items, c.selectedID)
	busy := c.busyAction != ""
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 10, Bottom: 10, Left: 20, Right: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if gtx.Constraints.Max.X > 0 {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return actionButtonWithIcon(gtx, chrome, &c.backToListButton, "All connections", uikit.IconChevronLeft, actionGhost, !busy, func() {
							if input.OnRequestBack != nil {
								input.OnRequestBack(c.OpenList)
								return
							}
							c.requestDiscardOrRun("Discard unsaved connection changes and return to list?", c.OpenList)
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Dimensions{Size: image.Pt(gtx.Constraints.Min.X, 0)}
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if compact {
							return layout.Dimensions{}
						}
						return chrome.Label(gtx, "Esc: back to list", unit.Sp(11.5), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return cardDivider(gtx, chrome) }),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if gtx.Constraints.Max.X > 0 {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
			}
			if gtx.Constraints.Max.Y > 0 {
				gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
			}
			return c.detailScroll.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
				if gtx.Constraints.Max.X > 0 {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
				}
				return uikit.Inset{Top: 14, Bottom: 20, Left: 20, Right: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					sections := make([]layout.FlexChild, 0, 4)
					if profile != nil {
						sections = append(sections, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return c.layoutStatusStrip(gtx, chrome, input, *profile, compact, busy)
							})
						}))
					}
					sections = append(sections, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return c.layoutConnectionDetails(gtx, chrome, input, profile, compact, busy)
					}))
					if profile != nil {
						sections = append(sections, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return c.layoutConnectionLog(gtx, chrome, *profile)
							})
						}))
					}
					if profile != nil && profile.ID != "" && input.OnDelete != nil {
						sections = append(sections, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return c.layoutDangerZone(gtx, chrome, input, *profile, compact, busy)
							})
						}))
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, sections...)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutDetailFooter(gtx, chrome, input, profile, compact, busy)
		}),
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *Component) layoutStatusStrip(gtx layout.Context, chrome uikit.Chrome, input Input, profile Profile, compact, busy bool) layout.Dimensions {
	state := strings.ToLower(strings.TrimSpace(profile.State))
	connected := state == "connected"
	failed := state == "failed"
	bg := chrome.Colors.SurfaceContainer
	border := uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.78)
	if connected {
		bg = uikit.InterpolateColor(chrome.Colors.SurfaceContainer, chrome.Colors.SuccessContainer, 0.28)
		border = uikit.WithAlpha(chrome.Colors.OnSuccessContainer, 0.38)
	} else if failed {
		bg = uikit.InterpolateColor(chrome.Colors.SurfaceContainer, chrome.Colors.ErrorContainer, 0.25)
		border = uikit.WithAlpha(chrome.Colors.OnErrorContainer, 0.45)
	}
	target := targetLabel(profile)
	disconnectLabel := "Disconnect"
	if c.busyAction == "disconnecting" {
		disconnectLabel = "Disconnecting…"
	}
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, bg, border, 1, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		return uikit.Inset{Top: 12, Bottom: 12, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			headerLeft := func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return stateChip(gtx, chrome, state)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return monoLabel(gtx, chrome, target, unit.Sp(11.5), chrome.Colors.OnSurface, 1)
								})
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return monoLabel(gtx, chrome, defaultText(profile.RemoteWorkspace, "/srv/app"), unit.Sp(11.5), chrome.Colors.OnSurfaceVariant, 1)
						})
					}),
				)
			}
			disconnectAction := func(gtx layout.Context) layout.Dimensions {
				if !connected {
					return layout.Dimensions{}
				}
				return actionButton(gtx, chrome, &c.disconnectButton, disconnectLabel, actionSecondary, !busy && input.OnDisconnect != nil, func() {
					connID := profile.ID
					c.runOp(input, "disconnecting", connID, func() sshOpResult {
						return sshOpResult{err: input.OnDisconnect(connID)}
					})
				})
			}
			header := func(gtx layout.Context) layout.Dimensions {
				if compact {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(headerLeft),
						func() layout.FlexChild {
							if !connected {
								return layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} })
							}
							return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 8}.Layout(gtx, disconnectAction)
							})
						}(),
					)
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, headerLeft),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if !connected {
							return layout.Dimensions{}
						}
						return uikit.Inset{Left: 10}.Layout(gtx, disconnectAction)
					}),
				)
			}
			metrics := func(gtx layout.Context) layout.Dimensions {
				if compact {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return statusCell(gtx, chrome, "Latency", latencyLabel(profile.LatencyMs), false)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Spacer{Width: unit.Dp(8)}.Layout(gtx) }),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return statusCell(gtx, chrome, "Auth", defaultText(profile.AuthMethodLabel, defaultText(profile.AuthMethod, "—")), false)
								}),
							)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										return statusCell(gtx, chrome, "Host key", defaultText(profile.HostKey, "—"), true)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Spacer{Width: unit.Dp(8)}.Layout(gtx) }),
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										return statusCell(gtx, chrome, "Uptime", c.cachedUptimeLabel(profile.ConnectedAt), false)
									}),
								)
							})
						}),
					)
				}
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return statusCell(gtx, chrome, "Latency", latencyLabel(profile.LatencyMs), false)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Spacer{Width: unit.Dp(8)}.Layout(gtx) }),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return statusCell(gtx, chrome, "Auth", defaultText(profile.AuthMethodLabel, defaultText(profile.AuthMethod, "—")), false)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Spacer{Width: unit.Dp(8)}.Layout(gtx) }),
					layout.Flexed(2, func(gtx layout.Context) layout.Dimensions {
						return statusCell(gtx, chrome, "Host key", defaultText(profile.HostKey, "—"), true)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Spacer{Width: unit.Dp(8)}.Layout(gtx) }),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return statusCell(gtx, chrome, "Uptime", c.cachedUptimeLabel(profile.ConnectedAt), false)
					}),
				)
			}
			children := []layout.FlexChild{
				layout.Rigid(header),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 10}.Layout(gtx, metrics)
				}),
			}
			if strings.TrimSpace(profile.Error) != "" {
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if chrome.ActionIcon == nil {
									return layout.Dimensions{}
								}
								return chrome.ActionIcon(gtx, uikit.IconWarning, 13, chrome.Colors.OnErrorContainer)
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, profile.Error, unit.Sp(11.5), font.Normal, chrome.Colors.OnErrorContainer, 3)
								})
							}),
						)
					})
				}))
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		})
	})
}

func (c *Component) layoutConnectionDetails(gtx layout.Context, chrome uikit.Chrome, input Input, profile *Profile, compact, busy bool) layout.Dimensions {
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainer, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.78), 1, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		testLabel := "Test connection"
		if c.busyAction == "testing" {
			testLabel = "Testing…"
		}
		children := make([]layout.FlexChild, 0, 12)
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 10, Bottom: 10, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "Connection details", uikit.TextTitleSmall, font.SemiBold, chrome.Colors.OnSurface, 1)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "* Required", unit.Sp(11.5), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
						}),
					)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return cardDivider(gtx, chrome) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 12, Bottom: 10, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					nameField := func(gtx layout.Context) layout.Dimensions {
						return fieldEditor(gtx, chrome, "Connection name *", "staging-frontend", &c.nameEditor, c.fieldErrs.name)
					}
					hostField := func(gtx layout.Context) layout.Dimensions {
						return fieldEditor(gtx, chrome, "Host *", "staging.example.com", &c.hostEditor, c.fieldErrs.host)
					}
					portField := func(gtx layout.Context) layout.Dimensions {
						return fieldEditor(gtx, chrome, "Port *", "22", &c.portEditor, c.fieldErrs.port)
					}
					userField := func(gtx layout.Context) layout.Dimensions {
						return fieldEditor(gtx, chrome, "Username *", "ubuntu", &c.userEditor, c.fieldErrs.user)
					}
					row1 := func(gtx layout.Context) layout.Dimensions {
						if compact {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(nameField),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Top: 10}.Layout(gtx, hostField) }),
							)
						}
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
							layout.Flexed(1, nameField),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Spacer{Width: unit.Dp(12)}.Layout(gtx) }),
							layout.Flexed(1, hostField),
						)
					}
					row2 := func(gtx layout.Context) layout.Dimensions {
						if compact {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(portField),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Top: 10}.Layout(gtx, userField) }),
							)
						}
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min.X = gtx.Dp(120)
								gtx.Constraints.Max.X = gtx.Dp(120)
								return portField(gtx)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Spacer{Width: unit.Dp(12)}.Layout(gtx) }),
							layout.Flexed(1, userField),
						)
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(row1),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Top: 10}.Layout(gtx, row2) }),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return chrome.Label(gtx, "Authentication *", unit.Sp(11.5), font.Medium, chrome.Colors.OnSurfaceVariant, 1)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return uikit.Inset{Top: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return c.layoutAuthSegment(gtx, chrome)
										})
									}),
								)
							})
						}),
					)
				})
			}),
		)
		if c.draft.AuthMethod == "key" {
			children = append(children,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Bottom: 10, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return c.fieldEditorWithBrowse(gtx, chrome, input, "Private key *", "~/.ssh/id_ed25519", &c.keyEditor, c.fieldErrs.key)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Bottom: 10, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return c.secretFieldEditor(gtx, chrome, "Passphrase (optional, never stored)", "Enter passphrase if key is encrypted", &c.passphraseEditor, &c.togglePhraseButton, &c.showPassphrase)
					})
				}),
			)
		} else if c.draft.AuthMethod == "password" {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Bottom: 10, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return c.secretFieldEditor(gtx, chrome, "Password (ephemeral, never stored)", "Enter SSH password", &c.passwordEditor, &c.togglePassButton, &c.showPassword)
				})
			}))
		}
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Bottom: 12, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return fieldEditor(gtx, chrome, "Remote workspace folder *", "/srv/app/design-review", &c.workspaceEditor, c.fieldErrs.workspace)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, "Becomes the session workspace for files, terminals, and tool calls.", unit.Sp(11.5), font.Normal, chrome.Colors.OnSurfaceVariant, 2)
							})
						}),
					)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return cardDivider(gtx, chrome) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return c.layoutSwitchRow(gtx, chrome, "Keep connection alive", "Send keepalive packets so long sessions stay attached.", "keep_alive", c.draft.KeepAlive, func(v bool) { c.draft.KeepAlive = v })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return cardDivider(gtx, chrome) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return c.layoutSwitchRow(gtx, chrome, "Forward SSH agent", "Share local agent keys with commands run on the remote host.", "forward_agent", c.draft.ForwardAgent, func(v bool) { c.draft.ForwardAgent = v })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return cardDivider(gtx, chrome) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 10, Bottom: 10, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					if gtx.Constraints.Max.X > 0 {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
					}
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return actionButton(gtx, chrome, &c.testButton, testLabel, actionSecondary, !busy, func() {
								c.triggerTestOrConnect(input, false)
							})
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							hint := "Checks SSH handshake and authentication without opening a session."
							if profile != nil && strings.EqualFold(profile.State, "connected") {
								hint = "Re-run handshake check against this profile."
							}
							return uikit.Inset{Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, hint, unit.Sp(11.5), font.Normal, chrome.Colors.OnSurfaceVariant, 2)
							})
						}),
					)
				})
			}),
		)
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (c *Component) layoutDangerZone(gtx layout.Context, chrome uikit.Chrome, input Input, profile Profile, compact, busy bool) layout.Dimensions {
	confirming := c.confirmDeleteID == profile.ID
	bg := uikit.InterpolateColor(chrome.Colors.SurfaceContainer, chrome.Colors.ErrorContainer, 0.14)
	border := uikit.WithAlpha(chrome.Colors.OnErrorContainer, 0.35)
	if confirming {
		bg = uikit.InterpolateColor(chrome.Colors.SurfaceContainer, chrome.Colors.ErrorContainer, 0.28)
		border = uikit.WithAlpha(chrome.Colors.OnErrorContainer, 0.65)
	}
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, bg, border, 1, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		return uikit.Inset{Top: 12, Bottom: 12, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if confirming {
				deleteLabel := "Confirm delete"
				if c.busyAction == "deleting" {
					deleteLabel = "Deleting…"
				}
				prompt := fmt.Sprintf("Delete %q permanently? Any active SSH session and remote terminals will close.", defaultText(profile.Name, profile.Host))
				btns := func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return actionButton(gtx, chrome, &c.cancelDeleteButton, "Cancel", actionSecondary, !busy, func() {
								c.confirmDeleteID = ""
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								deleteID := profile.ID
								return actionButtonWithIcon(gtx, chrome, &c.confirmDeleteButton, deleteLabel, uikit.IconTrash, actionDangerSolid, !busy, func() {
									c.runOp(input, "deleting", deleteID, func() sshOpResult {
										return sshOpResult{deletedID: deleteID, err: input.OnDelete(deleteID)}
									})
								})
							})
						}),
					)
				}
				msg := func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if chrome.ActionIcon == nil {
								return layout.Dimensions{}
							}
							return chrome.ActionIcon(gtx, uikit.IconWarning, 14, chrome.Colors.OnErrorContainer)
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, prompt, unit.Sp(12), font.Medium, chrome.Colors.OnErrorContainer, 3)
							})
						}),
					)
				}
				if compact {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(msg),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Top: 10}.Layout(gtx, btns) }),
					)
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, msg),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Left: 12}.Layout(gtx, btns) }),
				)
			}

			textBlock := func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "Danger zone", uikit.TextTitleSmall, font.SemiBold, chrome.Colors.OnErrorContainer, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "Removing this profile disconnects any active session and closes remote terminals.", unit.Sp(11.5), font.Normal, chrome.Colors.OnSurfaceVariant, 2)
						})
					}),
				)
			}
			deleteBtn := func(gtx layout.Context) layout.Dimensions {
				return actionButtonWithIcon(gtx, chrome, &c.deleteButton, "Delete profile", uikit.IconTrash, actionDanger, !busy, func() {
					c.confirmDeleteID = profile.ID
				})
			}
			if compact {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(textBlock),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Top: 10}.Layout(gtx, deleteBtn) }),
				)
			}
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, textBlock),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Left: 12}.Layout(gtx, deleteBtn) }),
			)
		})
	})
}

var authMethodOptions = [...]struct{ value, label string }{
	{"key", "Key"},
	{"agent", "Agent"},
	{"password", "Password"},
}

func (c *Component) layoutAuthSegment(gtx layout.Context, chrome uikit.Chrome) layout.Dimensions {
	return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.Surface, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.9), 1, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = gtx.Dp(34)
		return uikit.Inset{Top: 2, Bottom: 2, Left: 2, Right: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			children := make([]layout.FlexChild, 0, len(authMethodOptions)*2-1)
			for index, option := range authMethodOptions {
				option := option
				btn := c.AuthButton(option.value)
				if btn.Clicked(gtx) && c.draft.AuthMethod != option.value {
					c.draft.AuthMethod = option.value
					c.passwordEditor.SetText("")
					c.passphraseEditor.SetText("")
					c.resetSecretVisibility()
					if option.value != "key" {
						c.draft.PrivateKeyPath = ""
						c.fieldErrs.key = ""
					} else {
						c.draft.PrivateKeyPath = strings.TrimSpace(c.keyEditor.Text())
					}
					c.saveStatus = ""
					c.dismissedError = c.lastInputError
					c.refreshDirty()
				}
				active := c.draft.AuthMethod == option.value
				children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					bg := color.NRGBA{}
					fg := chrome.Colors.OnSurfaceVariant
					if active {
						bg = chrome.Colors.PrimaryContainer
						fg = chrome.Colors.OnPrimaryContainer
					}
					semantic.Button.Add(gtx.Ops)
					semantic.SelectedOp(active).Add(gtx.Ops)
					semantic.DescriptionOp(option.label + " authentication").Add(gtx.Ops)
					dims := btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.RoundedSurface(gtx, uikit.ShapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 6, Bottom: 6, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, option.label, unit.Sp(12), font.Medium, fg, 1)
								})
							})
						})
					})
					drawFocusRing(gtx, chrome, btn, dims.Size, uikit.ShapeSmall)
					return dims
				}))
				if index+1 < len(authMethodOptions) {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Spacer{Width: unit.Dp(2)}.Layout(gtx) }))
				}
			}
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, children...)
		})
	})
}

func (c *Component) fieldEditorWithBrowse(gtx layout.Context, chrome uikit.Chrome, input Input, label, hint string, editor *widget.Editor, errMsg string) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, label, unit.Sp(11.5), font.Medium, chrome.Colors.OnSurfaceVariant, 1)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return renderEditorBox(gtx, chrome, hint, editor, errMsg != "")
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if input.OnBrowseKey == nil {
						return layout.Dimensions{}
					}
					return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						browseLabel := "Browse…"
						if c.busyAction == "browsing" {
							browseLabel = "Browsing…"
						}
						return actionButton(gtx, chrome, &c.browseButton, browseLabel, actionSecondary, c.busyAction == "", func() {
							c.runOp(input, "browsing", c.selectedID, func() sshOpResult {
								path, err := input.OnBrowseKey()
								return sshOpResult{browseKey: path, err: err}
							})
						})
					})
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return inlineFieldError(gtx, chrome, errMsg)
		}),
	)
}

func (c *Component) secretFieldEditor(gtx layout.Context, chrome uikit.Chrome, label, hint string, editor *widget.Editor, toggle *widget.Clickable, visible *bool) layout.Dimensions {
	if toggle.Clicked(gtx) {
		*visible = !*visible
		if *visible {
			editor.Mask = 0
		} else {
			editor.Mask = '•'
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, label, unit.Sp(11.5), font.Medium, chrome.Colors.OnSurfaceVariant, 1)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return renderEditorBox(gtx, chrome, hint, editor, false)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					icon := uikit.IconEye
					desc := "Show secret"
					if *visible {
						icon = uikit.IconEyeOff
						desc = "Hide secret"
					}
					return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return iconToggleButton(gtx, chrome, toggle, icon, desc)
					})
				}),
			)
		}),
	)
}

func editorTheme(chrome uikit.Chrome) *material.Theme {
	if chrome.Material != nil {
		return chrome.Material
	}
	return uikit.FallbackTheme()
}

func renderEditorBox(gtx layout.Context, chrome uikit.Chrome, hint string, editor *widget.Editor, invalid bool) layout.Dimensions {
	height := gtx.Dp(34)
	gtx.Constraints.Min.Y = height
	if gtx.Constraints.Max.X > 0 {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
	}
	border := uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.9)
	if invalid {
		border = uikit.WithAlpha(chrome.Colors.OnErrorContainer, 0.9)
	} else if gtx.Focused(editor) {
		border = chrome.Colors.Primary
	}
	return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.Surface, border, 1, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = height
		return uikit.Inset{Top: 7, Bottom: 7, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			ed := material.Editor(editorTheme(chrome), editor, hint)
			ed.TextSize = unit.Sp(12)
			ed.Color = chrome.Colors.OnSurface
			ed.HintColor = chrome.Colors.OnSurfaceVariant
			ed.SelectionColor = chrome.Colors.PrimaryContainer
			return ed.Layout(gtx)
		})
	})
}

func fieldEditor(gtx layout.Context, chrome uikit.Chrome, label, hint string, editor *widget.Editor, errMsg string) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, label, unit.Sp(11.5), font.Medium, chrome.Colors.OnSurfaceVariant, 1)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return renderEditorBox(gtx, chrome, hint, editor, errMsg != "")
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return inlineFieldError(gtx, chrome, errMsg)
		}),
	)
}

func inlineFieldError(gtx layout.Context, chrome uikit.Chrome, msg string) layout.Dimensions {
	if msg == "" {
		return layout.Dimensions{}
	}
	return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if chrome.ActionIcon == nil {
					return layout.Dimensions{}
				}
				return chrome.ActionIcon(gtx, uikit.IconWarning, 12, chrome.Colors.OnErrorContainer)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, msg, unit.Sp(11.5), font.Normal, chrome.Colors.OnErrorContainer, 1)
				})
			}),
		)
	})
}

func (c *Component) layoutSwitchRow(gtx layout.Context, chrome uikit.Chrome, title, desc, key string, value bool, onChange func(bool)) layout.Dimensions {
	btn := c.SwitchButton(key)
	if btn.Clicked(gtx) && onChange != nil {
		onChange(!value)
		c.refreshDirty()
	}
	return uikit.Inset{Top: 10, Bottom: 10, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, title, uikit.TextLabelMedium, font.Medium, chrome.Colors.OnSurface, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, desc, unit.Sp(11.5), font.Normal, chrome.Colors.OnSurfaceVariant, 2)
						})
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return toggleSwitch(gtx, chrome, btn, value, title)
				})
			}),
		)
	})
}

func toggleSwitch(gtx layout.Context, chrome uikit.Chrome, btn *widget.Clickable, on bool, description string) layout.Dimensions {
	width, height := gtx.Dp(36), gtx.Dp(20)
	gtx.Constraints.Min = image.Pt(width, height)
	gtx.Constraints.Max = image.Pt(width, height)
	bg := chrome.Colors.SurfaceContainerHigh
	knob := chrome.Colors.OnSurfaceVariant
	knobX := gtx.Dp(3)
	if on {
		bg = uikit.InterpolateColor(chrome.Colors.PrimaryContainer, chrome.Colors.Primary, 0.35)
		knob = chrome.Colors.Primary
		knobX = width - gtx.Dp(17)
	}
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp(description).Add(gtx.Ops)
	dims := btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(width, height)
		gtx.Constraints.Max = image.Pt(width, height)
		chrome.RoundedSurface(gtx, uikit.ShapeFull, bg, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(width, height)}
		})
		dot := gtx.Dp(14)
		offset := op.Offset(image.Pt(knobX, (height-dot)/2)).Push(gtx.Ops)
		chrome.RoundedSurface(gtx, uikit.ShapeFull, knob, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(dot, dot)}
		})
		offset.Pop()
		return layout.Dimensions{Size: image.Pt(width, height)}
	})
	drawFocusRing(gtx, chrome, btn, dims.Size, uikit.ShapeFull)
	return dims
}

func statusCell(gtx layout.Context, chrome uikit.Chrome, label, value string, mono bool) layout.Dimensions {
	return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.Surface, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.72), 1, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		return uikit.Inset{Top: 7, Bottom: 7, Left: 9, Right: 9}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, label, unit.Sp(11.5), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						if mono {
							return monoLabel(gtx, chrome, value, unit.Sp(11.5), chrome.Colors.OnSurface, 1)
						}
						return chrome.Label(gtx, value, unit.Sp(12), font.Medium, chrome.Colors.OnSurface, 1)
					})
				}),
			)
		})
	})
}

func stateChip(gtx layout.Context, chrome uikit.Chrome, state string) layout.Dimensions {
	label := sshStateLabel(state)
	bg := chrome.Colors.SurfaceContainerHigh
	fg := chrome.Colors.OnSurfaceVariant
	var icon uikit.Icon
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "connected":
		bg = chrome.Colors.SuccessContainer
		fg = chrome.Colors.OnSuccessContainer
		icon = uikit.IconCheck
	case "connecting":
		bg = chrome.Colors.WarningContainer
		fg = chrome.Colors.OnWarningContainer
		icon = uikit.IconClock
	case "failed":
		bg = chrome.Colors.ErrorContainer
		fg = chrome.Colors.OnErrorContainer
		icon = uikit.IconWarning
	}
	return chrome.RoundedSurface(gtx, uikit.ShapeFull, bg, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 3, Bottom: 3, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if icon == "" || chrome.ActionIcon == nil {
				dot := max(6, gtx.Dp(6))
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						paint.FillShape(gtx.Ops, fg, clip.Ellipse{Max: image.Pt(dot, dot)}.Op(gtx.Ops))
						return layout.Dimensions{Size: image.Pt(dot, dot)}
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, label, unit.Sp(11.5), font.SemiBold, fg, 1)
						})
					}),
				)
			}
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return chrome.ActionIcon(gtx, icon, 11, fg)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, label, unit.Sp(11.5), font.SemiBold, fg, 1)
					})
				}),
			)
		})
	})
}

func (c *Component) layoutConnectionLog(gtx layout.Context, chrome uikit.Chrome, profile Profile) layout.Dimensions {
	if c.toggleLogButton.Clicked(gtx) {
		c.logExpanded = !c.logExpanded
	}
	logs := profile.Logs
	if len(logs) > 12 {
		logs = logs[len(logs)-12:]
	}
	summary := "Not connected · no log entries"
	if len(logs) > 0 {
		summary = logs[len(logs)-1].Text
	}
	toggleLabel := "Show log"
	toggleIcon := uikit.IconChevronDown
	if c.logExpanded {
		toggleLabel = "Hide log"
		toggleIcon = uikit.IconChevronUp
	}
	logBg := chrome.Colors.SurfaceContainerLowest
	if chrome.Colors.Surface.R >= 0x80 {
		// Keep clear contrast from light cards on Catppuccin Latte.
		logBg = chrome.Colors.SurfaceContainerHigh
	}
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainer, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.78), 1, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		rows := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 9, Bottom: 9, Left: 14, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "Connection log", uikit.TextTitleSmall, font.SemiBold, chrome.Colors.OnSurface, 1)
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							if c.logExpanded {
								return layout.Dimensions{Size: image.Pt(gtx.Constraints.Min.X, 0)}
							}
							return uikit.Inset{Left: 10, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return monoLabel(gtx, chrome, summary, unit.Sp(11.5), chrome.Colors.OnSurfaceVariant, 1)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return actionButtonWithIcon(gtx, chrome, &c.toggleLogButton, toggleLabel, toggleIcon, actionGhost, true, nil)
						}),
					)
				})
			}),
		}
		if c.logExpanded {
			rows = append(rows,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return cardDivider(gtx, chrome) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 10, Bottom: 10, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.BorderSurface(gtx, uikit.ShapeMedium, logBg, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.78), 1, func(gtx layout.Context) layout.Dimensions {
							if gtx.Constraints.Max.X > 0 {
								gtx.Constraints.Min.X = gtx.Constraints.Max.X
							}
							line := func(gtx layout.Context, text string, success bool) layout.Dimensions {
								prefix := ""
								tint := chrome.Colors.OnSurfaceVariant
								icon := uikit.IconTerminal
								if success {
									tint = chrome.Colors.OnSuccessContainer
									icon = uikit.IconCheck
								} else if chrome.ActionIcon == nil {
									prefix = "> "
								}
								return uikit.Inset{Top: 2, Bottom: 2, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											if chrome.ActionIcon == nil {
												return layout.Dimensions{}
											}
											return chrome.ActionIcon(gtx, icon, 11, tint)
										}),
										layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
											return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return monoLabel(gtx, chrome, prefix+text, unit.Sp(11.5), tint, 2)
											})
										}),
									)
								})
							}
							children := make([]layout.FlexChild, 0, 1+max(1, len(logs)))
							port := profile.Port
							if port <= 0 {
								port = 22
							}
							children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return line(gtx, fmt.Sprintf("ssh %s@%s -p %d", defaultText(profile.User, "user"), defaultText(profile.Host, "host"), port), false)
							}))
							if len(logs) == 0 {
								children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return line(gtx, "Not connected · port forwards: none", false)
								}))
							} else {
								for _, entry := range logs {
									entry := entry
									success := strings.HasPrefix(entry.Text, "Connected") || strings.HasPrefix(entry.Text, "Host key") || strings.HasPrefix(entry.Text, "Authenticated")
									children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return line(gtx, entry.Text, success)
									}))
								}
							}
							return uikit.Inset{Top: 7, Bottom: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
							})
						})
					})
				}),
			)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
	})
}

func (c *Component) layoutErrorBanner(gtx layout.Context, chrome uikit.Chrome, input Input, profile *Profile, errorText string) layout.Dimensions {
	host := strings.TrimSpace(c.hostEditor.Text())
	port, _ := parsePortInput(c.portEditor.Text())
	if profile != nil {
		if host == "" {
			host = profile.Host
		}
		if port <= 0 {
			port = profile.Port
		}
	}
	fixCmd := hostKeyMismatchCommand(host, port, errorText)
	copiedNow := !c.copiedFixAt.IsZero() && gtx.Now.Sub(c.copiedFixAt) < 2*time.Second
	if copiedNow {
		gtx.Execute(op.InvalidateCmd{At: c.copiedFixAt.Add(2 * time.Second)})
	}
	busy := c.busyAction != ""
	canRetry := !busy && c.mode == viewDetail && (c.lastFailedOp == "testing" || c.lastFailedOp == "connecting" || c.lastFailedOp == "connect_open" || c.lastFailedOp == "saving")

	return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.ErrorContainer, uikit.WithAlpha(chrome.Colors.OnErrorContainer, 0.45), 1, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		return uikit.Inset{Top: 7, Bottom: 7, Left: 10, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			children := []layout.FlexChild{
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if chrome.ActionIcon == nil {
						return layout.Dimensions{}
					}
					return chrome.ActionIcon(gtx, uikit.IconWarning, 13, chrome.Colors.OnErrorContainer)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 7, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, errorText, unit.Sp(11.5), font.Normal, chrome.Colors.OnErrorContainer, 4)
					})
				}),
			}
			if fixCmd != "" {
				label := "Copy known_hosts fix"
				if copiedNow && c.copiedFixKey == "banner" {
					label = "Copied"
				}
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return actionButtonWithIcon(gtx, chrome, &c.copyFixButton, label, uikit.IconCopy, actionSecondary, true, func() {
						c.copiedFixAt = gtx.Now
						c.copiedFixKey = "banner"
						gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(fixCmd))})
					})
				}))
			}
			if canRetry {
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return actionButton(gtx, chrome, &c.retryButton, "Retry", actionSecondary, true, func() {
							switch c.lastFailedOp {
							case "testing":
								c.triggerTestOrConnect(input, false)
							case "connecting":
								c.triggerTestOrConnect(input, true)
							case "saving":
								c.triggerSave(input)
							case "connect_open":
								c.triggerConnectAndOpen(input, profile)
							}
						})
					})
				}))
			}
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
		})
	})
}

func (c *Component) activeError(input Input) string {
	errorText := strings.TrimSpace(c.localError)
	if errorText == "" {
		rawInputErr := strings.TrimSpace(input.Error)
		if rawInputErr != "" && rawInputErr != c.dismissedError {
			errorText = rawInputErr
		}
	}
	return errorText
}

func (c *Component) layoutDetailFooter(gtx layout.Context, chrome uikit.Chrome, input Input, profile *Profile, compact, busy bool) layout.Dimensions {
	errorText := c.activeError(input)
	children := make([]layout.FlexChild, 0, 4)

	// Guard bar always sits ABOVE the footer buttons as a single unified dock.
	if input.GuardBar != nil {
		children = append(children, layout.Rigid(input.GuardBar))
	} else if c.pendingAction != nil {
		prompt := defaultText(c.pendingPrompt, "Discard unsaved connection changes?")
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return cardDivider(gtx, chrome) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return chrome.RoundedSurface(gtx, uikit.ShapeNone, uikit.WithAlpha(chrome.Colors.WarningContainer, 0.45), func(gtx layout.Context) layout.Dimensions {
					if gtx.Constraints.Max.X > 0 {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
					}
					return uikit.Inset{Top: 8, Bottom: 8, Left: 20, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if chrome.ActionIcon == nil {
									return layout.Dimensions{}
								}
								return chrome.ActionIcon(gtx, uikit.IconWarning, 14, chrome.Colors.OnWarningContainer)
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, prompt, unit.Sp(11.5), font.SemiBold, chrome.Colors.OnWarningContainer, 2)
								})
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return actionButton(gtx, chrome, &c.stayButton, "Stay", actionSecondary, true, func() {
									c.pendingAction = nil
									c.pendingPrompt = ""
								})
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return actionButton(gtx, chrome, &c.discardButton, "Discard", actionDanger, true, func() {
										action := c.pendingAction
										c.pendingAction = nil
										c.pendingPrompt = ""
										c.dirty = false
										if action != nil {
											action()
										}
									})
								})
							}),
						)
					})
				})
			}),
		)
	}

	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return cardDivider(gtx, chrome) }))
	if errorText != "" {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 8, Left: 20, Right: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutErrorBanner(gtx, chrome, input, profile, errorText)
			})
		}))
	}

	statusText := "Profiles are stored per user and never save passwords or passphrases."
	statusColor := chrome.Colors.OnSurfaceVariant
	var statusIcon uikit.Icon
	switch {
	case c.busyAction == "saving":
		statusText = "Saving connection…"
	case c.busyAction == "testing":
		statusText = "Testing connection…"
	case c.busyAction == "connecting":
		statusText = "Connecting…"
	case c.busyAction == "disconnecting":
		statusText = "Disconnecting…"
	case c.busyAction == "opening":
		statusText = "Opening remote session…"
	case c.busyAction == "connect_open":
		statusText = "Connecting and opening remote session…"
	case c.busyAction == "deleting":
		statusText = "Deleting connection…"
	case c.busyAction == "browsing":
		statusText = "Selecting private key…"
	case c.dirty:
		statusText = "Unsaved changes"
		statusColor = chrome.Colors.OnWarningContainer
		statusIcon = uikit.IconWarning
	case c.saveStatus != "":
		statusText = c.saveStatus
		statusColor = chrome.Colors.OnSuccessContainer
		statusIcon = uikit.IconCheck
	}

	saveLabel := "Save connection"
	if c.busyAction == "saving" {
		saveLabel = "Saving…"
	}
	alreadyConnected := profile != nil && strings.EqualFold(strings.TrimSpace(profile.State), "connected")
	primaryLabel := "Connect & Open"
	if alreadyConnected {
		primaryLabel = "Open remote session"
	}
	if c.busyAction == "connect_open" || c.busyAction == "opening" {
		primaryLabel = "Opening…"
	}
	canDiscard := c.dirty && !busy
	canSave := (c.dirty || c.selectedID == "") && !busy

	statusWidget := func(gtx layout.Context) layout.Dimensions {
		if statusIcon == "" || chrome.ActionIcon == nil {
			return chrome.Label(gtx, statusText, unit.Sp(11.5), font.Normal, statusColor, 2)
		}
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return chrome.ActionIcon(gtx, statusIcon, 12, statusColor)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, statusText, unit.Sp(11.5), font.Medium, statusColor, 2)
				})
			}),
		)
	}
	buttonRow := func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return actionButton(gtx, chrome, &c.discardChangesButton, "Discard changes", actionGhost, canDiscard, func() {
					c.Discard()
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return actionButton(gtx, chrome, &c.saveButton, saveLabel, actionSecondary, canSave, func() {
						c.triggerSave(input)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return actionButton(gtx, chrome, &c.primaryButton, primaryLabel, actionPrimary, !busy, func() {
						c.triggerConnectAndOpen(input, profile)
					})
				})
			}),
		)
	}

	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 10, Bottom: 10, Left: 20, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if gtx.Constraints.Max.X > 0 {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
			}
			if compact {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(statusWidget),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Top: 8}.Layout(gtx, buttonRow) }),
				)
			}
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Right: 10}.Layout(gtx, statusWidget)
				}),
				layout.Rigid(buttonRow),
			)
		})
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *Component) triggerSave(input Input) {
	draft := c.currentDraft()
	if !c.validateAndSetErrors(draft) {
		return
	}
	c.runOp(input, "saving", c.selectedID, func() sshOpResult {
		savedID, err := persistDraft(input, draft)
		return sshOpResult{savedID: savedID, saved: draft, err: err}
	})
}

func (c *Component) triggerTestOrConnect(input Input, isConnect bool) {
	draft := c.currentDraft()
	needSave := c.selectedID == "" || c.dirty
	if needSave && !c.validateAndSetErrors(draft) {
		return
	}
	id := c.selectedID
	action := "testing"
	if isConnect {
		action = "connecting"
	}
	c.runOp(input, action, id, func() sshOpResult {
		res := sshOpResult{}
		targetID := id
		if needSave {
			savedID, err := persistDraft(input, draft)
			if err != nil {
				res.err = err
				return res
			}
			res.savedID = savedID
			res.saved = draft
			if savedID != "" {
				targetID = savedID
			}
		}
		if isConnect {
			if input.OnConnect != nil {
				res.err = input.OnConnect(targetID, draft.Password, draft.Passphrase)
			}
		} else if input.OnTest != nil {
			res.err = input.OnTest(targetID, draft.Password, draft.Passphrase)
		}
		return res
	})
}

func (c *Component) triggerConnectAndOpen(input Input, profile *Profile) {
	draft := c.currentDraft()
	alreadyConnected := profile != nil && strings.EqualFold(strings.TrimSpace(profile.State), "connected")
	needSave := c.selectedID == "" || c.dirty
	if needSave && !c.validateAndSetErrors(draft) {
		return
	}
	if !alreadyConnected && !needSave && !c.validateAndSetErrors(draft) {
		return
	}
	fallbackID := ""
	if profile != nil {
		fallbackID = profile.ID
	}
	selectedID := c.selectedID
	c.runOp(input, "connect_open", selectedID, func() sshOpResult {
		var res sshOpResult
		id := selectedID
		if needSave {
			savedID, err := persistDraft(input, draft)
			if err != nil {
				return sshOpResult{err: err}
			}
			res = sshOpResult{savedID: savedID, saved: draft}
			if savedID != "" {
				id = savedID
			}
		}
		if id == "" {
			id = fallbackID
		}
		if id == "" {
			return res
		}
		if input.OnConnect != nil && !alreadyConnected {
			if err := input.OnConnect(id, draft.Password, draft.Passphrase); err != nil {
				res.err = err
				return res
			}
		}
		if input.OnOpenSession != nil {
			if err := input.OnOpenSession(id); err != nil {
				res.err = err
				return res
			}
		}
		res.closeOK = true
		return res
	})
}

func persistDraft(input Input, draft ProfileDraft) (string, error) {
	if input.OnSave == nil {
		return draft.ID, nil
	}
	persisted := draft
	persisted.Password = ""
	persisted.Passphrase = ""
	return input.OnSave(persisted)
}

func hostKeyMismatchCommand(host string, port int, errText string) string {
	lower := strings.ToLower(errText)
	if !strings.Contains(lower, "known_hosts") &&
		!strings.Contains(lower, "host identification has changed") &&
		!strings.Contains(lower, "host key verification failed") &&
		!strings.Contains(lower, "host key mismatch") {
		return ""
	}
	host = strings.TrimSpace(host)
	if host == "" || strings.ContainsAny(host, " \t\r\n;|&$`'\"") {
		return ""
	}
	if port > 0 && port != 22 {
		return fmt.Sprintf("ssh-keygen -R [%s]:%d", host, port)
	}
	return "ssh-keygen -R " + host
}

func sshStateLabel(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "connected":
		return "Connected"
	case "connecting":
		return "Connecting…"
	case "failed":
		return "Failed"
	default:
		return "Disconnected"
	}
}

func targetLabel(profile Profile) string {
	host := profile.Host
	if host == "" {
		return "not configured"
	}
	port := profile.Port
	if port <= 0 {
		port = 22
	}
	var b strings.Builder
	var numBuf [16]byte
	b.Grow(len(profile.User) + len(host) + 8)
	b.WriteString(profile.User)
	b.WriteByte('@')
	b.WriteString(host)
	b.WriteByte(':')
	b.Write(strconv.AppendInt(numBuf[:0], int64(port), 10))
	return b.String()
}

func latencyLabel(ms int64) string {
	if ms <= 0 {
		return "—"
	}
	var buf [24]byte
	return string(append(strconv.AppendInt(buf[:0], ms, 10), " ms"...))
}

func (c *Component) cachedUptimeLabel(connectedAt time.Time) string {
	if connectedAt.IsZero() {
		return "—"
	}
	duration := time.Since(connectedAt)
	if duration < 0 {
		duration = 0
	}
	total := int64(duration / time.Second)
	if c.lastUptimeAt.Equal(connectedAt) && c.lastUptimeSec == total && c.lastUptimeLabel != "" {
		return c.lastUptimeLabel
	}
	label := formatUptime(total)
	c.lastUptimeAt = connectedAt
	c.lastUptimeSec = total
	c.lastUptimeLabel = label
	return label
}

func formatUptime(total int64) string {
	var buf [16]byte
	appendTwo := func(dst []byte, v int64) []byte {
		if v < 10 {
			dst = append(dst, '0')
		}
		return strconv.AppendInt(dst, v, 10)
	}
	out := appendTwo(buf[:0], total/3600)
	out = append(out, ':')
	out = appendTwo(out, (total%3600)/60)
	out = append(out, ':')
	out = appendTwo(out, total%60)
	return string(out)
}

func cardDivider(gtx layout.Context, chrome uikit.Chrome) layout.Dimensions {
	h := max(1, gtx.Dp(1))
	w := gtx.Constraints.Max.X
	if w <= 0 {
		w = gtx.Constraints.Min.X
	}
	gtx.Constraints.Min = image.Pt(w, h)
	gtx.Constraints.Max = image.Pt(w, h)
	paint.FillShape(gtx.Ops, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.65), clip.Rect{Max: image.Pt(w, h)}.Op())
	return layout.Dimensions{Size: image.Pt(w, h)}
}

type actionVariant uint8

const (
	actionSecondary actionVariant = iota
	actionPrimary
	actionGhost
	actionDanger
	actionDangerSolid
)

func actionButton(gtx layout.Context, chrome uikit.Chrome, btn *widget.Clickable, label string, variant actionVariant, enabled bool, action func()) layout.Dimensions {
	return actionButtonWithIcon(gtx, chrome, btn, label, "", variant, enabled, action)
}

func actionButtonWithIcon(gtx layout.Context, chrome uikit.Chrome, btn *widget.Clickable, label string, icon uikit.Icon, variant actionVariant, enabled bool, action func()) layout.Dimensions {
	if btn.Clicked(gtx) && enabled && action != nil {
		action()
		gtx.Execute(op.InvalidateCmd{})
	}
	h := gtx.Dp(32)
	gtx.Constraints.Min.Y = h
	bg := chrome.Colors.SurfaceContainerHigh
	fg := chrome.Colors.OnSurface
	border := uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.9)
	switch variant {
	case actionPrimary:
		bg = chrome.Colors.Primary
		fg = chrome.Colors.OnPrimary
		border = color.NRGBA{}
	case actionGhost:
		bg = color.NRGBA{}
		fg = chrome.Colors.OnSurfaceVariant
		border = color.NRGBA{}
	case actionDanger:
		bg = color.NRGBA{}
		fg = chrome.Colors.OnErrorContainer
		border = uikit.WithAlpha(chrome.Colors.OnErrorContainer, 0.55)
	case actionDangerSolid:
		bg = chrome.Colors.ErrorContainer
		fg = chrome.Colors.OnErrorContainer
		border = uikit.WithAlpha(chrome.Colors.OnErrorContainer, 0.5)
	}
	if !enabled {
		bg = color.NRGBA{}
		fg = chrome.Colors.Outline
		if variant == actionPrimary || variant == actionDangerSolid || variant == actionSecondary {
			bg = uikit.WithAlpha(chrome.Colors.SurfaceContainerLow, 0.55)
		}
		if border.A > 0 {
			border = uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.5)
		}
	} else if btn.Hovered() {
		switch variant {
		case actionPrimary:
			bg = uikit.InterpolateColor(bg, chrome.Colors.OnSurface, 0.12)
		case actionDanger, actionDangerSolid:
			bg = chrome.Colors.ErrorContainer
			fg = chrome.Colors.OnErrorContainer
		default:
			bg = chrome.Colors.SurfaceContainerHighest
			fg = chrome.Colors.OnSurface
		}
	}
	semantic.Button.Add(gtx.Ops)
	semantic.EnabledOp(enabled).Add(gtx.Ops)
	semantic.DescriptionOp(label).Add(gtx.Ops)
	surface := func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = h
		borderWidth := 1
		if border.A == 0 {
			borderWidth = 0
		}
		return chrome.BorderSurface(gtx, uikit.ShapeMedium, bg, border, borderWidth, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = h
			return uikit.Inset{Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if icon == "" || chrome.ActionIcon == nil {
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, label, unit.Sp(12), font.SemiBold, fg, 1)
					})
				}
				return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return chrome.ActionIcon(gtx, icon, 13, fg)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, label, unit.Sp(12), font.SemiBold, fg, 1)
							})
						}),
					)
				})
			})
		})
	}
	if !enabled {
		return surface(gtx)
	}
	dims := btn.Layout(gtx, surface)
	drawFocusRing(gtx, chrome, btn, dims.Size, uikit.ShapeMedium)
	return dims
}

func iconToggleButton(gtx layout.Context, chrome uikit.Chrome, btn *widget.Clickable, icon uikit.Icon, description string) layout.Dimensions {
	size := gtx.Dp(34)
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	bg := chrome.Colors.SurfaceContainerHigh
	if btn.Hovered() {
		bg = chrome.Colors.SurfaceContainerHighest
	}
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp(description).Add(gtx.Ops)
	dims := btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(size, size)
		gtx.Constraints.Max = image.Pt(size, size)
		return chrome.BorderSurface(gtx, uikit.ShapeMedium, bg, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.9), 1, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if chrome.ActionIcon == nil {
					return layout.Dimensions{}
				}
				return chrome.ActionIcon(gtx, icon, 15, chrome.Colors.OnSurfaceVariant)
			})
		})
	})
	drawFocusRing(gtx, chrome, btn, dims.Size, uikit.ShapeMedium)
	return dims
}

func drawFocusRing(gtx layout.Context, chrome uikit.Chrome, tag any, size image.Point, radius unit.Dp) {
	if !gtx.Focused(tag) {
		return
	}
	widget.Border{
		Color:        uikit.WithAlpha(chrome.Colors.Primary, 0.85),
		CornerRadius: radius,
		Width:        1,
	}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: size}
	})
}

func monoLabel(gtx layout.Context, chrome uikit.Chrome, value string, size unit.Sp, tint color.NRGBA, maxLines int) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	paint.ColorOp{Color: tint}.Add(gtx.Ops)
	face := font.Font{Weight: font.Normal}
	if chrome.MonoFont != nil {
		face = chrome.MonoFont(font.Normal)
	}
	var shaper *text.Shaper
	if chrome.Material != nil {
		shaper = chrome.Material.Shaper
	}
	if shaper == nil {
		shaper = uikit.FallbackShaper()
	}
	return widget.Label{MaxLines: maxLines}.Layout(gtx, shaper, face, size, value, macro.Stop())
}

func defaultText(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
