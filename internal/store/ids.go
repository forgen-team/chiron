package store

import (
	"crypto/rand"
	"fmt"
	"time"
)

// crockford is the ULID alphabet (Crockford base32, no I L O U).
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// NewID returns a ULID (id is ULID text): 48-bit millisecond time +
// 80 random bits, 26 characters, sortable by creation time.
func NewID(t time.Time) string {
	var b [16]byte
	ms := uint64(t.UnixMilli())
	for i := 5; i >= 0; i-- {
		b[i] = byte(ms)
		ms >>= 8
	}
	if _, err := rand.Read(b[6:]); err != nil {
		panic(fmt.Sprintf("crypto/rand: %v", err))
	}
	// 128 bits → 26 base32 digits (the first digit carries the top 3 bits).
	var out [26]byte
	var acc uint64
	bits := 0
	pos := 25
	for i := 15; i >= 0; i-- {
		acc |= uint64(b[i]) << bits
		bits += 8
		for bits >= 5 {
			out[pos] = crockford[acc&31]
			pos--
			acc >>= 5
			bits -= 5
		}
	}
	out[0] = crockford[acc&31]
	return string(out[:])
}

// formatTime renders t in the stored layout (UTC).
func formatTime(t time.Time) string { return t.UTC().Format(TimeLayout) }
