package composition

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/importing"
)

func systemClock() time.Time { return time.Now() }

// newValidationIDs draws three random version-4 UUIDs. They are discarded when the request replays.
func newValidationIDs() (service.ValidationIDs, error) {
	var ids [3]string
	for i := range ids {
		id, err := randomUUID()
		if err != nil {
			return service.ValidationIDs{}, err
		}
		ids[i] = id
	}

	return service.ValidationIDs{RunID: ids[0], DispatchID: ids[1], AttemptToken: ids[2]}, nil
}

func randomUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80

	text := hex.EncodeToString(b[:])
	return text[0:8] + "-" + text[8:12] + "-" + text[12:16] + "-" + text[16:20] + "-" + text[20:], nil
}
