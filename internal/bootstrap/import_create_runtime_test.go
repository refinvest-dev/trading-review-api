package bootstrap

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestImportCreateRuntimeRequiresExactIndependentSettings(t *testing.T) {
	digest := strings.Repeat("ab", 32)
	valid := fmt.Sprintf(`{"producerArtifactSha256":%q,"readerArtifactSha256":%q,"computeArtifactSha256":%q,"replayProbeTimeout":"500ms"}`,
		digest, digest, digest)
	for _, test := range []struct {
		name, raw string
		valid     bool
	}{
		{"valid", valid, true},
		{"unknown", strings.Replace(valid, "readerArtifactSha256", "readArtifactSha256", 1), false},
		{"duplicate", strings.TrimSuffix(valid, "}") + `,"replayProbeTimeout":"500ms"}`, false},
		{"bad digest", strings.Replace(valid, digest, strings.ToUpper(digest), 1), false},
		{"null digest", strings.Replace(valid, `"`+digest+`"`, "null", 1), false},
		{"zero timeout", strings.Replace(valid, "500ms", "0s", 1), false},
		{"above request timeout", strings.Replace(valid, "500ms", "2s", 1), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			parsed, err := decodeImportCreateRuntime([]byte(test.raw), time.Second)
			if test.valid {
				if err != nil || parsed.builds.ComputeSHA256 != digest || parsed.replayProbeTimeout != 500*time.Millisecond {
					t.Fatal("valid Import settings rejected", err)
				}
			} else if err != errOwnerRuntime {
				t.Fatal("invalid Import settings accepted or leaked a cause", err)
			}
		})
	}
}
