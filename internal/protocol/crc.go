package protocol

import (
	"hash/crc32"
)

var crcTable = crc32.MakeTable(crc32.IEEE)

// ComputeCRC calculates CRC32 over header + payload (everything after frame_length, before CRC field).
// Scope: version(1) + reserved(3) + requestID(4) + msgType(2) + flags(2) + payload(N)
func ComputeCRC(version uint8, requestID uint32, msgType uint16, flags uint16, payload []byte) uint32 {
	h := crc32.New(crcTable)
	// version (1 byte)
	h.Write([]byte{version})
	// reserved (3 bytes, always zero)
	h.Write([]byte{0, 0, 0})
	// request_id (4 bytes, big-endian)
	buf := make([]byte, 4)
	bePutUint32(buf, requestID)
	h.Write(buf)
	// message_type (2 bytes, big-endian)
	bePutUint16(buf[:2], msgType)
	h.Write(buf[:2])
	// flags (2 bytes, big-endian)
	bePutUint16(buf[:2], flags)
	h.Write(buf[:2])
	// payload
	h.Write(payload)
	return h.Sum32()
}

func bePutUint16(b []byte, v uint16) {
	b[0] = byte(v >> 8)
	b[1] = byte(v)
}

func bePutUint32(b []byte, v uint32) {
	b[0] = byte(v >> 24)
	b[1] = byte(v >> 16)
	b[2] = byte(v >> 8)
	b[3] = byte(v)
}
