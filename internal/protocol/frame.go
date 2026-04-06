package protocol

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

var (
	ErrFrameTooLarge      = errors.New("frame_length exceeds MAX_FRAME_LENGTH")
	ErrInvalidVersion     = errors.New("protocol version mismatch")
	ErrNonZeroReserved    = errors.New("reserved bytes must be zero")
	ErrNonZeroFlags       = errors.New("flags must be zero in v1")
	ErrCRCMismatch        = errors.New("CRC32 mismatch")
	ErrInvalidPayload     = errors.New("malformed JSON payload")
	ErrControlFrameNonZeroID = errors.New("control frame must use request_id=0")
	ErrCallFrameZeroID    = errors.New("CALL/CALL_RESULT must use non-zero request_id")
)

// EncodeFrame serializes a Frame into the wire format:
//
//	[4: frame_length][1: version][3: reserved][4: request_id][2: msg_type][2: flags][N: payload][4: crc32]
func EncodeFrame(f *Frame) ([]byte, error) {
	payload := f.Payload
	if payload == nil {
		payload = []byte{}
	}

	frameLength := uint32(FrameHeaderSize + len(payload) + 4) // header + payload + crc
	if frameLength > MaxFrameLength {
		return nil, ErrFrameTooLarge
	}

	buf := make([]byte, 0, 4+frameLength)

	// frame_length (4 bytes, big-endian)
	lenBuf := [4]byte{}
	binary.BigEndian.PutUint32(lenBuf[:], frameLength)
	buf = append(buf, lenBuf[:]...)

	// version (1 byte)
	buf = append(buf, f.ProtocolVersion)

	// reserved (3 bytes, must be zero)
	buf = append(buf, 0, 0, 0)

	// request_id (4 bytes, big-endian)
	var ridBuf [4]byte
	binary.BigEndian.PutUint32(ridBuf[:], f.RequestID)
	buf = append(buf, ridBuf[:]...)

	// message_type (2 bytes, big-endian)
	var mtBuf [2]byte
	binary.BigEndian.PutUint16(mtBuf[:], f.MessageType)
	buf = append(buf, mtBuf[:]...)

	// flags (2 bytes, big-endian)
	var flBuf [2]byte
	binary.BigEndian.PutUint16(flBuf[:], f.Flags)
	buf = append(buf, flBuf[:]...)

	// payload
	buf = append(buf, payload...)

	// CRC32 over everything from version to payload (after frame_length, before crc)
	crc := ComputeCRC(f.ProtocolVersion, f.RequestID, f.MessageType, f.Flags, payload)
	var crcBuf [4]byte
	binary.BigEndian.PutUint32(crcBuf[:], crc)
	buf = append(buf, crcBuf[:]...)

	return buf, nil
}

// DecodeFrame reads one frame from the reader.
// Returns the decoded Frame or an error for any protocol violation.
func DecodeFrame(r io.Reader) (*Frame, error) {
	// 1. Read frame_length (4 bytes)
	var lenBuf [4]byte
	if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
		return nil, fmt.Errorf("reading frame_length: %w", err)
	}
	frameLength := binary.BigEndian.Uint32(lenBuf[:])

	// 2. Check max size
	if frameLength > MaxFrameLength {
		return nil, ErrFrameTooLarge
	}

	// 3. Read remaining frame bytes
	rest := make([]byte, frameLength)
	if _, err := io.ReadFull(r, rest); err != nil {
		return nil, fmt.Errorf("reading frame body: %w", err)
	}

	// Minimum frame: header(12) + crc(4) = 16 bytes
	if frameLength < 16 {
		return nil, fmt.Errorf("frame too short: %d bytes", frameLength)
	}

	// Parse header fields from rest
	// rest layout: version(1) + reserved(3) + requestID(4) + msgType(2) + flags(2) + payload(N) + crc(4)
	version := rest[0]
	reserved := rest[1:4]
	requestID := binary.BigEndian.Uint32(rest[4:8])
	msgType := binary.BigEndian.Uint16(rest[8:10])
	flags := binary.BigEndian.Uint16(rest[10:12])

	payloadEnd := frameLength - 4 // exclude CRC
	payload := rest[12:payloadEnd]

	// Received CRC
	receivedCRC := binary.BigEndian.Uint32(rest[payloadEnd:])

	// 4. Validate protocol version
	if version != ProtocolVersion {
		return nil, ErrInvalidVersion
	}

	// 5. Validate reserved == 0
	if !allZero(reserved) {
		return nil, ErrNonZeroReserved
	}

	// 6. Validate flags == 0 for v1
	if flags != 0 {
		return nil, ErrNonZeroFlags
	}

	// 7. Validate CRC32
	expectedCRC := ComputeCRC(version, requestID, msgType, flags, payload)
	if receivedCRC != expectedCRC {
		return nil, ErrCRCMismatch
	}

	// 8. Validate JSON payload (must be valid JSON object or array)
	if len(payload) > 0 {
		if !json.Valid(payload) {
			return nil, ErrInvalidPayload
		}
	}

	frame := &Frame{
		ProtocolVersion: version,
		RequestID:       requestID,
		MessageType:     msgType,
		Flags:           flags,
		Payload:         payload,
	}

	return frame, nil
}

// ValidateRequestID checks request_id rules per spec:
//   - Control frames (HEARTBEAT, HEARTBEAT_ACK, CLOSE, HANDSHAKE, HANDSHAKE_ACK, ERROR) must use request_id=0
//   - CALL and CALL_RESULT must use request_id != 0
func ValidateRequestID(f *Frame) error {
	if ControlFrameTypes[f.MessageType] {
		if f.RequestID != 0 {
			return ErrControlFrameNonZeroID
		}
	}
	if f.MessageType == MsgCall || f.MessageType == MsgCallResult {
		if f.RequestID == 0 {
			return ErrCallFrameZeroID
		}
	}
	return nil
}

// NewFrame creates a frame with the current protocol version and zero flags.
func NewFrame(msgType uint16, requestID uint32, payload []byte) *Frame {
	if payload == nil {
		payload = []byte{}
	}
	return &Frame{
		ProtocolVersion: ProtocolVersion,
		RequestID:       requestID,
		MessageType:     msgType,
		Flags:           0,
		Payload:         payload,
	}
}

// NewControlFrame creates a control frame with request_id=0.
func NewControlFrame(msgType uint16, payload []byte) *Frame {
	return NewFrame(msgType, 0, payload)
}

// allZero checks if all bytes in the slice are zero.
func allZero(b []byte) bool {
	for _, v := range b {
		if v != 0 {
			return false
		}
	}
	return true
}

// RoundTrip encodes a frame and decodes it back, verifying consistency.
func RoundTrip(f *Frame) (*Frame, error) {
	encoded, err := EncodeFrame(f)
	if err != nil {
		return nil, fmt.Errorf("encode: %w", err)
	}
	decoded, err := DecodeFrame(bytes.NewReader(encoded))
	if err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	return decoded, nil
}
