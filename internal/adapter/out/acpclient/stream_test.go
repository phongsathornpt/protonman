package acpclient

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"sync"
	"testing"
	"time"
)

func TestStartStreamSupportsRequestsEventsAndClose(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer serverConn.Close()

	events := make(chan Event, 4)
	client, err := StartStream(context.Background(), clientConn, func(event Event) {
		events <- event
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	var mu sync.Mutex
	var received []map[string]any
	serverDone := make(chan error, 1)
	go func() {
		reader := bufio.NewReader(serverConn)
		line, err := reader.ReadBytes('\n')
		if err != nil {
			serverDone <- err
			return
		}
		var request map[string]any
		if err := json.Unmarshal(line, &request); err != nil {
			serverDone <- err
			return
		}
		mu.Lock()
		received = append(received, request)
		mu.Unlock()
		_, _ = serverConn.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"ok":true}}` + "\n"))
		_, _ = serverConn.Write([]byte(`{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"s1"}}` + "\n"))
		serverDone <- nil
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var result struct {
		OK bool `json:"ok"`
	}
	if err := client.Call(ctx, "ping", map[string]any{"value": 1}, &result); err != nil {
		t.Fatalf("Call over stream: %v", err)
	}
	if !result.OK {
		t.Fatalf("result = %#v", result)
	}
	if err := <-serverDone; err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if len(received) != 1 || received[0]["method"] != "ping" {
		t.Fatalf("received = %#v", received)
	}
	mu.Unlock()
	select {
	case event := <-events:
		if event.Method != "session/update" {
			t.Fatalf("event = %#v", event)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for event")
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-client.Done():
	case <-time.After(time.Second):
		t.Fatal("Done did not close after Close")
	}
}

func TestStartStreamRejectsNilStream(t *testing.T) {
	if _, err := StartStream(context.Background(), nil, nil); err == nil {
		t.Fatal("expected nil stream error")
	}
}
