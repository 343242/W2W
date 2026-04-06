package protocol

import "time"

// Wire protocol version
const ProtocolVersion uint8 = 1

// Frame size limits
const (
	MaxPayloadSize  uint32 = 10 * 1024 * 1024 // 10 MiB
	MaxFrameLength  uint32 = 16 + MaxPayloadSize
	MaxInflight     int    = 256
	HandlerConcurrency    = 10
)

// Timeouts and intervals
var (
	HeartbeatInterval     = 30 * time.Second
	DeadConnectionTimeout = 90 * time.Second
	RequestTimeout        = 30 * time.Second
	ReconnectBaseDelay    = 2 * time.Second
	ReconnectMaxDelay     = 30 * time.Second
	HandshakeMaxSkew      = 60 * time.Second
)

// Message type IDs
const (
 MsgHeartbeat    uint16 = 0x0000
 MsgHeartbeatAck uint16 = 0x0001
 MsgClose        uint16 = 0x0002
 MsgHandshake    uint16 = 0x0003
 MsgHandshakeAck uint16 = 0x0004
 MsgCall         uint16 = 0x0010
 MsgCallResult   uint16 = 0x0011
 MsgError        uint16 = 0x0050
)

// MsgName maps message type ID to human-readable name.
var MsgName = map[uint16]string{
	MsgHeartbeat:    "HEARTBEAT",
	MsgHeartbeatAck: "HEARTBEAT_ACK",
	MsgClose:        "CLOSE",
	MsgHandshake:    "HANDSHAKE",
	MsgHandshakeAck: "HANDSHAKE_ACK",
	MsgCall:         "CALL",
	MsgCallResult:   "CALL_RESULT",
	MsgError:        "ERROR",
}

// ControlFrameTypes are message types that must use request_id=0.
var ControlFrameTypes = map[uint16]bool{
	MsgHeartbeat:    true,
	MsgHeartbeatAck: true,
	MsgClose:        true,
	MsgHandshake:    true,
	MsgHandshakeAck: true,
	MsgError:        true,
}

// Frame header size: version(1) + reserved(3) + requestID(4) + msgType(2) + flags(2) = 12 bytes
// Plus frame_length prefix(4) and crc32 suffix(4) = 20 bytes total overhead
const (
	FrameHeaderSize = 12
	FrameOverhead   = 20 // 4(length) + 12(header) + 4(crc)
)

// Frame represents a decoded W2W wire frame.
type Frame struct {
	ProtocolVersion uint8
	RequestID       uint32
	MessageType     uint16
	Flags           uint16
	Payload         []byte
}

// IsControl returns true for message types that must use request_id=0.
func (f *Frame) IsControl() bool {
	return ControlFrameTypes[f.MessageType]
}
