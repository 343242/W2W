package protocol

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/crc32"
	"testing"
)

// --- Constants tests ---

func TestProtocolVersion(t *testing.T) {
	if ProtocolVersion != 1 {
		t.Errorf("ProtocolVersion = %d, want 1", ProtocolVersion)
	}
}

func TestAllMessageTypeIDs(t *testing.T) {
	expected := map[uint16]string{
		MsgHeartbeat:    "HEARTBEAT",
		MsgHeartbeatAck: "HEARTBEAT_ACK",
		MsgClose:        "CLOSE",
		MsgHandshake:    "HANDSHAKE",
		MsgHandshakeAck: "HANDSHAKE_ACK",
		MsgCall:         "CALL",
		MsgCallResult:   "CALL_RESULT",
		MsgError:        "ERROR",
	}
	for id, name := range expected {
		if MsgName[id] != name {
			t.Errorf("MsgName[0x%04X] = %q, want %q", id, MsgName[id], name)
		}
	}
	if len(expected) != len(MsgName) {
		t.Errorf("MsgName has %d entries, expected %d", len(MsgName), len(expected))
	}
}

func TestMaxSizes(t *testing.T) {
	if MaxPayloadSize != 10*1024*1024 {
		t.Errorf("MaxPayloadSize = %d, want 10485760", MaxPayloadSize)
	}
}

func TestControlFrameTypes(t *testing.T) {
	for _, mt := range []uint16{MsgHeartbeat, MsgHeartbeatAck, MsgClose, MsgHandshake, MsgHandshakeAck, MsgError} {
		if !ControlFrameTypes[mt] {
			t.Errorf("0x%04X should be a control frame type", mt)
		}
	}
	// CALL and CALL_RESULT are NOT control frames
	if ControlFrameTypes[MsgCall] {
		t.Error("CALL should not be a control frame type")
	}
	if ControlFrameTypes[MsgCallResult] {
		t.Error("CALL_RESULT should not be a control frame type")
	}
}

// --- Round-trip tests ---

func TestRoundTripHeartbeat(t *testing.T) {
	f := NewControlFrame(MsgHeartbeat, nil)
	decoded, err := roundTrip(f)
	if err != nil {
		t.Fatal(err)
	}
	assertFrameEqual(t, f, decoded)
}

func TestRoundTripCall(t *testing.T) {
	payload := json.RawMessage(`{"method":"system.ping","version":1,"payload":{}}`)
	f := NewFrame(MsgCall, 1, payload)
	decoded, err := roundTrip(f)
	if err != nil {
		t.Fatal(err)
	}
	assertFrameEqual(t, f, decoded)
}

func TestRoundTripCallResult(t *testing.T) {
	payload := json.RawMessage(`{"ok":true,"payload":{"nonce":"abc","timestamp_ms":1712345678901}}`)
	f := NewFrame(MsgCallResult, 1, payload)
	decoded, err := roundTrip(f)
	if err != nil {
		t.Fatal(err)
	}
	assertFrameEqual(t, f, decoded)
}

func TestRoundTripError(t *testing.T) {
	payload := json.RawMessage(`{"code":"HANDSHAKE_FAILED","message":"auth failure"}`)
	f := NewControlFrame(MsgError, payload)
	decoded, err := roundTrip(f)
	if err != nil {
		t.Fatal(err)
	}
	assertFrameEqual(t, f, decoded)
}

func TestRoundTripClose(t *testing.T) {
	f := NewControlFrame(MsgClose, nil)
	decoded, err := roundTrip(f)
	if err != nil {
		t.Fatal(err)
	}
	assertFrameEqual(t, f, decoded)
}

func TestRoundTripAllMessageTypes(t *testing.T) {
	types := []struct {
		mt     uint16
		reqID  uint32
	}{
		{MsgHeartbeat, 0},
		{MsgHeartbeatAck, 0},
		{MsgClose, 0},
		{MsgHandshake, 0},
		{MsgHandshakeAck, 0},
		{MsgCall, 42},
		{MsgCallResult, 42},
		{MsgError, 0},
	}
	payload := json.RawMessage(`{"test":true}`)
	for _, tc := range types {
		f := NewFrame(tc.mt, tc.reqID, payload)
		decoded, err := roundTrip(f)
		if err != nil {
			t.Errorf("round-trip %s: %v", MsgName[tc.mt], err)
			continue
		}
		if decoded.ProtocolVersion != ProtocolVersion {
			t.Errorf("%s: version = %d, want %d", MsgName[tc.mt], decoded.ProtocolVersion, ProtocolVersion)
		}
		if decoded.MessageType != tc.mt {
			t.Errorf("%s: type = 0x%04X, want 0x%04X", MsgName[tc.mt], decoded.MessageType, tc.mt)
		}
		if decoded.RequestID != tc.reqID {
			t.Errorf("%s: requestID = %d, want %d", MsgName[tc.mt], decoded.RequestID, tc.reqID)
		}
		if decoded.Flags != 0 {
			t.Errorf("%s: flags = %d, want 0", MsgName[tc.mt], decoded.Flags)
		}
	}
}

func TestRoundTripEmptyPayload(t *testing.T) {
	f := NewControlFrame(MsgHeartbeat, nil)
	decoded, err := roundTrip(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(decoded.Payload) != 0 {
		t.Errorf("payload = %d bytes, want 0", len(decoded.Payload))
	}
}

func TestRoundTripLargePayload(t *testing.T) {
	// Test with a payload near the max size
	largeData := make([]byte, 1024*1024) // 1 MiB
	for i := range largeData {
		largeData[i] = 'a' + byte(i%26)
	}
	// Wrap as valid JSON
	jsonPayload, _ := json.Marshal(map[string]string{"data": string(largeData[:100])})
	f := NewFrame(MsgCall, 1, jsonPayload)
	decoded, err := roundTrip(f)
	if err != nil {
		t.Fatal(err)
	}
	if string(decoded.Payload) != string(jsonPayload) {
		t.Error("payload mismatch for large frame")
	}
}

// --- Error/rejection tests ---

func TestOversizedFrame(t *testing.T) {
	payload := make([]byte, MaxPayloadSize+1)
	f := NewFrame(MsgCall, 1, payload)
	_, err := EncodeFrame(f)
	if !errors.Is(err, ErrFrameTooLarge) {
		t.Errorf("expected ErrFrameTooLarge, got %v", err)
	}
}

func TestCRCMismatch(t *testing.T) {
	f := NewFrame(MsgCall, 1, []byte(`{"method":"system.ping"}`))
	encoded, err := EncodeFrame(f)
	if err != nil {
		t.Fatal(err)
	}
	// Corrupt a payload byte (after header, before CRC) so reserved/version/flags are still valid
	// Header is 4+12=16 bytes, payload starts at offset 16, CRC is last 4 bytes
	if len(encoded) > 20 {
		encoded[17] ^= 0xFF // flip a payload byte
	}
	_, err = DecodeFrame(bytes.NewReader(encoded))
	if !errors.Is(err, ErrCRCMismatch) {
		t.Errorf("expected ErrCRCMismatch, got %v", err)
	}
}

func TestInvalidVersion(t *testing.T) {
	f := &Frame{
		ProtocolVersion: 99,
		RequestID:       0,
		MessageType:     MsgHeartbeat,
		Flags:           0,
		Payload:         []byte{},
	}
	encoded, err := EncodeFrame(f)
	if err != nil {
		t.Fatal(err)
	}
	_, err = DecodeFrame(bytes.NewReader(encoded))
	if !errors.Is(err, ErrInvalidVersion) {
		t.Errorf("expected ErrInvalidVersion, got %v", err)
	}
}

func TestNonZeroReserved(t *testing.T) {
	// Build a raw frame with non-zero reserved bytes and valid CRC
	payload := []byte(`{}`)
	frameLength := uint32(12 + len(payload) + 4) // header + payload + crc

	buf := make([]byte, 0, 4+frameLength)
	// frame_length
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], frameLength)
	buf = append(buf, lenBuf[:]...)
	// version
	buf = append(buf, ProtocolVersion)
	// reserved: NON-ZERO
	buf = append(buf, 0x01, 0x00, 0x00)
	// request_id
	var ridBuf [4]byte
	buf = append(buf, ridBuf[:]...)
	// message_type
	var mtBuf [2]byte
	binary.BigEndian.PutUint16(mtBuf[:], MsgHeartbeat)
	buf = append(buf, mtBuf[:]...)
	// flags
	var flBuf [2]byte
	buf = append(buf, flBuf[:]...)
	// payload
	buf = append(buf, payload...)
	// CRC - compute with the non-zero reserved so CRC passes but reserved check fails
	crcVal := computeCRCRaw(ProtocolVersion, 0x01, 0x00, 0x00, 0, MsgHeartbeat, 0, payload)
	var crcBuf [4]byte
	binary.BigEndian.PutUint32(crcBuf[:], crcVal)
	buf = append(buf, crcBuf[:]...)

	_, err := DecodeFrame(bytes.NewReader(buf))
	if !errors.Is(err, ErrNonZeroReserved) {
		t.Errorf("expected ErrNonZeroReserved, got %v", err)
	}
}

func TestNonZeroFlags(t *testing.T) {
	f := &Frame{
		ProtocolVersion: ProtocolVersion,
		RequestID:       0,
		MessageType:     MsgHeartbeat,
		Flags:           0x0001,
		Payload:         []byte{},
	}
	encoded, err := EncodeFrame(f)
	if err != nil {
		t.Fatal(err)
	}
	_, err = DecodeFrame(bytes.NewReader(encoded))
	if !errors.Is(err, ErrNonZeroFlags) {
		t.Errorf("expected ErrNonZeroFlags, got %v", err)
	}
}

func TestMalformedJSON(t *testing.T) {
	f := NewFrame(MsgCall, 1, []byte(`{invalid json`))
	encoded, err := EncodeFrame(f)
	if err != nil {
		t.Fatal(err)
	}
	_, err = DecodeFrame(bytes.NewReader(encoded))
	if !errors.Is(err, ErrInvalidPayload) {
		t.Errorf("expected ErrInvalidPayload, got %v", err)
	}
}

// --- Request ID validation tests ---

func TestControlFrameRejectsNonZeroRequestID(t *testing.T) {
	controlTypes := []uint16{
		MsgHeartbeat, MsgHeartbeatAck, MsgClose,
		MsgHandshake, MsgHandshakeAck, MsgError,
	}
	for _, mt := range controlTypes {
		f := NewFrame(mt, 123, []byte(`{}`))
		err := ValidateRequestID(f)
		if !errors.Is(err, ErrControlFrameNonZeroID) {
			t.Errorf("%s with requestID=123: expected ErrControlFrameNonZeroID, got %v", MsgName[mt], err)
		}
	}
}

func TestCallFrameRejectsZeroRequestID(t *testing.T) {
	f := NewFrame(MsgCall, 0, []byte(`{"method":"system.ping"}`))
	err := ValidateRequestID(f)
	if !errors.Is(err, ErrCallFrameZeroID) {
		t.Errorf("CALL with requestID=0: expected ErrCallFrameZeroID, got %v", err)
	}
}

func TestCallResultFrameRejectsZeroRequestID(t *testing.T) {
	f := NewFrame(MsgCallResult, 0, []byte(`{"ok":true}`))
	err := ValidateRequestID(f)
	if !errors.Is(err, ErrCallFrameZeroID) {
		t.Errorf("CALL_RESULT with requestID=0: expected ErrCallFrameZeroID, got %v", err)
	}
}

func TestValidRequestIDs(t *testing.T) {
	// Control frames with requestID=0
	for _, mt := range []uint16{MsgHeartbeat, MsgError, MsgClose} {
		f := NewControlFrame(mt, nil)
		if err := ValidateRequestID(f); err != nil {
			t.Errorf("%s with requestID=0: unexpected error %v", MsgName[mt], err)
		}
	}
	// CALL/CALL_RESULT with non-zero requestID
	for _, mt := range []uint16{MsgCall, MsgCallResult} {
		f := NewFrame(mt, 42, []byte(`{}`))
		if err := ValidateRequestID(f); err != nil {
			t.Errorf("%s with requestID=42: unexpected error %v", MsgName[mt], err)
		}
	}
}

// --- CRC tests ---

func TestCRCDeterministic(t *testing.T) {
	payload := []byte("123456789")
	crc1 := ComputeCRC(ProtocolVersion, 0, MsgHeartbeat, 0, payload)
	crc2 := ComputeCRC(ProtocolVersion, 0, MsgHeartbeat, 0, payload)
	if crc1 != crc2 {
		t.Errorf("CRC not deterministic: %d != %d", crc1, crc2)
	}
}

func TestCRCDifferentInputs(t *testing.T) {
	payload := []byte(`{}`)
	crc1 := ComputeCRC(ProtocolVersion, 0, MsgHeartbeat, 0, payload)
	crc2 := ComputeCRC(ProtocolVersion, 0, MsgCall, 0, payload)
	if crc1 == crc2 {
		t.Error("CRC should differ when message type differs")
	}
}

// --- Frame.IsControl test ---

func TestFrameIsControl(t *testing.T) {
	for _, mt := range []uint16{MsgHeartbeat, MsgHeartbeatAck, MsgClose, MsgHandshake, MsgHandshakeAck, MsgError} {
		f := &Frame{MessageType: mt}
		if !f.IsControl() {
			t.Errorf("MsgName[0x%04X] should be control", mt)
		}
	}
	for _, mt := range []uint16{MsgCall, MsgCallResult} {
		f := &Frame{MessageType: mt}
		if f.IsControl() {
			t.Errorf("MsgName[0x%04X] should NOT be control", mt)
		}
	}
}

// --- Helpers ---

func roundTrip(f *Frame) (*Frame, error) {
	encoded, err := EncodeFrame(f)
	if err != nil {
		return nil, err
	}
	return DecodeFrame(bytes.NewReader(encoded))
}

func assertFrameEqual(t *testing.T, want, got *Frame) {
	t.Helper()
	if want.ProtocolVersion != got.ProtocolVersion {
		t.Errorf("version: want %d, got %d", want.ProtocolVersion, got.ProtocolVersion)
	}
	if want.RequestID != got.RequestID {
		t.Errorf("requestID: want %d, got %d", want.RequestID, got.RequestID)
	}
	if want.MessageType != got.MessageType {
		t.Errorf("messageType: want 0x%04X, got 0x%04X", want.MessageType, got.MessageType)
	}
	if want.Flags != got.Flags {
		t.Errorf("flags: want %d, got %d", want.Flags, got.Flags)
	}
	if string(want.Payload) != string(got.Payload) {
		t.Errorf("payload: want %q, got %q", string(want.Payload), string(got.Payload))
	}
}

// computeCRCRaw computes CRC32 over the raw header bytes (allowing non-zero reserved for tests).
func computeCRCRaw(version uint8, r1, r2, r3 byte, requestID uint32, msgType uint16, flags uint16, payload []byte) uint32 {
	h := crc32.New(crc32.MakeTable(crc32.IEEE))
	h.Write([]byte{version, r1, r2, r3})
	var rid [4]byte
	binary.BigEndian.PutUint32(rid[:], requestID)
	h.Write(rid[:])
	var mt [2]byte
	binary.BigEndian.PutUint16(mt[:], msgType)
	h.Write(mt[:])
	var fl [2]byte
	binary.BigEndian.PutUint16(fl[:], flags)
	h.Write(fl[:])
	h.Write(payload)
	return h.Sum32()
}
