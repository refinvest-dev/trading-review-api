package account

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

func validKey(key string) bool {
	if len(key) < 1 || len(key) > 128 {
		return false
	}

	for _, b := range []byte(key) {
		if !(b >= 'A' &&
			b <= 'Z' ||
			b >= 'a' &&
				b <= 'z' ||
			b >= '0' &&
				b <= '9' ||
			b == '.' ||
			b == '_' ||
			b == '~' ||
			b == '-') {
			return false
		}
	}

	return true
}
