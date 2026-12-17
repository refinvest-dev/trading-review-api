package importsession

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/idempotency"
	command "github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/importcreate"
	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/internal/adapter/inbound/http/ownertransport"
)

const bookPrefix = "/internal/trading-review/v1/books/"
const importSuffix = "/imports"
const maxBodyBytes = 8 << 10

var errKeyInvalid = errors.New("invalid Import creation idempotency key")
var errPositionMode = errors.New("unsupported Import creation position mode")

func bookSegment(path string) (string, bool) {
	tail, prefix := strings.CutPrefix(path, bookPrefix)
	id, suffix := strings.CutSuffix(tail, importSuffix)
	return id, prefix && suffix && id != "" && !strings.Contains(id, "/")
}

func canonicalID(value string) bool {
	n, err := strconv.ParseInt(value, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == value
}

func parseSessionID(value string) (int64, bool) {
	n, err := strconv.ParseInt(value, 10, 64)
	return n, err == nil && n > 0 && strconv.FormatInt(n, 10) == value
}

func readCommand(ctx context.Context, w http.ResponseWriter, r *http.Request, book string) (command.Command, error) {
	if !canonicalID(book) || r.URL.EscapedPath() != r.URL.Path ||
		r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Fragment != "" {
		return command.Command{}, command.ErrInvalidArgument
	}

	key, ok := ownertransport.SingleHeader(r.Header, "Idempotency-Key", 128)
	if !ok || !idempotency.ValidKey(key) {
		return command.Command{}, errKeyInvalid
	}

	fields, err := ownertransport.ReadBoundedWriteObject(ctx, w, r, maxBodyBytes,
		"sourceTimezone", "reviewTimezone", "declaredPositionMode", "dataPolicyVersion", "clientRequestReference")
	if errors.Is(err, ownertransport.ErrInvalidWriteBody) {
		return command.Command{}, command.ErrInvalidArgument
	}
	if err != nil {
		return command.Command{}, err
	}

	var source, review, mode, policy, reference *string
	if json.Unmarshal(fields["sourceTimezone"], &source) != nil || source == nil ||
		json.Unmarshal(fields["reviewTimezone"], &review) != nil || review == nil ||
		json.Unmarshal(fields["declaredPositionMode"], &mode) != nil || mode == nil {
		return command.Command{}, command.ErrInvalidArgument
	}
	if raw := fields["dataPolicyVersion"]; raw != nil && json.Unmarshal(raw, &policy) != nil {
		return command.Command{}, command.ErrInvalidArgument
	}
	if raw := fields["clientRequestReference"]; raw != nil && json.Unmarshal(raw, &reference) != nil {
		return command.Command{}, command.ErrInvalidArgument
	}
	if (policy != nil && (*policy == "" || utf8.RuneCountInString(*policy) > 200)) ||
		(reference != nil && utf8.RuneCountInString(*reference) > 100) {
		return command.Command{}, command.ErrInvalidArgument
	}
	if *mode != "ONE_WAY" {
		return command.Command{}, errPositionMode
	}

	return command.Command{
		BookID: book, Key: key, SourceTimezone: *source, ReviewTimezone: *review,
		DeclaredPositionMode: *mode, DataPolicyVersion: policy, ClientRequestReference: reference,
	}, nil
}
