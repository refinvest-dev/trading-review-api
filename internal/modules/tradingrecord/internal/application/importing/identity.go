package importing

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"unicode/utf8"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/timezone"
)

func validate(cmd command.Command) (account.OwnerID, book.ID, error) {
	owner, err := parseID(cmd.OwnerID)
	if err != nil {
		return 0, 0, err
	}

	parent, err := parseID(cmd.BookID)
	if err != nil {
		return 0, 0, err
	}

	if !validKey(cmd.Key) ||
		cmd.DeclaredPositionMode != "ONE_WAY" ||
		(cmd.DataPolicyVersion != nil &&
			(!utf8.ValidString(*cmd.DataPolicyVersion) ||
				utf8.RuneCountInString(*cmd.DataPolicyVersion) < 1 ||
				utf8.RuneCountInString(*cmd.DataPolicyVersion) > 200)) ||
		(cmd.ClientRequestReference != nil &&
			(!utf8.ValidString(*cmd.ClientRequestReference) ||
				utf8.RuneCountInString(*cmd.ClientRequestReference) > 100)) {
		return 0, 0, command.ErrInvalidArgument
	}
	if !timezone.Valid(cmd.SourceTimezone) {
		return 0, 0, command.ErrInvalidSourceTimezone
	}
	if !timezone.Valid(cmd.ReviewTimezone) {
		return 0, 0, command.ErrInvalidReviewTimezone
	}

	return account.OwnerID(owner), book.ID(parent), nil
}

func parseID(value string) (int64, error) {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != value {
		return 0, command.ErrInvalidArgument
	}

	return id, nil
}

func validKey(value string) bool {
	if len(value) < 1 || len(value) > 128 {
		return false
	}

	for _, b := range []byte(value) {
		if (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') {
			continue
		}
		if b != '.' && b != '_' && b != '~' && b != '-' {
			return false
		}
	}

	return true
}

func fingerprint(cmd command.Command, policy string) string {
	reference := ""
	if cmd.ClientRequestReference != nil {
		reference = *cmd.ClientRequestReference
	}

	return framedFingerprint(cmd.BookID, cmd.SourceTimezone, cmd.ReviewTimezone, cmd.DeclaredPositionMode, policy, reference)
}

func framedFingerprint(parts ...string) string {
	h := sha256.New()

	for _, part := range parts {
		_, _ = h.Write([]byte(strconv.Itoa(len(part))))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(part))
	}

	return hex.EncodeToString(h.Sum(nil))
}

func copyString(value *string) *string {
	if value == nil {
		return nil
	}

	copy := *value
	return &copy
}
