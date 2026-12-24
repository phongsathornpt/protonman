package sshservice

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshconnection"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
)

const (
	maxSSHLogEntries    = sshconnection.LogEntryLimit
	maxSSHLogEntryBytes = sshconnection.LogEntryMaxBytes
	sshConnectTimeout   = sshconnection.ConnectTimeout
)

// SSHSecrets carries ephemeral credentials for one test/connect operation.
// Values are never persisted by the service.
type SSHSecrets struct {
	Password   string
	Passphrase string
}

// SSHConnectionsRepository persists SSH connection profiles without secrets.
type SSHConnectionsRepository interface {
	Load(context.Context) ([]sshconnection.Profile, error)
	Save(context.Context, []sshconnection.Profile) error
}

// SSHRemoteClient is a live authenticated SSH connection owned by the
// outbound SSH adapter.
type SSHRemoteClient interface {
	Status() sshconnection.ConnectionStatus
	OpenACPStream(context.Context) (io.ReadWriteCloser, error)
	OpenTerminal(ctx context.Context, cols, rows int, cwd string) (terminalservice.TerminalProcess, error)
	Disconnect() error
}

// SSHConnector is the outbound boundary for testing and opening SSH sessions.
type SSHConnector interface {
	Test(context.Context, sshconnection.Profile, SSHSecrets) (sshconnection.ConnectionStatus, []sshconnection.LogEntry, error)
	Connect(context.Context, sshconnection.Profile, SSHSecrets, func(sshconnection.LogEntry)) (SSHRemoteClient, error)
}

// SSHDisconnectNotifier is an optional interface implemented by remote clients
// that detect asynchronous connection loss (e.g. failed keepalives).
type SSHDisconnectNotifier interface {
	SetOnDisconnect(func(error))
}

// SSHConfigHostLister is an optional interface implemented by connectors that
// can enumerate concrete Host aliases from OpenSSH client config.
type SSHConfigHostLister interface {
	ListConfigHosts() []sshconnection.ConfigHostEntry
}

// SSHConnectionInfo is the immutable status projection for one connection.
type SSHConnectionInfo struct {
	State       string
	LatencyMs   int64
	AuthMethod  string
	HostKey     string
	ConnectedAt time.Time
	Error       string
}

// SSHLogEntry is one redacted, bounded connection log line.
type SSHLogEntry struct {
	At   time.Time
	Text string
}

// SSHProfileState binds a persisted profile with its live status and logs.
type SSHProfileState struct {
	Profile sshconnection.Profile
	Status  SSHConnectionInfo
	Logs    []SSHLogEntry
}

type sshConnectionRecord struct {
	status sshconnection.ConnectionStatus
	logs   []sshconnection.LogEntry
}

// SSHConnections owns SSH profile persistence, live connection lifecycle,
// status/log bounds, and ephemeral secret handling.
type SSHConnections struct {
	repository SSHConnectionsRepository
	connector  SSHConnector

	persistMu  sync.Mutex
	mu         sync.RWMutex
	profiles   []sshconnection.Profile
	records    map[string]*sshConnectionRecord
	clients    map[string]SSHRemoteClient
	connectGen map[string]uint64
	connecting map[string]bool
	onChange   func()
}

func NewSSHConnections(repository SSHConnectionsRepository, connector SSHConnector) *SSHConnections {
	return &SSHConnections{
		repository: repository,
		connector:  connector,
		records:    make(map[string]*sshConnectionRecord),
		clients:    make(map[string]SSHRemoteClient),
		connectGen: make(map[string]uint64),
		connecting: make(map[string]bool),
	}
}

func (s *SSHConnections) Available() bool {
	return s != nil && s.repository != nil && s.connector != nil
}

// ListConfigHosts returns concrete Host aliases discovered from the user's
// OpenSSH client config when supported by the configured connector.
func (s *SSHConnections) ListConfigHosts() []sshconnection.ConfigHostEntry {
	if s == nil || s.connector == nil {
		return nil
	}
	lister, ok := s.connector.(SSHConfigHostLister)
	if !ok {
		return nil
	}
	return lister.ListConfigHosts()
}

func (s *SSHConnections) SetOnChange(fn func()) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.onChange = fn
	s.mu.Unlock()
}

func (s *SSHConnections) notify() {
	if s == nil {
		return
	}
	s.mu.RLock()
	fn := s.onChange
	s.mu.RUnlock()
	if fn != nil {
		fn()
	}
}

func (s *SSHConnections) Load(ctx context.Context) error {
	if s == nil {
		return errors.New("SSH connection service is unavailable")
	}
	if s.repository == nil {
		return errors.New("SSH connection repository is unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	profiles, err := s.repository.Load(ctx)
	if err != nil {
		return err
	}
	normalized, err := sshconnection.NormalizeProfiles(profiles)
	if err != nil {
		return err
	}
	var removedClients []SSHRemoteClient
	s.mu.Lock()
	s.profiles = normalized
	for id := range s.records {
		if !profileExists(normalized, id) {
			delete(s.records, id)
		}
	}
	for id, client := range s.clients {
		if !profileExists(normalized, id) {
			s.bumpConnectGenLocked(id)
			removedClients = append(removedClients, client)
			delete(s.clients, id)
		}
	}
	s.mu.Unlock()
	for _, client := range removedClients {
		if client != nil {
			_ = client.Disconnect()
		}
	}
	s.notify()
	return nil
}

func profileExists(profiles []sshconnection.Profile, id string) bool {
	return slices.ContainsFunc(profiles, func(profile sshconnection.Profile) bool { return profile.ID == id })
}

func (s *SSHConnections) Profiles() []sshconnection.Profile {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return sshconnection.CloneProfiles(s.profiles)
}

func (s *SSHConnections) Snapshot() []SSHProfileState {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]SSHProfileState, 0, len(s.profiles))
	for _, profile := range s.profiles {
		state := SSHProfileState{Profile: profile}
		if record, ok := s.records[profile.ID]; ok {
			state.Status = sshInfoFromStatus(record.status)
			logs := make([]SSHLogEntry, 0, len(record.logs))
			for _, entry := range record.logs {
				logs = append(logs, SSHLogEntry{At: entry.At, Text: entry.Text})
			}
			state.Logs = logs
		} else {
			state.Status = SSHConnectionInfo{State: string(sshconnection.StateDisconnected)}
		}
		out = append(out, state)
	}
	return out
}

func (s *SSHConnections) SaveProfile(profile sshconnection.Profile) (sshconnection.Profile, error) {
	if s == nil || s.repository == nil {
		return sshconnection.Profile{}, errors.New("SSH connection repository is unavailable")
	}
	if strings.TrimSpace(profile.ID) == "" {
		profile.ID = newSSHConnectionID()
	}
	normalized, err := sshconnection.NormalizeProfile(profile)
	if err != nil {
		return sshconnection.Profile{}, err
	}
	s.persistMu.Lock()
	defer s.persistMu.Unlock()
	s.mu.RLock()
	updated := make([]sshconnection.Profile, 0, len(s.profiles)+1)
	replaced := false
	transportChanged := false
	for _, existing := range s.profiles {
		if existing.ID == normalized.ID {
			if !sshconnection.TransportEqual(existing, normalized) {
				transportChanged = true
			}
			updated = append(updated, normalized)
			replaced = true
			continue
		}
		updated = append(updated, existing)
	}
	s.mu.RUnlock()
	if !replaced {
		updated = append(updated, normalized)
	}
	profiles, err := sshconnection.NormalizeProfiles(updated)
	if err != nil {
		return sshconnection.Profile{}, err
	}
	// Persist before publishing the in-memory change without holding s.mu across I/O.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.repository.Save(ctx, profiles); err != nil {
		return sshconnection.Profile{}, err
	}
	var staleClient SSHRemoteClient
	s.mu.Lock()
	s.profiles = profiles
	if transportChanged {
		s.bumpConnectGenLocked(normalized.ID)
		staleClient = s.clients[normalized.ID]
		delete(s.clients, normalized.ID)
		if record, ok := s.records[normalized.ID]; ok {
			record.status = sshconnection.ConnectionStatus{State: sshconnection.StateDisconnected}
			s.appendLogLocked(record, "Connection settings changed; disconnected previous session", SSHSecrets{})
		}
	}
	s.mu.Unlock()
	if staleClient != nil {
		_ = staleClient.Disconnect()
	}
	s.notify()
	return normalized, nil
}

func (s *SSHConnections) DeleteProfile(id string) error {
	if s == nil || s.repository == nil {
		return errors.New("SSH connection repository is unavailable")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("connection id is required")
	}
	s.persistMu.Lock()
	defer s.persistMu.Unlock()
	s.mu.RLock()
	updated := make([]sshconnection.Profile, 0, len(s.profiles))
	for _, profile := range s.profiles {
		if profile.ID != id {
			updated = append(updated, profile)
		}
	}
	s.mu.RUnlock()
	// Persist before disconnecting or removing runtime state so save failures keep live sessions intact.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.repository.Save(ctx, updated); err != nil {
		return err
	}
	s.mu.Lock()
	s.profiles = updated
	s.bumpConnectGenLocked(id)
	client := s.clients[id]
	delete(s.clients, id)
	delete(s.records, id)
	s.mu.Unlock()
	if client != nil {
		_ = client.Disconnect()
	}
	s.notify()
	return nil
}

func newSSHConnectionID() string {
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("ssh-%d", time.Now().UnixNano())
	}
	return "ssh-" + hex.EncodeToString(buf[:])
}

func (s *SSHConnections) profileForID(id string) (sshconnection.Profile, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, profile := range s.profiles {
		if profile.ID == id {
			return profile, true
		}
	}
	return sshconnection.Profile{}, false
}

// Profile returns one persisted connection profile by id.
func (s *SSHConnections) Profile(id string) (sshconnection.Profile, error) {
	if s == nil {
		return sshconnection.Profile{}, errors.New("SSH connection service is unavailable")
	}
	profile, ok := s.profileForID(strings.TrimSpace(id))
	if !ok {
		return sshconnection.Profile{}, errors.New("SSH connection not found")
	}
	return profile, nil
}

func (s *SSHConnections) TestConnection(ctx context.Context, id string, secrets SSHSecrets) (SSHConnectionInfo, error) {
	if s == nil || s.connector == nil {
		return SSHConnectionInfo{}, errors.New("SSH connector is unavailable")
	}
	profile, ok := s.profileForID(strings.TrimSpace(id))
	if !ok {
		return SSHConnectionInfo{}, errors.New("SSH connection not found")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	callCtx, cancel := context.WithTimeout(ctx, sshConnectTimeout)
	defer cancel()
	status, logs, err := s.connector.Test(callCtx, profile, secrets)
	info := sshInfoFromStatus(status)
	info.Error = redactAndCompactText(info.Error, secrets)
	if err != nil && info.Error == "" {
		info.Error = compactSSHError(err, secrets)
	}
	if err != nil {
		info.State = string(sshconnection.StateFailed)
	}
	s.mu.Lock()
	if !profileExists(s.profiles, profile.ID) {
		s.mu.Unlock()
		return info, err
	}
	record := s.recordLocked(profile.ID)
	if record.status.State != sshconnection.StateConnected && record.status.State != sshconnection.StateConnecting {
		record.status = sshStatusFromInfo(info)
	}
	for _, entry := range logs {
		s.appendLogLocked(record, entry.Text, secrets)
	}
	if err != nil && record.status.State != sshconnection.StateConnected && record.status.State != sshconnection.StateConnecting {
		s.appendLogLocked(record, "Test failed: "+compactSSHError(err, secrets), secrets)
	}
	s.mu.Unlock()
	s.notify()
	return info, err
}

func (s *SSHConnections) Connect(ctx context.Context, id string, secrets SSHSecrets) (SSHConnectionInfo, error) {
	if s == nil || s.connector == nil {
		return SSHConnectionInfo{}, errors.New("SSH connector is unavailable")
	}
	profile, ok := s.profileForID(strings.TrimSpace(id))
	if !ok {
		return SSHConnectionInfo{}, errors.New("SSH connection not found")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	callCtx, cancel := context.WithTimeout(ctx, sshConnectTimeout)
	defer cancel()
	var staleExisting SSHRemoteClient
	s.mu.Lock()
	if existing := s.clients[profile.ID]; existing != nil {
		status := existing.Status()
		if status.State == sshconnection.StateConnected || status.State == "" {
			s.mu.Unlock()
			return sshInfoFromStatus(status), nil
		}
		staleExisting = existing
		delete(s.clients, profile.ID)
	}
	if s.connecting == nil {
		s.connecting = make(map[string]bool)
	}
	if s.connecting[profile.ID] {
		s.mu.Unlock()
		return SSHConnectionInfo{State: string(sshconnection.StateConnecting)}, errors.New("SSH connection is already in progress")
	}
	s.connecting[profile.ID] = true
	gen := s.connectGen[profile.ID]
	record := s.recordLocked(profile.ID)
	record.status = sshconnection.ConnectionStatus{State: sshconnection.StateConnecting}
	s.mu.Unlock()
	if staleExisting != nil {
		_ = staleExisting.Disconnect()
	}
	s.notify()

	defer func() {
		s.mu.Lock()
		if s.connectGen[profile.ID] == gen && s.connecting != nil {
			delete(s.connecting, profile.ID)
		}
		s.mu.Unlock()
	}()

	// Clear explicit handshake secrets as soon as Connect returns so the
	// long-lived stderr log callback does not retain credentials in memory.
	var secretsMu sync.Mutex
	activeSecrets := secrets
	sawConnectedLog := false
	client, err := s.connector.Connect(callCtx, profile, secrets, func(entry sshconnection.LogEntry) {
		secretsMu.Lock()
		logSecrets := activeSecrets
		if strings.HasPrefix(entry.Text, "Connected to ") {
			sawConnectedLog = true
		}
		secretsMu.Unlock()
		s.mu.Lock()
		if !profileExists(s.profiles, profile.ID) || s.connectGen[profile.ID] != gen {
			s.mu.Unlock()
			return
		}
		rec := s.recordLocked(profile.ID)
		s.appendLogLocked(rec, entry.Text, logSecrets)
		s.mu.Unlock()
		s.notify()
	})
	secretsMu.Lock()
	activeSecrets = SSHSecrets{}
	loggedConnected := sawConnectedLog
	secretsMu.Unlock()
	if err != nil {
		info := SSHConnectionInfo{State: string(sshconnection.StateFailed), Error: compactSSHError(err, secrets)}
		s.mu.Lock()
		if !profileExists(s.profiles, profile.ID) || s.connectGen[profile.ID] != gen {
			s.mu.Unlock()
			return info, err
		}
		record := s.recordLocked(profile.ID)
		record.status = sshStatusFromInfo(info)
		s.appendLogLocked(record, "Connect failed: "+info.Error, secrets)
		s.mu.Unlock()
		s.notify()
		return info, err
	}
	if client == nil {
		info := SSHConnectionInfo{State: string(sshconnection.StateFailed), Error: "SSH connector returned no client"}
		s.mu.Lock()
		if profileExists(s.profiles, profile.ID) && s.connectGen[profile.ID] == gen {
			record := s.recordLocked(profile.ID)
			record.status = sshStatusFromInfo(info)
		}
		s.mu.Unlock()
		s.notify()
		return info, errors.New("SSH connector returned no client")
	}
	info := sshInfoFromStatus(client.Status())
	info.Error = redactAndCompactText(info.Error, secrets)
	if info.State == "" {
		info.State = string(sshconnection.StateConnected)
	}
	if notifier, ok := client.(SSHDisconnectNotifier); ok {
		profileID := profile.ID
		notifier.SetOnDisconnect(func(dropErr error) {
			s.handleClientDropped(profileID, gen, client, dropErr)
		})
	}
	s.mu.Lock()
	if !profileExists(s.profiles, profile.ID) || s.connectGen[profile.ID] != gen {
		s.mu.Unlock()
		_ = client.Disconnect()
		return SSHConnectionInfo{State: string(sshconnection.StateDisconnected)}, errors.New("SSH connection was canceled or deleted")
	}
	// A concurrent connect could have won; keep the existing client in that
	// case and close the losing connection.
	if current := s.clients[profile.ID]; current != nil && current != client {
		s.mu.Unlock()
		_ = client.Disconnect()
		return sshInfoFromStatus(current.Status()), nil
	}
	if s.clients == nil {
		s.clients = make(map[string]SSHRemoteClient)
	}
	s.clients[profile.ID] = client
	record = s.recordLocked(profile.ID)
	record.status = sshStatusFromInfo(info)
	if !loggedConnected {
		s.appendLogLocked(record, "Connected to "+profile.Target(), secrets)
	}
	s.mu.Unlock()
	s.notify()
	return info, nil
}

func (s *SSHConnections) Disconnect(id string) error {
	if s == nil {
		return nil
	}
	id = strings.TrimSpace(id)
	s.mu.Lock()
	s.bumpConnectGenLocked(id)
	client := s.clients[id]
	delete(s.clients, id)
	changed := client != nil
	if record, ok := s.records[id]; ok && (changed || record.status.State != sshconnection.StateDisconnected) {
		record.status = sshconnection.ConnectionStatus{State: sshconnection.StateDisconnected}
		s.appendLogLocked(record, "Disconnected", SSHSecrets{})
		changed = true
	}
	s.mu.Unlock()
	var err error
	if client != nil {
		err = client.Disconnect()
	}
	if changed {
		s.notify()
	}
	return err
}

func (s *SSHConnections) OpenACPStream(ctx context.Context, id string) (io.ReadWriteCloser, error) {
	client, err := s.connectedClient(id)
	if err != nil {
		return nil, err
	}
	return client.OpenACPStream(ctx)
}

func (s *SSHConnections) OpenTerminal(ctx context.Context, id string, cols, rows int, cwd string) (terminalservice.TerminalProcess, error) {
	client, err := s.connectedClient(id)
	if err != nil {
		return nil, err
	}
	return client.OpenTerminal(ctx, cols, rows, cwd)
}

func (s *SSHConnections) handleClientDropped(id string, gen uint64, client SSHRemoteClient, dropErr error) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.connectGen[id] != gen || s.clients[id] != client {
		s.mu.Unlock()
		return
	}
	delete(s.clients, id)
	if profileExists(s.profiles, id) {
		record := s.recordLocked(id)
		errText := "connection lost"
		if dropErr != nil {
			errText = compactSSHError(dropErr, SSHSecrets{})
		}
		record.status = sshconnection.ConnectionStatus{
			State: sshconnection.StateFailed,
			Error: errText,
		}
		s.appendLogLocked(record, "Disconnected: "+errText, SSHSecrets{})
	}
	s.mu.Unlock()
	s.notify()
}

func (s *SSHConnections) connectedClient(id string) (SSHRemoteClient, error) {
	if s == nil {
		return nil, errors.New("SSH connection service is unavailable")
	}
	id = strings.TrimSpace(id)
	s.mu.RLock()
	client := s.clients[id]
	s.mu.RUnlock()
	if client == nil {
		return nil, errors.New("SSH connection is not connected")
	}
	if st := client.Status().State; st == sshconnection.StateDisconnected || st == sshconnection.StateFailed {
		return nil, errors.New("SSH connection is not connected")
	}
	return client, nil
}

func (s *SSHConnections) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.onChange = nil
	clients := make([]SSHRemoteClient, 0, len(s.clients))
	for id, client := range s.clients {
		s.bumpConnectGenLocked(id)
		clients = append(clients, client)
		delete(s.clients, id)
	}
	s.mu.Unlock()
	for _, client := range clients {
		if client != nil {
			_ = client.Disconnect()
		}
	}
}

func (s *SSHConnections) recordLocked(id string) *sshConnectionRecord {
	if s.records == nil {
		s.records = make(map[string]*sshConnectionRecord)
	}
	record := s.records[id]
	if record == nil {
		record = &sshConnectionRecord{status: sshconnection.ConnectionStatus{State: sshconnection.StateDisconnected}}
		s.records[id] = record
	}
	return record
}

func (s *SSHConnections) bumpConnectGenLocked(id string) {
	if s.connectGen == nil {
		s.connectGen = make(map[string]uint64)
	}
	s.connectGen[id]++
}

func (s *SSHConnections) appendLogLocked(record *sshConnectionRecord, text string, secrets SSHSecrets) {
	text = redactSSHText(strings.TrimSpace(text), secrets)
	if text == "" {
		return
	}
	text = truncateUTF8Bytes(text, maxSSHLogEntryBytes, "")
	record.logs = append(record.logs, sshconnection.LogEntry{At: time.Now().UTC(), Text: text})
	if len(record.logs) > maxSSHLogEntries {
		record.logs = append([]sshconnection.LogEntry(nil), record.logs[len(record.logs)-maxSSHLogEntries:]...)
	}
}

func redactSSHText(text string, secrets SSHSecrets) string {
	return sshconnection.RedactText(text, secrets.Password, secrets.Passphrase)
}

func sshInfoFromStatus(status sshconnection.ConnectionStatus) SSHConnectionInfo {
	state := string(status.State)
	if state == "" {
		state = string(sshconnection.StateDisconnected)
	}
	return SSHConnectionInfo{
		State:       state,
		LatencyMs:   status.Latency.Milliseconds(),
		AuthMethod:  status.AuthMethod,
		HostKey:     status.HostKey,
		ConnectedAt: status.ConnectedAt,
		Error:       status.Error,
	}
}

func sshStatusFromInfo(info SSHConnectionInfo) sshconnection.ConnectionStatus {
	return sshconnection.ConnectionStatus{
		State:       sshconnection.State(info.State),
		Latency:     time.Duration(info.LatencyMs) * time.Millisecond,
		AuthMethod:  info.AuthMethod,
		HostKey:     info.HostKey,
		ConnectedAt: info.ConnectedAt,
		Error:       info.Error,
	}
}

func compactSSHError(err error, secrets SSHSecrets) string {
	if err == nil {
		return ""
	}
	return redactAndCompactText(err.Error(), secrets)
}

func redactAndCompactText(text string, secrets SSHSecrets) string {
	message := strings.Join(strings.Fields(redactSSHText(text, secrets)), " ")
	return truncateUTF8Bytes(message, 300, "…")
}

func truncateUTF8Bytes(value string, maxBytes int, suffix string) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(value) <= maxBytes {
		return value
	}
	if len(suffix) >= maxBytes {
		return suffix[:maxBytes]
	}
	cut := maxBytes - len(suffix)
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut] + suffix
}
