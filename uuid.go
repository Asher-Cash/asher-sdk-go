package asher

import (
	"crypto/rand"
	"fmt"
	"time"
)

// newUUIDv4 generates a random RFC 4122 version 4 UUID string. It's used to
// auto-populate the Idempotency-Key header on mutating (POST) requests when
// the caller doesn't supply one explicitly.
func newUUIDv4() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand.Read does not fail on any platform Go supports; this
		// fallback exists only so the SDK never panics in the extremely
		// unlikely event it does.
		return fallbackUUID()
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // RFC 4122 variant
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// fallbackUUID produces a UUID-shaped (but not cryptographically random)
// identifier, used only if crypto/rand is unavailable.
func fallbackUUID() string {
	return fmt.Sprintf("00000000-0000-4000-8000-%012x", time.Now().UnixNano()&0xFFFFFFFFFFFF)
}
