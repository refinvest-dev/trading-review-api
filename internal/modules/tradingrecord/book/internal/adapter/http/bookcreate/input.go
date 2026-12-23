package bookcreate

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/bookcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/domain/bookstate"
)

const accountPrefix = "/internal/trading-review/v1/accounts/"
const bookSuffix = "/books"

var errKeyInvalid = errors.New("invalid book creation idempotency key")

type createRequest struct {
	DisplayName     string `json:"displayName"`
	ProductFamily   string `json:"productFamily"`
	PositionMode    string `json:"positionMode"`
	SettlementAsset string `json:"settlementAsset"`
	ReviewTimezone  string `json:"reviewTimezone"`
}

func accountSegment(path string) (string, bool) {
	tail, prefix := strings.CutPrefix(path, accountPrefix)
	id, suffix := strings.CutSuffix(tail, bookSuffix)
	return id, prefix && suffix && id != "" && !strings.Contains(id, "/")
}

func canonicalID(value string) bool {
	n, err := strconv.ParseInt(value, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == value
}

func readCommand(ctx context.Context, w http.ResponseWriter, r *http.Request, parent string) (command.Command, error) {
	if !canonicalID(parent) || r.URL.EscapedPath() != r.URL.Path ||
		r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Fragment != "" {
		return command.Command{}, command.ErrInvalidArgument
	}

	key, ok := ownertransport.SingleHeader(r.Header, "Idempotency-Key", 128)
	if !ok || !idempotency.ValidKey(key) {
		return command.Command{}, errKeyInvalid
	}

	fields, err := ownertransport.ReadWriteObject(ctx, w, r, "displayName", "productFamily", "positionMode", "settlementAsset", "reviewTimezone")
	if errors.Is(err, ownertransport.ErrInvalidWriteBody) {
		return command.Command{}, command.ErrInvalidArgument
	}
	if err != nil {
		return command.Command{}, err
	}

	var dto createRequest
	if json.Unmarshal(fields["displayName"], &dto.DisplayName) != nil || !ownertransport.ValidWriteDisplayName(dto.DisplayName) ||
		json.Unmarshal(fields["productFamily"], &dto.ProductFamily) != nil || dto.ProductFamily != "LINEAR_PERPETUAL" ||
		json.Unmarshal(fields["positionMode"], &dto.PositionMode) != nil || dto.PositionMode != "ONE_WAY" ||
		json.Unmarshal(fields["settlementAsset"], &dto.SettlementAsset) != nil || dto.SettlementAsset != "USDT" ||
		json.Unmarshal(fields["reviewTimezone"], &dto.ReviewTimezone) != nil || !bookstate.ValidReviewTimezoneText(dto.ReviewTimezone) {
		return command.Command{}, command.ErrInvalidArgument
	}

	return command.Command{
		AccountID: parent, Key: key, DisplayName: dto.DisplayName, ProductFamily: dto.ProductFamily,
		PositionMode: dto.PositionMode, SettlementAsset: dto.SettlementAsset, ReviewTimezone: dto.ReviewTimezone,
	}, nil
}
