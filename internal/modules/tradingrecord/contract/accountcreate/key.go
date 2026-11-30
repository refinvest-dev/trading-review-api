package accountcreate

// ValidKey reports whether the opaque Account creation key has its wire form.
func ValidKey(key string) bool {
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
