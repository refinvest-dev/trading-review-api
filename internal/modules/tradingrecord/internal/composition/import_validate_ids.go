package composition

import (
	"time"

	service "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/application/importing"
	"github.com/refinvest-dev/trading-review-api/internal/platform/identity"
)

func systemClock() time.Time { return time.Now() }

// newValidationIDs draws three random version-4 UUIDs. They are discarded when the request replays.
func newValidationIDs() (service.ValidationIDs, error) {
	var ids [3]string
	for i := range ids {
		id, err := identity.RandomUUID()
		if err != nil {
			return service.ValidationIDs{}, err
		}
		ids[i] = id
	}

	return service.ValidationIDs{RunID: ids[0], DispatchID: ids[1], AttemptToken: ids[2]}, nil
}
