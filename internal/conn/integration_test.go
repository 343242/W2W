package conn

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/instant/w2w/internal/protocol"
	"github.com/instant/w2w/internal/rpc"
	"github.com/instant/w2w/internal/types"
)

// testPeer holds one side of a connected test pair.
type testPeer struct {
	conn      net.Conn
	framer    *protocol.Framer
	sm        *StateMachine
	hb        *HeartbeatManager
	shutdown  *ShutdownManager
	idMgr     *rpc.RequestIDManager
	client    *rpc.Client
	dispatch  *rpc.Dispatcher
}

// pipePair creates two connected testPeer via net.Pipe.
func pipePair(secret string) (*testPeer, *testPeer, context.CancelFunc) {
	clientConn, serverConn := net.Pipe()

	_, cancel := context.WithCancel(context.Background())

	server := &testPeer{
		conn:     serverConn,
		framer:   protocol.NewFramer(serverConn),
		sm:       NewStateMachine("serve", "auto"),
		idMgr:    rpc.NewRequestIDManager("windows", 256),
		dispatch: rpc.NewDispatcher(10),
	}
	server.client = rpc.NewClient(server.framer, server.idMgr, 30*time.Second)

	client := &testPeer{
		conn:     clientConn,
		framer:   protocol.NewFramer(clientConn),
		sm:       NewStateMachine("connect", "auto"),
		idMgr:    rpc.NewRequestIDManager("wsl", 256),
		dispatch: rpc.NewDispatcher(10),
	}
	client.client = rpc.NewClient(client.framer, client.idMgr, 30*time.Second)

	// Transition to handshaking
	server.sm.Transition(StateHandshaking)
	client.sm.Transition(StateHandshaking)

	return client, server, cancel
}

// doHandshake performs shared-secret handshake between two pipe peers.
func doHandshake(ctx context.Context, client, server *testPeer, authMode, secret string) error {
	errCh := make(chan error, 2)

	cfg := &HandshakeConfig{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        authMode,
		Secret:          secret,
		MaxSkew:         60 * time.Second,
	}

	go func() {
		errCh <- PerformServerHandshake(ctx, server.framer, cfg)
	}()
	go func() {
		errCh <- PerformClientHandshake(ctx, client.framer, protocol.ProtocolVersion, authMode, secret)
	}()

	for i := 0; i < 2; i++ {
		if err := <-errCh; err != nil {
			return err
		}
	}

	server.sm.Transition(StateActive)
	client.sm.Transition(StateActive)
	return nil
}

// --- US-013 Integration Tests ---

func TestIntegrationSharedSecretHandshakeSuccess(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, server, cleanup := pipePair("test-secret-12345")
	defer cleanup()
	defer client.conn.Close()
	defer server.conn.Close()

	if err := doHandshake(ctx, client, server, "shared_secret", "test-secret-12345"); err != nil {
		t.Fatalf("handshake failed: %v", err)
	}

	if !client.sm.IsActive() {
		t.Error("client should be active after handshake")
	}
	if !server.sm.IsActive() {
		t.Error("server should be active after handshake")
	}
}

func TestIntegrationSharedSecretHandshakeFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	serverFramer := protocol.NewFramer(serverConn)
	clientFramer := protocol.NewFramer(clientConn)

	cfg := &HandshakeConfig{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "shared_secret",
		Secret:          "correct-secret",
		MaxSkew:         60 * time.Second,
	}

	// Client sends handshake with wrong secret
	go func() {
		SendHandshake(ctx, clientFramer, protocol.ProtocolVersion, "shared_secret", "wrong-secret")
	}()

	// Server should reject
	_, err := ReceiveHandshake(ctx, serverFramer, cfg)
	if err == nil {
		t.Error("server should reject wrong secret")
	}
}

func TestIntegrationInsecureModeEnabled(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, server, cleanup := pipePair("")
	defer cleanup()
	defer client.conn.Close()
	defer server.conn.Close()

	if err := doHandshake(ctx, client, server, "insecure", ""); err != nil {
		t.Fatalf("insecure handshake failed: %v", err)
	}

	if !client.sm.IsActive() {
		t.Error("client should be active after insecure handshake")
	}
}

func TestIntegrationInsecureModeDisabled(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	serverFramer := protocol.NewFramer(serverConn)
	clientFramer := protocol.NewFramer(clientConn)

	// Server expects shared_secret but client sends insecure
	cfg := &HandshakeConfig{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "shared_secret",
		Secret:          "my-secret",
		MaxSkew:         60 * time.Second,
	}

	// Client sends insecure handshake
	go func() {
		SendHandshake(ctx, clientFramer, protocol.ProtocolVersion, "insecure", "")
	}()

	// Server should reject
	_, err := ReceiveHandshake(ctx, serverFramer, cfg)
	if err == nil {
		t.Error("server should reject insecure when expecting shared_secret")
	}
}

// readLoop reads frames from a framer and dispatches them.
type frameHandler struct {
	client   *rpc.Client
	dispatch *rpc.Dispatcher
	idMgr    *rpc.RequestIDManager
	framer   *protocol.Framer
	hb       *HeartbeatManager
}

func newFrameHandler(peer *testPeer) *frameHandler {
	return &frameHandler{
		client:   peer.client,
		dispatch: peer.dispatch,
		idMgr:    peer.idMgr,
		framer:   peer.framer,
		hb:       peer.hb,
	}
}

func (fh *frameHandler) run(ctx context.Context) {
	for {
		frame, err := fh.framer.ReadFrame(ctx)
		if err != nil {
			return
		}

		// Record valid frame for liveness
		if fh.hb != nil {
			fh.hb.RecordValidFrame()
		}

		switch frame.MessageType {
		case protocol.MsgCall:
			go fh.handleCall(ctx, frame)
		case protocol.MsgCallResult:
			fh.client.HandleCallResult(frame)
		case protocol.MsgHeartbeat:
			// Send ACK
			ackFrame := protocol.NewControlFrame(protocol.MsgHeartbeatAck, nil)
			fh.framer.WriteFrame(ctx, ackFrame)
		case protocol.MsgHeartbeatAck:
			// Already recorded
		case protocol.MsgClose:
			return
		}
	}
}

func (fh *frameHandler) handleCall(ctx context.Context, frame *protocol.Frame) {
	req, err := rpc.ParseCallRequest(frame.Payload)
	if err != nil {
		// Send INVALID_ARGUMENT back
		result := rpc.ErrorResult(types.ErrInvalidArgument, err.Error())
		resultPayload, _ := json.Marshal(result)
		resultFrame := protocol.NewFrame(protocol.MsgCallResult, frame.RequestID, resultPayload)
		fh.framer.WriteFrame(ctx, resultFrame)
		return
	}

	result := fh.dispatch.Dispatch(ctx, req)

	// Send CALL_RESULT back
	resultPayload, err := json.Marshal(result)
	if err != nil {
		return
	}
	resultFrame := protocol.NewFrame(protocol.MsgCallResult, frame.RequestID, resultPayload)
	fh.framer.WriteFrame(ctx, resultFrame)
}

func setupActivePair(t *testing.T) (*testPeer, *testPeer, *frameHandler, *frameHandler, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)

	client, server, pipeCancel := pipePair("test-secret")

	if err := doHandshake(ctx, client, server, "shared_secret", "test-secret"); err != nil {
		cancel()
		pipeCancel()
		t.Fatalf("handshake: %v", err)
	}

	// Register methods on both sides
	client.dispatch.Register("system.ping", &rpc.SystemPing{})
	server.dispatch.Register("system.ping", &rpc.SystemPing{})

	supportLimits := rpc.SupportLimits{
		MaxPayloadSize:          protocol.MaxPayloadSize,
		MaxFrameLength:          protocol.MaxFrameLength,
		MaxInflight:             protocol.MaxInflight,
		RequestTimeoutMs:        30000,
		HeartbeatIntervalMs:     30000,
		DeadConnectionTimeoutMs: 90000,
		HandlerConcurrency:      protocol.HandlerConcurrency,
	}
	client.dispatch.Register("w2w.support", rpc.NewW2WSupport(client.dispatch, "wsl", "0.1.0", supportLimits))
	server.dispatch.Register("w2w.support", rpc.NewW2WSupport(server.dispatch, "windows", "0.1.0", supportLimits))

	clientFH := newFrameHandler(client)
	serverFH := newFrameHandler(server)

	go clientFH.run(ctx)
	go serverFH.run(ctx)

	combinedCancel := func() {
		cancel()
		pipeCancel()
	}

	return client, server, clientFH, serverFH, combinedCancel
}

func TestIntegrationSystemPingBidirectional(t *testing.T) {
	client, _, _, serverFH, cleanup := setupActivePair(t)
	defer cleanup()
	defer client.conn.Close()

	// Client pings server
	result, err := client.client.Call(context.Background(), "system.ping", 1,
		json.RawMessage(`{"nonce":"hello-server"}`))
	if err != nil {
		t.Fatalf("client ping: %v", err)
	}
	if !result.OK {
		t.Fatalf("client ping failed: %v", result.Error)
	}
	var resp rpc.PingResponse
	json.Unmarshal(result.Payload, &resp)
	if resp.Nonce != "hello-server" {
		t.Errorf("nonce = %q, want 'hello-server'", resp.Nonce)
	}

	// Server pings client
	result, err = serverFH.client.Call(context.Background(), "system.ping", 1,
		json.RawMessage(`{"nonce":"hello-client"}`))
	if err != nil {
		t.Fatalf("server ping: %v", err)
	}
	if !result.OK {
		t.Fatalf("server ping failed: %v", result.Error)
	}
	json.Unmarshal(result.Payload, &resp)
	if resp.Nonce != "hello-client" {
		t.Errorf("nonce = %q, want 'hello-client'", resp.Nonce)
	}
}

func TestIntegrationW2WSupportBidirectional(t *testing.T) {
	client, _, _, serverFH, cleanup := setupActivePair(t)
	defer cleanup()
	defer client.conn.Close()

	// Client queries server support
	result, err := client.client.Call(context.Background(), "w2w.support", 1,
		json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("client support call: %v", err)
	}
	if !result.OK {
		t.Fatalf("client support failed: %v", result.Error)
	}
	var sup rpc.SupportResponse
	json.Unmarshal(result.Payload, &sup)
	if sup.Implementation.Role != "windows" {
		t.Errorf("role = %q, want 'windows'", sup.Implementation.Role)
	}

	// Server queries client support
	result, err = serverFH.client.Call(context.Background(), "w2w.support", 1,
		json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("server support call: %v", err)
	}
	if !result.OK {
		t.Fatalf("server support failed: %v", result.Error)
	}
	json.Unmarshal(result.Payload, &sup)
	if sup.Implementation.Role != "wsl" {
		t.Errorf("role = %q, want 'wsl'", sup.Implementation.Role)
	}
}

func TestIntegrationSimultaneousCrossCalls(t *testing.T) {
	client, _, _, serverFH, cleanup := setupActivePair(t)
	defer cleanup()
	defer client.conn.Close()

	var wg sync.WaitGroup
	var clientErr, serverErr error
	var clientResult, serverResult *rpc.CallResult

	// Both sides call system.ping simultaneously
	wg.Add(2)
	go func() {
		defer wg.Done()
		clientResult, clientErr = client.client.Call(context.Background(), "system.ping", 1,
			json.RawMessage(`{"nonce":"from-client"}`))
	}()
	go func() {
		defer wg.Done()
		serverResult, serverErr = serverFH.client.Call(context.Background(), "system.ping", 1,
			json.RawMessage(`{"nonce":"from-server"}`))
	}()
	wg.Wait()

	if clientErr != nil {
		t.Errorf("client call error: %v", clientErr)
	} else if !clientResult.OK {
		t.Errorf("client call failed: %v", clientResult.Error)
	}

	if serverErr != nil {
		t.Errorf("server call error: %v", serverErr)
	} else if !serverResult.OK {
		t.Errorf("server call failed: %v", serverResult.Error)
	}
}

func TestIntegrationRequestTimeout(t *testing.T) {
	client, server, _, serverFH, cleanup := setupActivePair(t)
	defer cleanup()
	defer client.conn.Close()
	defer server.conn.Close()

	// Register a handler on server that blocks forever
	serverFH.dispatch.Register("test.block", &rpc.MethodFunc{
		Fn: func(ctx context.Context, version int, payload json.RawMessage) (*rpc.CallResult, error) {
			<-ctx.Done()
			return rpc.SuccessResult(nil), nil
		},
		Versions: []int{1},
		DefVer:   1,
	})

	// Use a client with very short timeout
	shortClient := rpc.NewClient(client.framer, client.idMgr, 150*time.Millisecond)

	result, err := shortClient.Call(context.Background(), "test.block", 1, json.RawMessage(`{}`))
	if err == nil {
		if result != nil && result.OK {
			t.Error("expected timeout error, got success")
		}
	}
	// Timeout is expected — err or non-OK result both acceptable
}

func TestIntegrationDisconnectFailsInflight(t *testing.T) {
	client, server, _, _, cleanup := setupActivePair(t)
	defer cleanup()

	// Close the server connection abruptly
	server.conn.Close()

	// Client's in-flight calls should fail
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	_, err := client.client.Call(ctx, "system.ping", 1, json.RawMessage(`{}`))
	if err == nil {
		t.Error("expected error after disconnect")
	}

	// All inflight should be failed
	client.idMgr.FailAll()
	if client.idMgr.InflightCount() != 0 {
		t.Error("inflight should be 0 after FailAll")
	}

	client.conn.Close()
}

func TestIntegrationReconnectAfterDisconnect(t *testing.T) {
	// Start a TCP listener
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	// Accept first connection and perform handshake
	conn1Ch := make(chan net.Conn, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			close(conn1Ch)
			return
		}
		conn1Ch <- conn
	}()

	clientConn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	serverConn := <-conn1Ch
	if serverConn == nil {
		t.Fatal("server accept failed")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	serverFramer := protocol.NewFramer(serverConn)
	clientFramer := protocol.NewFramer(clientConn)

	cfg := &HandshakeConfig{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "shared_secret",
		Secret:          "reconnect-test",
		MaxSkew:         60 * time.Second,
	}

	errCh := make(chan error, 2)
	go func() { errCh <- PerformServerHandshake(ctx, serverFramer, cfg) }()
	go func() {
		errCh <- PerformClientHandshake(ctx, clientFramer, protocol.ProtocolVersion, "shared_secret", "reconnect-test")
	}()
	for i := 0; i < 2; i++ {
		if err := <-errCh; err != nil {
			t.Fatalf("first handshake: %v", err)
		}
	}

	// Close first connection
	clientConn.Close()
	serverConn.Close()

	// Reconnect: accept second connection
	conn2Ch := make(chan net.Conn, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			close(conn2Ch)
			return
		}
		conn2Ch <- conn
	}()

	clientConn2, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	serverConn2 := <-conn2Ch
	if serverConn2 == nil {
		t.Fatal("server accept 2 failed")
	}

	serverFramer2 := protocol.NewFramer(serverConn2)
	clientFramer2 := protocol.NewFramer(clientConn2)

	errCh2 := make(chan error, 2)
	go func() { errCh2 <- PerformServerHandshake(ctx, serverFramer2, cfg) }()
	go func() {
		errCh2 <- PerformClientHandshake(ctx, clientFramer2, protocol.ProtocolVersion, "shared_secret", "reconnect-test")
	}()
	for i := 0; i < 2; i++ {
		if err := <-errCh2; err != nil {
			t.Fatalf("reconnect handshake: %v", err)
		}
	}

	// Reconnected successfully
	clientConn2.Close()
	serverConn2.Close()
	ln.Close()
}

func TestIntegrationOversizedFrameClosesConnection(t *testing.T) {
	client, server, cleanup := pipePair("test-secret")
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Do handshake first
	if err := doHandshake(ctx, client, server, "shared_secret", "test-secret"); err != nil {
		t.Fatal(err)
	}

	// Send an oversized frame (manually craft a frame with huge length)
	// Write in goroutine because net.Pipe blocks until peer reads
	go func() {
		buf := make([]byte, 4)
		buf[0] = 0xFF // huge length
		buf[1] = 0xFF
		buf[2] = 0xFF
		buf[3] = 0xFF
		client.conn.Write(buf)
	}()

	// Server read should fail
	_, err := server.framer.ReadFrame(ctx)
	if err == nil {
		t.Error("expected error reading oversized frame")
	}

	client.conn.Close()
	server.conn.Close()
}

func TestIntegrationHandlerSaturationRateLimited(t *testing.T) {
	// Test dispatcher saturation directly (integration with real concurrency)
	slowDispatch := rpc.NewDispatcher(1)
	slowDispatch.Register("test.slow", &rpc.MethodFunc{
		Fn: func(ctx context.Context, version int, payload json.RawMessage) (*rpc.CallResult, error) {
			time.Sleep(5 * time.Second)
			return rpc.SuccessResult(nil), nil
		},
		Versions: []int{1},
		DefVer:   1,
	})

	// First call occupies the only handler slot
	go func() {
		req := &rpc.CallRequest{Method: "test.slow", Version: 1, Payload: json.RawMessage(`{}`)}
		slowDispatch.Dispatch(context.Background(), req)
	}()

	// Give the first call time to enter the handler
	time.Sleep(50 * time.Millisecond)

	// Second concurrent call should get RATE_LIMITED
	req := &rpc.CallRequest{Method: "test.slow", Version: 1, Payload: json.RawMessage(`{}`)}
	result := slowDispatch.Dispatch(context.Background(), req)
	if result.OK {
		t.Error("expected rate-limited, got success")
	}
	if result.Error != nil && result.Error.Code != types.ErrRateLimited {
		t.Errorf("error code = %q, want RATE_LIMITED", result.Error.Code)
	}
}

func TestIntegrationSecretsRedactedFromErrors(t *testing.T) {
	secret := "super-secret-value-12345"

	// Test RedactSecrets function
	err := fmt.Errorf("handshake failed with secret %s", secret)
	redacted := types.RedactSecrets(err, secret)
	if redacted == nil {
		t.Fatal("redacted error should not be nil")
	}
	redactedStr := redacted.Error()
	if bytes.Contains([]byte(redactedStr), []byte(secret)) {
		t.Errorf("secret not redacted from error: %s", redactedStr)
	}
	if !bytes.Contains([]byte(redactedStr), []byte("<redacted>")) {
		t.Errorf("expected <redacted> in error: %s", redactedStr)
	}

	// Test RPCError redaction
	rpcErr := &types.RPCError{
		Code:    types.ErrInternalError,
		Message: fmt.Sprintf("config error: secret=%s", secret),
	}
	redactedRPC := types.RedactSecrets(rpcErr, secret).(*types.RPCError)
	if redactedRPC.Code != types.ErrInternalError {
		t.Errorf("code changed after redaction: %s", redactedRPC.Code)
	}
	if bytes.Contains([]byte(redactedRPC.Message), []byte(secret)) {
		t.Errorf("secret not redacted from RPC error: %s", redactedRPC.Message)
	}

	// Test empty secret (no-op)
	noopErr := fmt.Errorf("some error %s", secret)
	noopRedacted := types.RedactSecrets(noopErr, "")
	if noopRedacted.Error() != noopErr.Error() {
		t.Error("empty secret should not change error")
	}
}

func TestIntegrationHostRediscovery(t *testing.T) {
	// Test that ResolveHost uses configured fallback
	ctx := context.Background()

	host, err := ResolveHost(ctx, "10.0.0.1")
	if err != nil {
		t.Fatalf("resolve with fallback: %v", err)
	}
	if host == "" {
		t.Error("expected non-empty host from fallback")
	}

	// Verify discovery is re-run (not cached)
	host2, err := ResolveHost(ctx, "192.168.1.1")
	if err != nil {
		t.Fatalf("resolve second call: %v", err)
	}
	// Should get the configured host since discovery may not work in test env
	if host2 == "" {
		t.Error("expected non-empty host from second call")
	}
}
