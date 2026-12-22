package application

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
)

// The field binding is specific to createTradingBook; it is not a reprocessing logical hash.
func fingerprint(cmd command.Command) string {
	hash := sha256.New()

	for _, part := range []string{
		cmd.AccountID,
		cmd.DisplayName,
		cmd.ProductFamily,
		cmd.PositionMode,
		cmd.SettlementAsset,
		cmd.ReviewTimezone,
	} {
		hash.Write([]byte(strconv.Itoa(len(part))))
		hash.Write([]byte{0})
		hash.Write([]byte(part))
	}

	return hex.EncodeToString(hash.Sum(nil))
}

func validFingerprint(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}

	for _, ch := range []byte(value) {
		if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'f') {
			return false
		}
	}

	return true
}

func validKey(value string) bool {
	return idempotency.ValidKey(value)
}

func parseID(value string) (int64, error) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != value {
		return 0, command.ErrInvalidArgument
	}

	return id, nil
}
