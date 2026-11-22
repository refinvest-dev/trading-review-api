package importing

import (
	"context"
	"encoding/hex"
	"errors"
	"reflect"
	"strconv"
	"time"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/account"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/book"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/importing"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/timezone"
	pinport "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/importpins"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/port/outbound/persistence"
)

func replay(
	ctx context.Context,
	store persistence.ImportCreationStore,
	owner account.OwnerID,
	parent book.ID,
	cmd command.Command,
	claim persistence.ImportCreationClaim,
) (command.Result, error) {
	decoded, err := hex.DecodeString(claim.Fingerprint)
	if claim.SessionID <= 0 ||
		err != nil ||
		len(decoded) != 32 ||
		hex.EncodeToString(decoded) != claim.Fingerprint {
		return command.Result{}, command.ErrIntegrity
	}

	receipt, err := store.LoadCreationReceiptByID(ctx, owner, claim.SessionID)
	if err != nil {
		return command.Result{}, err
	}

	if err := validReceipt(receipt); err != nil {
		return command.Result{}, err
	}

	if receipt.ID != claim.SessionID || receipt.Owner != owner {
		return command.Result{}, command.ErrIntegrity
	}

	policy := receipt.Pins.Policy().DataPolicyVersion
	if cmd.DataPolicyVersion != nil {
		policy = *cmd.DataPolicyVersion
	}
	if fingerprint(cmd, policy) != claim.Fingerprint {
		return command.Result{}, command.ErrConflict
	}
	if receipt.BookID != parent ||
		receipt.SourceTimezone != cmd.SourceTimezone ||
		receipt.ReviewTimezone != cmd.ReviewTimezone ||
		receipt.DeclaredPositionMode != cmd.DeclaredPositionMode ||
		receipt.Pins.Policy().DataPolicyVersion != policy {
		return command.Result{}, command.ErrIntegrity
	}

	return command.Result{SessionID: strconv.FormatInt(int64(receipt.ID), 10)}, nil
}

func validReceipt(r persistence.ImportCreationReceipt) error {
	if r.DeletionPending {
		return command.ErrDeleted
	}
	if err := r.Origin.Validate(); err != nil {
		if errors.Is(err, pinport.ErrUnsupportedProfile) {
			return command.ErrUnavailable
		}
		return command.ErrIntegrity
	}
	if r.Pins.Versions().Analytics != nil || len(r.Pins.Versions().Reconstruction.InstrumentTermsVersionByInstrument) == 0 {
		return command.ErrIntegrity
	}
	if r.ID <= 0 ||
		r.BookID <= 0 ||
		r.Owner <= 0 ||
		r.Generation < 0 ||
		r.Version < 0 ||
		r.DeclaredPositionMode != "ONE_WAY" ||
		!timezone.Valid(r.SourceTimezone) ||
		!timezone.Valid(r.ReviewTimezone) ||
		!importing.ValidPins(r.Pins.Policy(), r.Pins.Versions()) ||
		r.Pins.VersionsJSON() == "" ||
		r.CreatedAt.IsZero() ||
		r.CreatedAt.Year() < 1 ||
		r.CreatedAt.Year() > 9999 ||
		r.UpdatedAt.Year() < 1 ||
		r.UpdatedAt.Year() > 9999 ||
		r.UpdatedAt.Before(r.CreatedAt) {
		return command.ErrIntegrity
	}

	switch r.Status {
	case "RECEIVED", "VALIDATING", "ACCEPTED", "REJECTED", "PROCESSING_FAILED":
		return nil
	default:
		return command.ErrIntegrity
	}
}

func validateInserted(r persistence.ImportCreationReceipt, s *importing.Session, prepared pinport.PreparedSelection) error {
	if err := validReceipt(r); err != nil {
		return err
	}

	created, err := s.Snapshot()
	if err != nil {
		return command.ErrIntegrity
	}

	if r.ID != created.ID || r.BookID != created.BookID || r.Owner != created.Owner ||
		r.SourceTimezone != created.SourceTimezone || r.ReviewTimezone != created.ReviewTimezone ||
		r.DeclaredPositionMode != created.DeclaredPositionMode || r.Status != "RECEIVED" ||
		r.Generation != 0 || r.Version != 0 || r.Pins.Policy() != created.Policy ||
		!reflect.DeepEqual(r.Pins.Versions(), created.Versions) || r.Pins.VersionsJSON() != prepared.Pins().VersionsJSON() || r.Origin != prepared.Origin() ||
		!r.CreatedAt.Equal(created.CreatedAt.Truncate(time.Microsecond)) || !r.CreatedAt.Equal(r.UpdatedAt) {
		return command.ErrIntegrity
	}

	return nil
}
