package ownertransport

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/refinvest-dev/trading-review-api/internal/modules/tradingrecord/contract/owneradmission"
	"github.com/refinvest-dev/trading-review-api/internal/platform/httpinput"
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
	object, err := httpinput.JSONObject(ctx, w, r, maxBytes, fields...)
	switch {
	case errors.Is(err, httpinput.ErrInvalidBody):
		return nil, ErrInvalidWriteBody
	case errors.Is(err, httpinput.ErrDeadlineUnsupported):
		return nil, owneradmission.ErrUnavailable
	}
	return object, err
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
