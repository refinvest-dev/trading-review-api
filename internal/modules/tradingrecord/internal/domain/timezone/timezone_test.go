package timezone

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestTimezoneIndexIsPinnedAndHasNoEnvironmentFallback(t *testing.T) {
	digest := sha256.Sum256([]byte(ianaNames))
	if hex.EncodeToString(digest[:]) != "f19bc5fd1c91d82ab3385221111534039d5d703397f9a71e5c20678720992738" ||
		len(strings.Fields(ianaNames)) != 598 {
		t.Fatal("timezone name index changed without review")
	}

	for _, name := range []string{"UTC", "Asia/Seoul", "America/New_York", "Etc/UTC"} {
		if !Valid(name) {
			t.Fatal("valid named zone rejected")
		}
	}

	for _, name := range []string{"", "Local", "UTC+09:00", "Asia/Seoul\nUTC", "../Asia/Seoul", "Not/AZone"} {
		if Valid(name) {
			t.Fatal("non-catalog zone accepted")
		}
	}

	t.Setenv("ZONEINFO", "private-nonexistent-source")
	if !Valid("Asia/Seoul") {
		t.Fatal("domain timezone validation performed runtime I/O")
	}
}
