package accountcreate

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"strings"
	"unicode/utf16"

	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/accountcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
	"github.com/refinvest-dev/trading-review-api/internal/platform/strictjson"
)

const maxRequestBody = 4 << 10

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

	rawType, ok := ownertransport.SingleHeader(r.Header, "Content-Type", 128)
	media, params, err := mime.ParseMediaType(rawType)
	if !ok || err != nil || media != "application/json" ||
		(len(params) != 0 && (len(params) != 1 || !strings.EqualFold(params["charset"], "utf-8"))) ||
		r.Body == nil || r.ContentLength > maxRequestBody || len(r.Trailer) != 0 {
		return command.Command{}, command.ErrInvalidArgument
	}
	for name := range r.Header {
		if strings.EqualFold(name, "Content-Encoding") || strings.EqualFold(name, "Trailer") {
			return command.Command{}, command.ErrInvalidArgument
		}
	}

	if err := ctx.Err(); err != nil {
		return command.Command{}, err
	}
	deadline, _ := ctx.Deadline()
	if err := http.NewResponseController(w).SetReadDeadline(deadline); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return command.Command{}, command.ErrUnavailable
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBody))
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return command.Command{}, context.DeadlineExceeded
	}
	if err != nil || len(r.Trailer) != 0 {
		return command.Command{}, command.ErrInvalidArgument
	}
	fields, err := strictjson.Object(body, "venue", "displayName")
	if err != nil || len(fields) != 2 {
		return command.Command{}, command.ErrInvalidArgument
	}
	var dto createRequest
	if json.Unmarshal(fields["venue"], &dto.Venue) != nil || dto.Venue != "BINANCE" ||
		json.Unmarshal(fields["displayName"], &dto.DisplayName) != nil || !validRequestName(dto.DisplayName) {
		return command.Command{}, command.ErrInvalidArgument
	}
	return command.Command{Key: key, Venue: dto.Venue, DisplayName: dto.DisplayName}, nil
}

func validRequestName(value string) bool {
	if value == "" || strings.IndexByte(value, 0) >= 0 {
		return false
	}
	units := 0
	for _, r := range value {
		units += utf16.RuneLen(r)
		if units > 100 {
			return false
		}
	}
	return true
}
