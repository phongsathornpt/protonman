package sshservice

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshconnection"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
)

type memorySSHRepo struct {
	profiles []sshconnection.Profile
	saved    []sshconnection.Profile
	err      error
}

func (r *memorySSHRepo) Load(context.Context) ([]sshconnection.Profile, error) {
	if r.err != nil {
		return nil, r.err
	}
	return sshconnection.CloneProfiles(r.profiles), nil
}

func (r *memorySSHRepo) Save(_ context.Context, profiles []sshconnection.Profile) error {
	if r.err != nil {
		return r.err
	}
	r.saved = sshconnection.CloneProfiles(profiles)
	return nil
}

type fakeSSHRemoteClient struct {
	disconnected int
}

func (c *fakeSSHRemoteClient) Status() sshconnection.ConnectionStatus {
	return sshconnection.ConnectionStatus{State: sshconnection.StateConnected, AuthMethod: "publickey", HostKey: "SHA256:test"}
}

func (c *fakeSSHRemoteClient) OpenACPStream(context.Context) (io.ReadWriteCloser, error) {
	return nil, nil
}

func (c *fakeSSHRemoteClient) OpenTerminal(context.Context, int, int, string) (terminalservice.TerminalProcess, error) {
	return nil, nil
}

func (c *fakeSSHRemoteClient) Disconnect() error {
	c.disconnected++
	return nil
}

type fakeSSHConnector struct {
	testStatus  sshconnection.ConnectionStatus
	testLogs    []sshconnection.LogEntry
	testErr     error
	client      *fakeSSHRemoteClient
	connectErr  error
	lastSecrets SSHSecrets
}

func (c *fakeSSHConnector) Test(_ context.Context, profile sshconnection.Profile, secrets SSHSecrets) (sshconnection.ConnectionStatus, []sshconnection.LogEntry, error) {
	c.lastSecrets = secrets
	if c.testLogs == nil {
		return c.testStatus, nil, c.testErr
	}
	return c.testStatus, c.testLogs, c.testErr
}

func (c *fakeSSHConnector) Connect(_ context.Context, profile sshconnection.Profile, secrets SSHSecrets, onLog func(sshconnection.LogEntry)) (SSHRemoteClient, error) {
	c.lastSecrets = secrets
	if onLog != nil {
		onLog(sshconnection.LogEntry{Text: "Authenticated with " + secrets.Password})
	}
	if c.connectErr != nil {
		return nil, c.connectErr
	}
	if c.client == nil {
		c.client = &fakeSSHRemoteClient{}
	}
	return c.client, nil
}

func sshTestProfile(id string) sshconnection.Profile {
	return sshconnection.Profile{
		ID: id, Name: "staging-frontend", Host: "staging.example.com", Port: 22, User: "ubuntu",
		AuthMethod: sshconnection.AuthPassword, RemoteWorkspace: "/srv/app/design-review",
		KeepAlive: true, ForwardAgent: false,
	}
}

func TestSSHConnectionsPersistsProfilesAndConnectionLifecycle(t *testing.T) {
	repo := &memorySSHRepo{}
	connector := &fakeSSHConnector{testStatus: sshconnection.ConnectionStatus{
		State: sshconnection.StateConnected, Latency: 42_000_000, AuthMethod: "publickey", HostKey: "SHA256:abc",
	}}
	service := NewSSHConnections(repo, connector)
	notifications := 0
	service.SetOnChange(func() { notifications++ })
	if !service.Available() {
		t.Fatal("service should be available")
	}
	changes := 0
	_ = changes
	saved, err := service.SaveProfile(sshTestProfile(""))
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID == "" || len(repo.saved) != 1 || repo.saved[0].ID != saved.ID {
		t.Fatalf("saved = %#v repo=%#v", saved, repo.saved)
	}
	if notifications == 0 {
		t.Fatal("SaveProfile did not notify")
	}

	info, err := service.TestConnection(context.Background(), saved.ID, SSHSecrets{Password: "super-secret"})
	if err != nil {
		t.Fatal(err)
	}
	if info.State != string(sshconnection.StateConnected) || info.LatencyMs != 42 || info.AuthMethod != "publickey" {
		t.Fatalf("test info = %#v", info)
	}
	if connector.lastSecrets.Password != "super-secret" {
		t.Fatal("test secrets were not forwarded to connector")
	}

	info, err = service.Connect(context.Background(), saved.ID, SSHSecrets{Password: "super-secret"})
	if err != nil {
		t.Fatal(err)
	}
	if info.State != string(sshconnection.StateConnected) {
		t.Fatalf("connect info = %#v", info)
	}
	snapshot := service.Snapshot()
	if len(snapshot) != 1 || snapshot[0].Status.State != "connected" {
		t.Fatalf("snapshot = %#v", snapshot)
	}
	for _, entry := range snapshot[0].Logs {
		if strings.Contains(entry.Text, "super-secret") {
			t.Fatalf("plaintext password leaked into logs: %#v", entry)
		}
	}
	if err := service.Disconnect(saved.ID); err != nil {
		t.Fatal(err)
	}
	if connector.client.disconnected != 1 {
		t.Fatalf("disconnect calls = %d", connector.client.disconnected)
	}
	if got := service.Snapshot()[0].Status.State; got != "disconnected" {
		t.Fatalf("state after disconnect = %q", got)
	}
}

func TestSSHConnectionsHandlesConnectFailureAndDelete(t *testing.T) {
	repo := &memorySSHRepo{}
	connector := &fakeSSHConnector{connectErr: errors.New("host key verification failed")}
	service := NewSSHConnections(repo, connector)
	saved, err := service.SaveProfile(sshTestProfile("prod"))
	if err != nil {
		t.Fatal(err)
	}
	info, err := service.Connect(context.Background(), saved.ID, SSHSecrets{})
	if err == nil || info.State != string(sshconnection.StateFailed) || !strings.Contains(info.Error, "host key") {
		t.Fatalf("connect error info=%#v err=%v", info, err)
	}
	if _, err := service.OpenACPStream(context.Background(), saved.ID); err == nil {
		t.Fatal("OpenACPStream should fail while disconnected")
	}
	if err := service.DeleteProfile(saved.ID); err != nil {
		t.Fatal(err)
	}
	if len(repo.saved) != 0 || len(service.Profiles()) != 0 {
		t.Fatalf("profile not deleted: repo=%#v profiles=%#v", repo.saved, service.Profiles())
	}
}

type blockingSSHConnector struct {
	started chan struct{}
	release chan struct{}
	client  *fakeSSHRemoteClient
}

func (c *blockingSSHConnector) Test(context.Context, sshconnection.Profile, SSHSecrets) (sshconnection.ConnectionStatus, []sshconnection.LogEntry, error) {
	return sshconnection.ConnectionStatus{}, nil, nil
}

func (c *blockingSSHConnector) Connect(context.Context, sshconnection.Profile, SSHSecrets, func(sshconnection.LogEntry)) (SSHRemoteClient, error) {
	close(c.started)
	<-c.release
	return c.client, nil
}

func TestSSHConnectionsDeleteFailureKeepsLiveClientAndDisconnectIsIdempotent(t *testing.T) {
	repo := &memorySSHRepo{}
	client := &fakeSSHRemoteClient{}
	connector := &fakeSSHConnector{client: client}
	service := NewSSHConnections(repo, connector)
	notifications := 0
	service.SetOnChange(func() { notifications++ })
	saved, err := service.SaveProfile(sshTestProfile("keep"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Connect(context.Background(), saved.ID, SSHSecrets{Password: "pw"}); err != nil {
		t.Fatal(err)
	}
	repo.err = errors.New("disk full")
	if err := service.DeleteProfile(saved.ID); err == nil {
		t.Fatal("expected delete save error")
	}
	if client.disconnected != 0 {
		t.Fatalf("failed DeleteProfile disconnected live client %d times", client.disconnected)
	}
	if _, err := service.OpenACPStream(context.Background(), saved.ID); err != nil {
		t.Fatalf("live client should remain connected after failed delete: %v", err)
	}

	if err := service.Disconnect(saved.ID); err != nil {
		t.Fatal(err)
	}
	afterFirst := notifications
	if err := service.Disconnect(saved.ID); err != nil {
		t.Fatal(err)
	}
	if notifications != afterFirst {
		t.Fatalf("second Disconnect notified redundantly: before=%d after=%d", afterFirst, notifications)
	}
}

func TestSSHConnectionsConnectRacingWithDisconnectClosesLateClient(t *testing.T) {
	repo := &memorySSHRepo{}
	client := &fakeSSHRemoteClient{}
	connector := &blockingSSHConnector{
		started: make(chan struct{}),
		release: make(chan struct{}),
		client:  client,
	}
	service := NewSSHConnections(repo, connector)
	saved, err := service.SaveProfile(sshTestProfile("race"))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := service.Connect(context.Background(), saved.ID, SSHSecrets{})
		done <- err
	}()
	<-connector.started
	if err := service.Disconnect(saved.ID); err != nil {
		t.Fatal(err)
	}
	close(connector.release)
	if err := <-done; err == nil {
		t.Fatal("expected canceled/deleted error for stale Connect")
	}
	if client.disconnected != 1 {
		t.Fatalf("stale client disconnected = %d, want 1", client.disconnected)
	}
	if _, err := service.OpenACPStream(context.Background(), saved.ID); err == nil {
		t.Fatal("stale client must not be stored")
	}
}

func TestSSHConnectionsRedactsErrorBeforeTruncation(t *testing.T) {
	secret := "super-long-secret-value-1234567890"
	longErr := errors.New(strings.Repeat("a", 290) + " " + secret + " tail")
	compacted := compactSSHError(longErr, SSHSecrets{Password: secret})
	if strings.Contains(compacted, "super-long") {
		t.Fatalf("secret prefix leaked after truncation: %q", compacted)
	}
}

func TestSSHConnectionsRejectsDuplicateInFlightConnectAndSaveDisconnectsOnTransportChange(t *testing.T) {
	repo := &memorySSHRepo{}
	client := &fakeSSHRemoteClient{}
	connector := &blockingSSHConnector{
		started: make(chan struct{}),
		release: make(chan struct{}),
		client:  client,
	}
	service := NewSSHConnections(repo, connector)
	saved, err := service.SaveProfile(sshTestProfile("dup"))
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := service.Connect(context.Background(), saved.ID, SSHSecrets{})
		done <- err
	}()
	<-connector.started
	if _, err := service.Connect(context.Background(), saved.ID, SSHSecrets{}); err == nil || !strings.Contains(err.Error(), "already in progress") {
		t.Fatalf("expected already-in-progress error, got %v", err)
	}
	close(connector.release)
	if err := <-done; err != nil {
		t.Fatalf("primary connect failed: %v", err)
	}
	// Display-only rename keeps the live client connected.
	renamed := saved
	renamed.Name = "Renamed"
	if _, err := service.SaveProfile(renamed); err != nil {
		t.Fatal(err)
	}
	if client.disconnected != 0 {
		t.Fatalf("rename disconnected live client %d times", client.disconnected)
	}
	// Transport change disconnects stale live client.
	retargeted := renamed
	retargeted.Host = "other.example.com"
	if _, err := service.SaveProfile(retargeted); err != nil {
		t.Fatal(err)
	}
	if client.disconnected != 1 {
		t.Fatalf("transport change disconnected = %d, want 1", client.disconnected)
	}
}

func TestSSHConnectionsHandlesAsyncClientDrop(t *testing.T) {
	repo := &memorySSHRepo{}
	client := &droppingSSHRemoteClient{}
	connector := &fakeSSHConnector{client: &client.fakeSSHRemoteClient}
	// Use a dedicated connector returning the dropping notifier client.
	service := NewSSHConnections(repo, notifierSSHConnector{client: client})
	saved, err := service.SaveProfile(sshTestProfile("drop"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Connect(context.Background(), saved.ID, SSHSecrets{}); err != nil {
		t.Fatal(err)
	}
	_ = connector
	if client.onDrop == nil {
		t.Fatal("service did not register SetOnDisconnect callback")
	}
	client.onDrop(errors.New("keepalive timeout"))
	snap := service.Snapshot()
	if snap[0].Status.State != "failed" || !strings.Contains(snap[0].Status.Error, "keepalive timeout") {
		t.Fatalf("snapshot after drop = %#v", snap[0].Status)
	}
	if _, err := service.OpenACPStream(context.Background(), saved.ID); err == nil {
		t.Fatal("dropped client must not be reused")
	}
}

type droppingSSHRemoteClient struct {
	fakeSSHRemoteClient
	onDrop func(error)
}

func (c *droppingSSHRemoteClient) SetOnDisconnect(fn func(error)) {
	c.onDrop = fn
}

type notifierSSHConnector struct {
	client *droppingSSHRemoteClient
}

func (c notifierSSHConnector) Test(context.Context, sshconnection.Profile, SSHSecrets) (sshconnection.ConnectionStatus, []sshconnection.LogEntry, error) {
	return sshconnection.ConnectionStatus{State: sshconnection.StateConnected}, nil, nil
}

func (c notifierSSHConnector) Connect(context.Context, sshconnection.Profile, SSHSecrets, func(sshconnection.LogEntry)) (SSHRemoteClient, error) {
	return c.client, nil
}
