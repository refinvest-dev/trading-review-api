package accountcreate

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
)

var errKeyInvalid = errors.New("invalid account creation idempotency key")

type createRequest struct {
	Venue       string `json:"venue"`
	DisplayName string `json:"displayName"`
}

func readCommand(ctx context.Context, w http.ResponseWriter, r *http.Request) (command.Command, error) {
	if r.URL.EscapedPath() != Path || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Fragment != "" {
		return command.Command{}, command.ErrInvalidArgument
	}

	key, ok := ownertransport.SingleHeader(r.Header, "Idempotency-Key", 128)
	if !ok || !command.ValidKey(key) {
		return command.Command{}, errKeyInvalid
	}

	fields, err := ownertransport.ReadWriteObject(ctx, w, r, "venue", "displayName")
	if errors.Is(err, ownertransport.ErrInvalidWriteBody) {
		return command.Command{}, command.ErrInvalidArgument
	}
	if err != nil {
		return command.Command{}, err
	}

	var dto createRequest
	if json.Unmarshal(fields["venue"], &dto.Venue) != nil || dto.Venue != "BINANCE" ||
		json.Unmarshal(fields["displayName"], &dto.DisplayName) != nil || !ownertransport.ValidWriteDisplayName(dto.DisplayName) {
		return command.Command{}, command.ErrInvalidArgument
	}
	return command.Command{Key: key, Venue: dto.Venue, DisplayName: dto.DisplayName}, nil
}
