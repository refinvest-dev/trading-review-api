package ownertransport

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
	"unicode/utf8"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/strictjson"
)

const MaxWriteBodyBytes = 4 << 10

var ErrInvalidWriteBody = errors.New("invalid owner write body")

// ReadWriteObject applies the synchronous owner-write body deadline and exact JSON field set.
func ReadWriteObject(ctx context.Context, w http.ResponseWriter, r *http.Request, fields ...string) (map[string]json.RawMessage, error) {
	object, err := ReadBoundedWriteObject(ctx, w, r, MaxWriteBodyBytes, fields...)
	if err == nil && len(object) != len(fields) {
		return nil, ErrInvalidWriteBody
	}
	return object, err
}

// ReadBoundedWriteObject rejects unregistered fields. The operation checks which fields are required.
func ReadBoundedWriteObject(ctx context.Context, w http.ResponseWriter, r *http.Request, maxBytes int64, fields ...string) (map[string]json.RawMessage, error) {
	rawType, ok := SingleHeader(r.Header, "Content-Type", 128)
	media, params, err := mime.ParseMediaType(rawType)
	if !ok || err != nil || media != "application/json" ||
		(len(params) != 0 && (len(params) != 1 || !strings.EqualFold(params["charset"], "utf-8"))) ||
		r.Body == nil || r.ContentLength > maxBytes || len(r.Trailer) != 0 {
		return nil, ErrInvalidWriteBody
	}
	for name := range r.Header {
		if strings.EqualFold(name, "Content-Encoding") || strings.EqualFold(name, "Trailer") {
			return nil, ErrInvalidWriteBody
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	deadline, _ := ctx.Deadline()
	if err := http.NewResponseController(w).SetReadDeadline(deadline); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return nil, owneradmission.ErrUnavailable
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBytes))
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return nil, context.DeadlineExceeded
	}
	if err != nil || len(r.Trailer) != 0 {
		return nil, ErrInvalidWriteBody
	}

	object, err := strictjson.Object(body, fields...)
	if err != nil {
		return nil, ErrInvalidWriteBody
	}
	return object, nil
}

func ValidWriteDisplayName(value string) bool {
	if value == "" || !utf8.ValidString(value) || strings.IndexByte(value, 0) >= 0 {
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
