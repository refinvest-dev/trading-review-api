package application

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
)

// fingerprint preserves Core's ordered UTF-8 byte-length/NUL/SHA-256 representation.
func fingerprint(venue, name string) string {
	hash := sha256.New()

	for _, part := range []string{venue, name} {
		hash.Write([]byte(strconv.Itoa(len(part))))
		hash.Write([]byte{0})
		hash.Write([]byte(part))
	}

	return hex.EncodeToString(hash.Sum(nil))
}
