package importpins

import (
	"context"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/versionset"
)

// Selection must originate from trusted approval, not a caller-supplied expectation.
// VersionsJSON remains byte-for-byte metadata; shape validation does not establish registry approval.
type Selection struct {
	Policy       importing.Policy
	Versions     versionset.Versions
	VersionsJSON string
}

type Select func(context.Context, *string) (Selection, error)

// Prepare supplies a trusted, owned Native selection outside the business Tx.
type Prepare func(context.Context, *string) (PreparedSelection, error)
