package artifactdeletion

import "testing"

func TestRequestFingerprintKeepsStoredValues(t *testing.T) {
	for id, want := range map[int64]string{
		201:                 "516229177f79897ac9ccce26358f681087c6aff96ca4bfca8138c6535807bb7a",
		9223372036854775807: "8b6aff1da964a353afded5a949349ef35a30d64a31937d2421e18f4065f59ed4",
	} {
		if got := requestFingerprint(id); got != want {
			t.Fatalf("fingerprint of %d changed: %s", id, got)
		}
	}
}
