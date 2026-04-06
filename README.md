# W2W — Windows / WSL2 Bridge

A lightweight binary protocol bridge for direct TCP communication between Windows and WSL2, bypassing the networking quirks of Microsoft's mirrored networking mode.

## Why

WSL2 runs in a virtual machine with its own network stack. Reaching Windows services from WSL2 (or vice versa) often breaks due to NAT, firewall rules, or dynamic IPs. Microsoft's "mirrored" networking mode isn't always available or desirable. W2W solves this with a purpose-built bidirectional bridge that just works.

## Features

- **Binary wire protocol** — compact 20-byte frame overhead with CRC32 integrity checking
- **HMAC-SHA256 authentication** — shared-secret handshake with 60s clock-skew tolerance
- **Bidirectional RPC** — both sides can call methods on the peer simultaneously
- **Heartbeat & dead-connection detection** — automatic liveness monitoring
- **Graceful shutdown** — drain in-flight requests before closing
- **Automatic reconnection** — exponential backoff with configurable cap
- **Host discovery** — auto-detect the Windows host IP from within WSL2
- **Platform setup** — Windows firewall rules, auto-start shortcuts
- **Zero dependencies** — Go standard library only

## Wire Protocol

Each frame on the wire:

```
[4: frame_length][1: version][3: reserved][4: request_id][2: msg_type][2: flags][N: payload][4: crc32]
```

- Maximum payload: 10 MiB per frame
- CRC32 (IEEE) covers everything from `version` through `payload`
- All multi-byte fields are big-endian
- `request_id` is parity-based: WSL uses odd, Windows uses even — prevents collisions in bidirectional calls

### Message Types

| ID     | Name          | Description |
|--------|---------------|-------------|
| 0x0000 | HEARTBEAT     | Liveness probe |
| 0x0001 | HEARTBEAT_ACK | Heartbeat acknowledgement |
| 0x0002 | CLOSE         | Graceful shutdown |
| 0x0003 | HANDSHAKE     | Connection handshake |
| 0x0004 | HANDSHAKE_ACK | Handshake acceptance |
| 0x0010 | CALL          | RPC request |
| 0x0011 | CALL_RESULT   | RPC response |
| 0x0050 | ERROR         | Protocol-level error |

### Handshake

1. The **connect** side sends a `HANDSHAKE` frame with `{protocol_version, auth_mode, timestamp_ms, token}`
2. The **serve** side validates protocol version, auth mode, clock skew, and HMAC token
3. On success, the serve side replies with `HANDSHAKE_ACK`

For `shared_secret` auth, the token is `base64(HMAC-SHA256(secret, timestamp_ms))`.

## RPC

Methods follow a namespaced naming convention: `namespace.method` (e.g., `system.ping`, `w2w.support`).

### Built-in Methods

| Method | Version | Description |
|--------|---------|-------------|
| `system.ping` | 1 | Echo ping with nonce and server timestamp |
| `w2w.support` | 1 | Query peer capabilities, methods, and limits |

### RPC Error Codes

| Code | Meaning |
|------|---------|
| `NOT_SUPPORTED` | Method or version not found |
| `INVALID_ARGUMENT` | Bad request payload |
| `RATE_LIMITED` | Handler concurrency exhausted |
| `INTERNAL_ERROR` | Unhandled handler error |
| `UNAVAILABLE` | Service temporarily unavailable |
| `CONNECTION_CLOSED` | Connection was closed |

## Project Structure

```
cmd/w2w/            CLI entry point (serve, connect, setup-windows)
internal/
  config/           YAML config loading + CLI flag overrides
  conn/             Connection lifecycle, handshake, heartbeat, shutdown, host discovery
  protocol/         Binary frame encoding/decoding, CRC32, framer
  rpc/              RPC client, dispatcher, request ID manager, method handlers
  platform/         OS-specific code (Windows firewall, WSL IP detection)
  types/            Error types and redaction utilities
```

## Configuration

Default config path: `~/.w2w/config.yaml` (both platforms).

```yaml
host: ""                        # Target host (empty = auto-discover)
port: 9876                      # TCP port
mode: auto                      # auto (reconnect) or manual (exit on failure)
bind_mode: nat                  # nat (0.0.0.0) or loopback (127.0.0.1)
listen_host: ""                 # Override bind address
auth_mode: shared_secret        # shared_secret or insecure
secret: ""                      # HMAC shared secret (required for shared_secret)
heartbeat_interval: 30s         # Heartbeat send interval
dead_connection_timeout: 90s    # Time without frames before considering dead
request_timeout: 30s            # RPC call timeout
reconnect_base_delay: 2s        # Initial reconnect delay
reconnect_max_delay: 30s        # Maximum reconnect delay
max_inflight: 256               # Max concurrent in-flight RPC calls
handler_concurrency: 10         # Max concurrent RPC handler goroutines
allow_insecure: false           # Must be true for insecure auth mode
firewall_scope: auto            # auto, interface, or private-subnet
```

## Usage

### Windows (serve side)

```bash
# First-time setup: generate secret, create firewall rule, optional auto-start
w2w.exe setup-windows -port 9876 -scope interface -auto-start

# Start listening
w2w.exe serve -config ~/.w2w/config.yaml
```

### WSL2 (connect side)

```bash
# Connect to Windows host
w2w connect -port 9876 -mode auto
```

### CLI Flags

```
w2w [command] [flags]

Commands:
  serve            Start in serve mode (listen for connections)
  connect          Start in connect mode (dial to a peer)
  setup-windows    First-run Windows setup (firewall, secret, auto-start)

Flags:
  -version         Print version
  -help            Print help
  -config          Config file path
  -host            Target host (overrides config)
  -port            Target port (overrides config)
  -mode            Connection mode: auto or manual
  -foreground      Keep console visible (Windows)
  -debug-console   Enable debug output to console
```

## Building

```bash
# Build for current platform
go build ./cmd/w2w

# Cross-compile for Windows from Linux
GOOS=windows GOARCH=amd64 go build -o w2w.exe ./cmd/w2w
```

Requires Go 1.23+. No external dependencies.

## Testing

```bash
# Run all tests with race detector
go test -race ./...

# Run a specific package
go test -v ./internal/protocol/...
go test -v ./internal/conn/...
go test -v ./internal/rpc/...
```

The integration test suite (`internal/conn/integration_test.go`) exercises the full stack: handshake, bidirectional RPC, concurrent calls, timeout handling, reconnection, and error redaction — all using `net.Pipe` for deterministic in-process testing.

## Connection State Machine

```
listening ──→ handshaking ──→ active ──→ shutting_down ──→ closed
dialing   ──→ handshaking ──→ active ──→ shutting_down ──→ closed
```

- Only one active connection at a time (new connections are rejected while active)
- `auto` mode: reconnects with exponential backoff on disconnection
- `manual` mode: exits on failure

## License

Apache License 2.0
